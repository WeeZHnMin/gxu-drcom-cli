// Package netinfo 获取本机上网网卡的 IPv4 / MAC（新设备网卡名不固定，不能写死）。
package netinfo

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
)

// Info 是选中的网卡信息。
type Info struct {
	Interface string
	IP        string // 点分 IPv4
	MAC       string // 12 位小写十六进制，无分隔符
}

// Detect 按配置选择网卡并取 IP/MAC：
//   - iface 非空且不是 "auto"：用指定网卡
//   - 否则取带 IPv4 默认路由的网卡；没有则取第一个有 IPv4 的非回环物理网卡
//
// overrideIP/overrideMAC 非空时直接使用。
func Detect(iface, overrideIP, overrideMAC string) (Info, error) {
	var info Info
	if overrideIP != "" && overrideMAC != "" && (iface == "" || iface == "auto") {
		return Info{Interface: "", IP: overrideIP, MAC: normalizeMAC(overrideMAC)}, nil
	}

	name := iface
	if name == "" || name == "auto" {
		name = defaultRouteInterface()
	}
	if name == "" || name == "auto" {
		// 回退：第一个有 IPv4 的非回环、非虚拟网卡
		ifs, err := net.Interfaces()
		if err != nil {
			return Info{}, err
		}
		for _, it := range ifs {
			if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 {
				continue
			}
			if isVirtual(it.Name) {
				continue
			}
			if ip := firstIPv4(&it); ip != "" {
				name = it.Name
				break
			}
		}
	}
	if name == "" {
		return Info{}, errors.New("找不到可用的网卡，请在配置中指定 interface/ip/mac")
	}
	it, err := net.InterfaceByName(name)
	if err != nil {
		return Info{}, fmt.Errorf("网卡 %q: %w", name, err)
	}
	ip := firstIPv4(it)
	if ip == "" {
		return Info{}, fmt.Errorf("网卡 %q 没有 IPv4 地址", name)
	}
	info = Info{Interface: name, IP: ip, MAC: normalizeMAC(it.HardwareAddr.String())}
	if overrideIP != "" {
		info.IP = overrideIP
	}
	if overrideMAC != "" {
		info.MAC = normalizeMAC(overrideMAC)
	}
	return info, nil
}

func firstIPv4(it *net.Interface) string {
	addrs, err := it.Addrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if v4 := ipn.IP.To4(); v4 != nil && !v4.IsLoopback() && !v4.IsLinkLocalUnicast() {
				return v4.String()
			}
		}
	}
	return ""
}

func isVirtual(name string) bool {
	for _, p := range []string{"lo", "docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "zt", "tailscale", "tun", "tap", "wg"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// defaultRouteInterface 解析 /proc/net/route 找默认路由的网卡。
func defaultRouteInterface() string {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		// Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT
		if len(fields) < 2 {
			continue
		}
		if fields[1] == "00000000" { // 默认路由
			return fields[0]
		}
	}
	return ""
}

func normalizeMAC(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	m = strings.NewReplacer(":", "", "-", "", ".", "").Replace(m)
	return m
}
