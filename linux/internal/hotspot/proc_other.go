//go:build !unix

package hotspot

import "syscall"

// sysProcAttr 在非 Unix（如 Windows）上不设置进程组属性，仅用于本地编译检查。
func sysProcAttr() *syscall.SysProcAttr { return nil }
