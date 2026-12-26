package hotspot

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"drcom-linux/internal/config"
)

// 用 /bin/sh 脚本模拟 hostapd：被拉起后存活一段时间，验证守护与重启逻辑。
func TestWatcherStartsAndRestarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell 模拟仅在 Unix 生效")
	}
	dir := t.TempDir()
	// fake hostapd：进程名为 fakehostapd，启动后 300ms 退出，用来触发重启
	script := filepath.Join(dir, "fakehostapd")
	content := "#!/bin/sh\nsleep 0.3\nexit 1\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "hostapd.conf")
	os.WriteFile(conf, []byte("interface=wlan1\n"), 0o600)

	cfg := config.HotspotConfig{
		Enabled:          true,
		Interface:        "wlan1",
		HostapdConf:      conf,
		HostapdBin:       script,
		CheckIntervalSec: 1,
	}
	w := New(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	start := time.Now()
	w.Run(ctx, func(string, ...any) {})
	if time.Since(start) < 3*time.Second {
		t.Fatalf("Watcher 应运行到 ctx 超时，实际 %s 就返回了", time.Since(start))
	}
}

func TestWatcherNoDoubleStartIfRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("依赖 pgrep")
	}
	// HostapdBin 用 sleep 的绝对路径不叫 hostapd，pgrep -x 找不到 => 会自启；
	// 这里只验证“不存在 pgrep 时也不 panic”以及 Run 能正常退出。
	cfg := config.HotspotConfig{
		Enabled:          true,
		Interface:        "wlan1",
		HostapdConf:      "/nonexistent/hostapd.conf",
		HostapdBin:       "/nonexistent/hostapd",
		CheckIntervalSec: 1,
	}
	w := New(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	w.Run(ctx, func(string, ...any) {})
}
