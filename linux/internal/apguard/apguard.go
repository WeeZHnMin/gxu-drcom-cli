// Package apguard 守护 NetworkManager 的 AP 连接（热点）：
// 当配置的热点网卡存在、对应连接未处于 activated 状态时，自动 nmcli con up 拉起。
// 网卡被拔掉 / nmcli 不可用 / 命令失败都只记日志，不影响调用方（drcom 主循环）继续运行。
package apguard

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"drcom-linux/internal/config"
)

// SwitchFile 存在时表示用户显式关闭了 AP 守护（优先级高于配置 enabled）。
const SwitchFile = "/etc/drcom/ap-guard.off"

// Watcher 周期性检查并拉起热点 AP 连接。
type Watcher struct {
	cfg config.APGuardConfig
	// nm 是 nmcli 执行函数，测试可注入。
	nm func(args ...string) (string, error)
	// ifaceExists 检查网卡是否存在（拔掉后应跳过），测试可注入。
	ifaceExists func(name string) bool
}

// New 创建 Watcher。
func New(cfg config.APGuardConfig) *Watcher {
	return &Watcher{cfg: cfg, nm: runNM, ifaceExists: ifaceExists}
}

func runNM(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nmcli", args...).CombinedOutput()
	return string(out), err
}

func ifaceExists(name string) bool {
	if name == "" {
		return true
	}
	_, err := os.Stat("/sys/class/net/" + name)
	return err == nil
}

// Disabled 检查配置文件开关与用户开关文件。
func (w *Watcher) Disabled() bool {
	if !w.cfg.Enabled {
		return true
	}
	if _, err := os.Stat(SwitchFile); err == nil {
		return true
	}
	return false
}

// Run 阻塞运行直到 ctx 取消；任何错误都不 panic、不退出。
func (w *Watcher) Run(ctx context.Context, log func(format string, a ...any)) {
	if log == nil {
		log = func(string, ...any) {}
	}
	interval := time.Duration(w.cfg.CheckIntervalSec) * time.Second
	if interval <= 0 {
		interval = 10 * time.Second
	}
	conn := w.cfg.Connection
	if conn == "" {
		log("apguard: 未配置 connection，跳过")
		return
	}
	var missingLogged, offLogged bool
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if w.Disabled() {
			if !offLogged {
				log("apguard: 已被显式关闭，跳过守护")
				offLogged = true
			}
			continue
		}
		offLogged = false
		// 热点网卡被拔掉/不存在 -> 静默跳过，等待下次检查（不崩溃）
		if w.cfg.Interface != "" && !w.ifaceExists(w.cfg.Interface) {
			if !missingLogged {
				log("apguard: 网卡 %s 不存在（可能已拔出），暂停守护", w.cfg.Interface)
				missingLogged = true
			}
			continue
		}
		missingLogged = false
		state, err := w.connectionState(conn)
		if err != nil {
			log("apguard: 查询连接 %q 失败: %v", conn, err)
			continue
		}
		if state == "activated" {
			continue
		}
		out, err := w.nm("con", "up", conn)
		if err != nil {
			msg := strings.TrimSpace(out)
			if len(msg) > 200 {
				msg = msg[:200]
			}
			log("apguard: 拉起热点 %q 失败: %v %s", conn, err, msg)
			continue
		}
		log("apguard: 热点 %q 已重新拉起（之前状态 %s）", conn, state)
	}
}

// connectionState 返回 NM 连接状态：当前激活的连接名列表里有它就返回 "activated"，否则 "inactive"。
func (w *Watcher) connectionState(conn string) (string, error) {
	out, err := w.nm("-t", "-f", "NAME", "con", "show", "--active")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == conn {
			return "activated", nil
		}
	}
	return "inactive", nil
}
