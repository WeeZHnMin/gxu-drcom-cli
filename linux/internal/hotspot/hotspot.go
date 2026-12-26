// Package hotspot 守护 hostapd 热点：进程不在就拉起，异常退出则重启。
// 仅负责“常驻打开”，不修改系统网络配置（假设 hostapd.conf 已写好并能被 hostapd 直接启动）。
package hotspot

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"drcom-linux/internal/config"
)

// Watcher 持续守护 hostapd。
type Watcher struct {
	cfg config.HotspotConfig
	log func(format string, a ...any)
}

// New 创建 Watcher；cfg 需已填 defaults。
func New(cfg config.HotspotConfig) *Watcher {
	return &Watcher{cfg: cfg}
}

// Run 阻塞运行直到 ctx 取消。定期检查 hostapd 是否在运行，不在则拉起。
func (w *Watcher) Run(ctx context.Context, log func(format string, a ...any)) {
	w.log = log
	interval := time.Duration(w.cfg.CheckIntervalSec) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}

	var cmd *exec.Cmd
	var done chan struct{} // cmd 退出后由 Wait goroutine 关闭；nil 表示没有自启进程
	var restarts int

	// stop 终止由本 watcher 拉起的 hostapd（只等一次 Wait，避免重复 Wait 的竞态）。
	stop := func() {
		if cmd == nil || cmd.Process == nil {
			return
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		cmd, done = nil, nil
	}
	defer stop()

	// hostapd 是否已在运行（例如由 systemd 管理）：存在同名进程则视为正常，不再重复拉起。
	// 用进程名（basename），因为 HostapdBin 可能是完整路径如 /usr/sbin/hostapd。
	procName := filepath.Base(w.cfg.HostapdBin)
	hostapdRunning := func() bool {
		out, err := exec.Command("pgrep", "-x", procName).Output()
		if err != nil {
			return false
		}
		return strings.TrimSpace(string(out)) != ""
	}

	start := func() {
		c := exec.Command(w.cfg.HostapdBin, w.cfg.HostapdConf)
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		// 新进程组，避免 Ctrl-C 时连带杀掉 hostapd；退出时由 stop() 回收。
		c.SysProcAttr = sysProcAttr()
		if err := c.Start(); err != nil {
			w.log("hotspot: 启动 %s 失败: %v", w.cfg.HostapdBin, err)
			return
		}
		d := make(chan struct{})
		pid := c.Process.Pid
		go func() {
			err := c.Wait()
			close(d)
			if err != nil {
				w.log("hotspot: hostapd(pid=%d) 退出: %v", pid, err)
			} else {
				w.log("hotspot: hostapd(pid=%d) 退出", pid)
			}
		}()
		cmd, done = c, d
		restarts++
		w.log("hotspot: 已启动 %s %s (pid=%d)", w.cfg.HostapdBin, w.cfg.HostapdConf, pid)
	}

	checkOnce := func() {
		// 1) 自启的进程还在吗（等它退出时 Wait goroutine 会关 done）
		if cmd != nil {
			select {
			case <-done:
				cmd, done = nil, nil // 已退出，下面重新拉起
			default:
				return
			}
		}
		// 2) 系统已运行（systemd 等）：不重复拉起
		if hostapdRunning() {
			if restarts == 0 {
				w.log("hotspot: hostapd 已由系统运行，不再重复启动")
			}
			return
		}
		// 3) 拉起
		start()
	}

	checkOnce()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			w.log("hotspot: 收到退出信号，停止守护")
			return
		case <-ticker.C:
			checkOnce()
		}
	}
}
