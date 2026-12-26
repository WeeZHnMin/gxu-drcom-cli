//go:build unix

package hotspot

import "syscall"

// sysProcAttr 让 hostapd 进入独立进程组：Ctrl-C 时不会连带杀死它，
// 退出时由 stop() 显式 SIGTERM 回收。
func sysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }
