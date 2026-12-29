//go:build !linux

package portal

import "net"

// bindDialer 在非 Linux 平台不绑定网卡，返回 nil（走默认路由）。
func bindDialer(iface string) *net.Dialer {
	return nil
}
