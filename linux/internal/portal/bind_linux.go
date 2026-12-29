//go:build linux

package portal

import (
	"net"
	"syscall"
)

// bindDialer 返回一个把 socket 绑定到指定网卡的 Dialer（Linux SO_BINDTODEVICE）。
// iface 为空时返回 nil，调用方按默认路由出网。
func bindDialer(iface string) *net.Dialer {
	if iface == "" {
		return nil
	}
	d := &net.Dialer{}
	d.Control = func(network, address string, c syscall.RawConn) error {
		var setErr error
		err := c.Control(func(fd uintptr) {
			setErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, iface)
		})
		if err != nil {
			return err
		}
		return setErr
	}
	return d
}
