//go:build unix

package config

import (
	"os"
	"syscall"
)

// inheritOwner 让新文件沿用旧文件的 uid/gid（root 写回配置时不改变属主）。
func inheritOwner(tmp string, old os.FileInfo) {
	if st, ok := old.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(tmp, int(st.Uid), int(st.Gid))
	}
}
