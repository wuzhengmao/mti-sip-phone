#!/usr/bin/env bash
# 在容器里交叉编译 mti-sip-phone 的全部 5 个产物
#   linux-amd64 / linux-arm64 / windows-amd64 / windows-386 / windows-arm64
#
# 用法（在 WSL / Linux 里执行；位置随意，脚本自己找仓库根）：
#   docker/build.sh                 # 构建镜像（如缺）+ 编译全部 5 个产物
#   docker/build.sh --target windows-amd64   # **只编 Windows amd64（测试用，快）**
#   docker/build.sh --libs          # 只编第三方静态库（视频 / Opus+AEC，很慢，幂等）
#   docker/build.sh --build-image   # 只（重新）构建镜像
#   docker/build.sh --shell         # 进容器开一个交互 shell（排查用）
#   docker/build.sh --go 1.25.3     # 指定 Go 版本重建镜像
#   docker/build.sh --publish-libs-image   # 把宿主已编好的第三方库打进镜像并 push
#                                 # （wuzm219/msp-builder-with-libs:latest，CI 用它跳过编库）
#   docker/build.sh --prepare-libs  # 宿主 third_party 缺库时，从当前镜像的
#                                 # /opt/prebuilt-third_party 把库铺回来
#
# 镜像选择：IMAGE=<镜像名> 覆盖构建镜像（默认 wuzm219/msp-builder）；
#           LIBS_IMAGE=<镜像名> 覆盖带库镜像（默认 wuzm219/msp-builder-with-libs:latest）。
# 用带库镜像构建时（IMAGE=wuzm219/msp-builder-with-libs:latest），docker/build.sh 会在
# 容器启动前自动把镜像里的预置库铺到宿主 third_party/（宿主已齐全则什么都不做）。
#
# 持久化：
#   dist/ 与 third_party/   在宿主仓库里（产物与第三方静态库都留在仓库目录）
#   Go 模块缓存 / 构建缓存   Docker 命名卷 mti-sip-phone-gomod / -gocache（重复构建快很多）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
IMAGE="${IMAGE:-wuzm219/msp-builder}"   # Docker Hub 上的构建镜像（Debian 10 / glibc 2.28，见 docker/README.md）
LIBS_IMAGE="${LIBS_IMAGE:-wuzm219/msp-builder-with-libs:latest}"   # 带预置第三方静态库的镜像（--publish-libs-image）
GO_VERSION="1.25.0"

# 第三方静态库清单：4 个交叉目标 × 8 个库。CI 的缓存校验、Dockerfile.libs 的
# 制作与「从镜像铺回宿主」都以这份清单为准，改库名时三处一起改。
LIB_TARGETS="windows-amd64 windows-386 linux-amd64 linux-arm64"
VIDEO_LIBS="libavcodec.a libavutil.a libswscale.a libvpx.a libopenh264.a"
AUDIO_LIBS="libopus.a libwebrtc-audio-processing-1.a libwebrtc-audio-coding-1.a"

# 打印宿主 third_party 里缺失的库（每行一个相对路径）；齐全时无输出。
third_party_missing() {
    local t lib
    for t in $LIB_TARGETS; do
        for lib in $VIDEO_LIBS; do
            [ -f "$ROOT/third_party/video/$t/lib/$lib" ] || echo "third_party/video/$t/lib/$lib"
        done
        for lib in $AUDIO_LIBS; do
            [ -f "$ROOT/third_party/audio/$t/lib/$lib" ] || echo "third_party/audio/$t/lib/$lib"
        done
    done
}

# 把宿主已编好的 third_party 打进镜像并推送，供 CI / 新构建机直接 pull。
publish_libs_image() {
    local missing
    missing="$(third_party_missing)"
    if [ -n "$missing" ]; then
        echo "宿主 third_party 的第三方静态库不齐全，不能制作带库镜像：" >&2
        echo "$missing" | sed 's/^/  缺少 /' >&2
        echo "先运行 ./docker/build.sh --libs 编好（幂等，已有库会跳过），再重试。" >&2
        exit 1
    fi

    # 仓库根的 build context 太大（third_party/src 是几百 MB 的源码包，另有 .git/dist），
    # 临时塞一份 .dockerignore 把上下文压到 video/audio 两棵库树。构建结束（含失败/
    # 中断）自动恢复原文件或删除，git status 不留痕。
    local ignore="$ROOT/.dockerignore" backup=""
    if [ -e "$ignore" ]; then
        backup="$(mktemp)"
        cp "$ignore" "$backup"
    fi
    restore_dockerignore() {
        if [ -n "$backup" ]; then
            cp "$backup" "$ignore"
            rm -f "$backup"
        else
            rm -f "$ignore"
        fi
    }
    trap restore_dockerignore EXIT
    cat > "$ignore" <<'EOF'
# docker/build.sh --publish-libs-image 临时生成，构建结束自动删除/恢复
.git
dist
third_party/src
EOF

    echo "== 构建带预置静态库的镜像 $LIBS_IMAGE（基础镜像 $IMAGE）=="
    "$CLI" build --progress=plain \
        --build-arg "BASE_IMAGE=$IMAGE" \
        -f "$LIBS_DOCKERFILE" \
        -t "$LIBS_IMAGE" \
        "$LIBS_CTX"
    restore_dockerignore
    trap - EXIT

    echo "== 推送 $LIBS_IMAGE =="
    "$CLI" push "$LIBS_IMAGE"
    echo "== 完成：CI 与其它构建机用 IMAGE=$LIBS_IMAGE ./docker/build.sh 即可跳过第三方库编译 =="
}

# 宿主 third_party 不齐全、而当前镜像带了预置库（/opt/prebuilt-third_party）时，
# 把镜像内的库解出来铺到宿主 third_party/——新构建机 / CI 因此不必现编几十分钟。
# 镜像里没有预置库则保持原行为（缺库就走 --libs 现编，或缺库降级构建）。
prepare_libs_from_image() {
    [ -z "$(third_party_missing)" ] && return 0
    if ! "$CLI" run --rm --entrypoint sh "$IMAGE" \
            -c 'test -d /opt/prebuilt-third_party/video && test -d /opt/prebuilt-third_party/audio' >/dev/null 2>&1; then
        echo "== 宿主 third_party 不齐全；镜像 $IMAGE 里没有预置库，按原逻辑处理（--libs 现编或缺库降级）=="
        return 0
    fi
    echo "== 宿主 third_party 不齐全，从镜像 $IMAGE 解出预置静态库 =="
    # tar 管道两侧的路径各自成立：容器侧是 /opt/...，宿主侧是 $ROOT/third_party；
    # MSYS_NO_PATHCONV 已关掉 git-bash 对容器路径的自动改写。全新检出时
    # third_party/ 可能还不存在（已 gitignore），先建目录再解包。
    mkdir -p "$ROOT/third_party"
    "$CLI" run --rm --entrypoint tar "$IMAGE" -C /opt/prebuilt-third_party -cf - . \
        | tar -xf - -C "$ROOT/third_party"
    # 宿主侧 tar 以当前用户写盘，属主天然正确，不需要再 chown（大树上 chown -R 很慢）
    local missing
    missing="$(third_party_missing)"
    if [ -n "$missing" ]; then
        echo "警告：从镜像解出后仍缺以下库（镜像可能不完整）：" >&2
        echo "$missing" | sed 's/^/  缺少 /' >&2
        echo "请运行 ./docker/build.sh --libs 重新编译。" >&2
    else
        echo "== 预置静态库已就位（4 个目标各 8 个库）=="
    fi
}

# MSYS/git-bash 会把"看起来像 Unix 路径"的参数自动转成 Windows 形式——
# 实测 `-w /src` 被转成 `C:/Program Files/Git/src`，容器直接起不来。
# 容器内的路径必须原样传给 CLI；宿主侧需要 Windows 形式的路径下面已用 cygpath
# 显式转换，不依赖自动转换。Linux 上这个变量无副作用。
export MSYS_NO_PATHCONV=1

MODE=build
FORCE_IMAGE=0
EXTRA_ARGS=""
while [ $# -gt 0 ]; do
    case "$1" in
        --libs)        MODE=libs ;;
        --build-image) MODE=image ;;
        --shell)       MODE=shell ;;
        --publish-libs-image) MODE=publish-libs ;;
        --prepare-libs)       MODE=prepare-libs ;;
        --go)          GO_VERSION="${2:?--go 需要一个版本号}"; FORCE_IMAGE=1; shift ;;
        --target)      EXTRA_ARGS="$EXTRA_ARGS --target ${2:?--target 需要一个目标名}"; shift ;;
        *) echo "未知参数：$1" >&2; exit 2 ;;
    esac
    shift
done

# 容器 CLI 探测：**默认 docker 优先**。wslc（WSL 3.0.1 的容器命令）实测有多个
# 子命令卡死/状态坏死的 bug——ps/list/image inspect 无响应、session terminate 后
# ERROR_INVALID_STATE、状态文件锁连 `wsl --shutdown` 都释放不掉（2026-10-09 踩过），
# 暂时不用；要用时 `CONTAINER_CLI=wslc` 显式指定。
# 两者在 build/run/-v/-w/-e/-u/--rm 上完全一致。
CLI="${CONTAINER_CLI:-}"
if [ -z "$CLI" ]; then
    if command -v docker >/dev/null 2>&1; then
        CLI=docker
    elif command -v wslc >/dev/null 2>&1; then
        CLI=wslc
    fi
fi
if [ -z "$CLI" ]; then
    echo "找不到容器命令：docker（Docker Desktop）或 wslc（WSL 3.0+）都没有" >&2
    exit 1
fi
"$CLI" info >/dev/null 2>&1 || { echo "$CLI 引擎不可用（WSL 会话 / docker daemon 起了吗？）" >&2; exit 1; }

# 挂载源路径：在 git-bash（MSYS）里跑的两种情况——Docker Desktop 的 CLI 和
# wslc——**都是 Windows 程序、都认 Windows 路径**（`/d/git/...` 会报 not found），
# 所以 MSYS 下一律转成 Windows 形式；在 WSL/Linux 里跑（docker 自己的 CLI）时
# 保持 Linux 路径。显式转换，不依赖 shell 的自动路径转换。
MOUNT_SRC="$ROOT"
BUILD_CTX="$ROOT/docker"
LIBS_CTX="$ROOT"
LIBS_DOCKERFILE="$ROOT/docker/Dockerfile.libs"
case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*)
        MOUNT_SRC="$(cygpath -w "$ROOT")"
        BUILD_CTX="$(cygpath -w "$BUILD_CTX")"
        LIBS_CTX="$(cygpath -w "$LIBS_CTX")"
        LIBS_DOCKERFILE="$(cygpath -w "$LIBS_DOCKERFILE")"
        ;;
esac

# 本地已有镜像就直接用，跳过 rebuild——`docker build` 必须先联网解析 FROM 基础
# 镜像元数据（要访问 Docker Hub），网络不通时会在编译步骤之前就失败（本地镜像
# 其实完好）。只有显式 --build-image / --go 或镜像不存在时才 rebuild。
# ⚠️ 跳过依赖 `image inspect`，但它在 wslc 下会卡死（60 秒无响应），所以这个
# "跳过"只在 docker CLI 下生效；wslc 仍走原来的每次 build。
NEED_BUILD=1
if [ "$MODE" = publish-libs ]; then
    # 带库镜像直接对着基础镜像构建（Docker 会自己 pull FROM），不在这里准备基础镜像
    NEED_BUILD=0
elif [ "$MODE" != image ] && [ "$FORCE_IMAGE" != 1 ] && [ "$CLI" = docker ]; then
    if docker image inspect "$IMAGE" >/dev/null 2>&1; then
        echo "== 使用本地镜像 $IMAGE（跳过 rebuild；--build-image / --go 可强制重建）=="
        NEED_BUILD=0
    elif "$CLI" pull "$IMAGE"; then
        # CI 等全新环境直接拉现成镜像（构建镜像本身很慢），拉不到才退回本地构建
        echo "== 已拉取镜像 $IMAGE =="
        NEED_BUILD=0
    else
        echo "== 拉取镜像失败，改为本地构建 $IMAGE =="
    fi
fi
if [ "$NEED_BUILD" = 1 ]; then
    echo "== 构建镜像 $IMAGE（命中缓存时几秒；CLI=$CLI）=="
    "$CLI" build --progress=plain --build-arg "GO_VERSION=$GO_VERSION" -t "$IMAGE" "$BUILD_CTX"
fi
if [ "$MODE" = image ]; then
    echo "镜像就绪：$IMAGE"
    exit 0
fi
if [ "$MODE" = publish-libs ]; then
    publish_libs_image
    exit 0
fi

# 带预置库的镜像（IMAGE=...with-libs）：宿主 third_party 不齐全时先把库铺回来，
# 新构建机 / CI 因此不用现编第三方库；镜像里没这个目录就维持原行为。
prepare_libs_from_image

# 容器内执行；结束后把 dist/ 与 third_party/ 的属主改回宿主用户
# （容器里是 root，不改的话宿主侧这些文件都是 root 所有，删改都别扭）
run_in_container() {
    "$CLI" run --rm \
        -v "$MOUNT_SRC":/src \
        -v mti-sip-phone-gomod:/go/pkg/mod \
        -v mti-sip-phone-gocache:/root/.cache/go-build \
        -e HOST_UID="$(id -u)" -e HOST_GID="$(id -g)" \
        -e SIP_PHONE_GLFW_X11=1 \
        -e SIP_PHONE_RELEASE \
        -w /src \
        "$IMAGE" \
        bash -c "git config --global --add safe.directory /src 2>/dev/null || true; $1; ec=\$?; chown -R \$HOST_UID:\$HOST_GID /src/dist /src/third_party 2>/dev/null || true; exit \$ec"
}

case "$MODE" in
    prepare-libs)
        echo "== 宿主 third_party 已按镜像内容准备完毕 =="
        ;;
    shell)
        exec "$CLI" run --rm -it \
            -v "$MOUNT_SRC":/src \
            -v mti-sip-phone-gomod:/go/pkg/mod \
            -v mti-sip-phone-gocache:/root/.cache/go-build \
            -e SIP_PHONE_GLFW_X11=1 \
            -e SIP_PHONE_RELEASE \
            -w /src "$IMAGE" bash
        ;;
    libs)
        echo "== 编第三方静态库（视频 / Opus+AEC）：几十分钟到数小时，幂等可重跑 =="
        run_in_container "./scripts/build-video-libs.sh all && ./scripts/build-audio-libs.sh all"
        echo "== 完成。接着跑 docker/build.sh 出 5 个产物 =="
        ;;
    build)
        run_in_container "./build.sh $EXTRA_ARGS"
        echo "== 产物在 $ROOT/dist/ =="
        ;;
esac
