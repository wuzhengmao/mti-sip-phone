#!/usr/bin/env bash
# 第三方源码包下载的公共实现（build-video-libs.sh / build-audio-libs.sh 共用）。
#
# 为什么要自带 CA 证书包：构建镜像是 Debian 10（glibc 2.28 基线），镜像里的
# ca-certificates 是 buster 时期的快照，缺少较新的根证书。CI 上实测
# downloads.xiph.org 会 302 到 ftp.osuosl.org，后者的证书链由
# SSL.com TLS RSA Root CA 2022 签发，而镜像的根证书库里没有它，curl 直接报
#   curl: (60) SSL certificate problem: unable to get local issuer certificate
# 源码下载因此失败（本机 Docker 同样复现）。这里在真正需要下载前先取一份 curl
# 官方维护的 Mozilla CA 包（curl.se 自己的证书链能被旧根证书库验证，这次下载
# 仍是完整 TLS 校验），后续源码下载用 --cacert 指定这份新包——TLS 校验照常
# 进行，不做任何跳过证书校验的降级。
#
# 离线/自备证书环境：设置 SIP_PHONE_CA_BUNDLE=<pem 路径> 可跳过刷新，直接用
# 指定文件；刷新失败时只告警并回退系统 CA（与历史行为一致）。
#
# 调用方需先设置 SRC_DIR（源码与证书包的落盘目录），并已 cd 到仓库根。

CA_BUNDLE=""
CA_BUNDLE_TRIED=0
FETCH_CA_ARGS=()

ensure_ca_bundle() {
    [ "$CA_BUNDLE_TRIED" = 1 ] && return 0
    CA_BUNDLE_TRIED=1

    if [ -n "${SIP_PHONE_CA_BUNDLE:-}" ]; then
        if [ -f "$SIP_PHONE_CA_BUNDLE" ]; then
            CA_BUNDLE="$SIP_PHONE_CA_BUNDLE"
            FETCH_CA_ARGS=(--cacert "$CA_BUNDLE")
            echo "  使用指定的 CA 证书包：$CA_BUNDLE"
        else
            echo "  警告：SIP_PHONE_CA_BUNDLE 指向的文件不存在（$SIP_PHONE_CA_BUNDLE），改用系统 CA" >&2
        fi
        return 0
    fi

    local tmp="$SRC_DIR/.cacert.pem.$$"
    echo "  刷新 CA 证书包（curl.se 的 Mozilla 根证书，供源码下载校验）..."
    if curl -fsSL --retry 2 -m 120 -o "$tmp" "https://curl.se/ca/cacert.pem" &&
       grep -q 'BEGIN CERTIFICATE' "$tmp"; then
        mv -f "$tmp" "$SRC_DIR/cacert.pem"
        CA_BUNDLE="$SRC_DIR/cacert.pem"
        FETCH_CA_ARGS=(--cacert "$CA_BUNDLE")
        echo "  已更新：$CA_BUNDLE（$(grep -c 'BEGIN CERTIFICATE' "$CA_BUNDLE") 个根证书）"
    else
        rm -f "$tmp"
        echo "  警告：CA 证书包刷新失败，改用系统 CA（若下载报证书错误，可设置 SIP_PHONE_CA_BUNDLE 指定）" >&2
    fi
    return 0
}

fetch_src() {
    mkdir -p "$SRC_DIR"
    local name="$1" url="$2" dir="$3"
    if [ -d "$SRC_DIR/$dir" ]; then
        [ -f "$SRC_DIR/$dir/.stamp" ] || echo "  源码已存在：$dir"
        touch "$SRC_DIR/$dir/.stamp"
        return 0
    fi
    echo "  下载 $name ..."
    ensure_ca_bundle
    local arc="$SRC_DIR/$name"
    curl -fsSL --retry 3 -m 900 "${FETCH_CA_ARGS[@]}" -o "$arc" "$url"
    tar -xf "$arc" -C "$SRC_DIR"
    rm -f "$arc"
    touch "$SRC_DIR/$dir/.stamp"
}