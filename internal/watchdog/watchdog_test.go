package watchdog

import (
	"errors"
	"testing"
)

// TestUnhealthy 判定规则：线程数过低或回环探测失败都算异常；
// 线程数查询失败（拿不到）时不单独作为判据。
func TestUnhealthy(t *testing.T) {
	errProbe := errors.New("timeout")
	cases := []struct {
		name     string
		threads  int
		threadEr error
		httpErr  error
		want     bool
	}{
		{"健康", 30, nil, nil, false},
		{"线程数降到1(假死)", 1, nil, nil, true},
		{"线程数刚好2", 2, nil, nil, true},
		{"线程数3", 3, nil, nil, false},
		{"回环超时", 30, nil, errProbe, true},
		{"线程数查询失败且回环正常", 0, errors.New("snapshot failed"), nil, false},
		{"线程数查询失败但回环超时", 0, errors.New("snapshot failed"), errProbe, true},
	}
	for _, c := range cases {
		if got := unhealthy(c.threads, c.threadEr, c.httpErr); got != c.want {
			t.Errorf("%s: unhealthy(%d,%v,%v)=%v want %v", c.name, c.threads, c.threadEr, c.httpErr, got, c.want)
		}
	}
}

// TestNextFailures 连续异常计数：异常累加、正常清零。
func TestNextFailures(t *testing.T) {
	n := 0
	n = nextFailures(n, true)
	n = nextFailures(n, true)
	if n != 2 {
		t.Fatalf("连续两次异常后应为 2，得到 %d", n)
	}
	n = nextFailures(n, false)
	if n != 0 {
		t.Fatalf("一次正常应清零，得到 %d", n)
	}
	for i := 0; i < failThreshold; i++ {
		n = nextFailures(n, true)
	}
	if n < failThreshold {
		t.Fatalf("连续 %d 次异常应达到阈值 %d，得到 %d", failThreshold, failThreshold, n)
	}
}
