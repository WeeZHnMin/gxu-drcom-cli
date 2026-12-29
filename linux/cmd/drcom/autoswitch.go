package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"drcom-linux/internal/accounts"
	"drcom-linux/internal/apguard"
	"drcom-linux/internal/config"
	"drcom-linux/internal/netinfo"
	"drcom-linux/internal/portal"
)

// ---- 工具：nmcli / 路由 / 联网检测 ----

func runCmd(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

func nmcli(args ...string) (string, error) { return runCmd(10*time.Second, "nmcli", args...) }

func ifaceExists(name string) bool {
	if name == "" {
		return true
	}
	_, err := os.Stat("/sys/class/net/" + name)
	return err == nil
}

// gxuVisible 检查 on iface 是否能扫描到 ssid。
func gxuVisible(iface, ssid string) bool {
	out, err := nmcli("-t", "-f", "SSID", "dev", "wifi", "list", "ifname", iface, "--rescan", "yes")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == ssid {
			return true
		}
	}
	return false
}

// gxuActive 返回 GXU-WLAN 连接是否处于激活状态。
func gxuActive(iface string) bool {
	out, err := nmcli("-t", "-f", "NAME,DEVICE", "con", "show", "--active")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(f) == 2 && f[1] == iface && strings.Contains(f[0], "GXU-WLAN") {
			return true
		}
	}
	return false
}

// ensurePortalRoute 保证 172.17.0.2 走 gxuInterface（默认路由可能是 USB 共享）。
func ensurePortalRoute(cfg *config.Config) {
	iface := cfg.AutoSwitch.GXUInterface
	out, _ := runCmd(5*time.Second, "ip", "route", "get", cfg.PortalHost)
	if strings.Contains(out, "dev "+iface) {
		return
	}
	// 找该网卡的默认网关
	routes, err := runCmd(5*time.Second, "ip", "route", "show", "dev", iface)
	if err != nil {
		return
	}
	gw := ""
	for _, line := range strings.Split(routes, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == "default" && f[1] == "via" {
			gw = f[2]
			break
		}
	}
	if gw == "" {
		return
	}
	runCmd(5*time.Second, "ip", "route", "replace", cfg.PortalHost+"/32", "via", gw, "dev", iface)
}

// internetOK 通过绑定到 gxu 网卡的简单 TCP 连接测试外网/内网连通性。
func internetOK(iface string) bool {
	d := &net.Dialer{Timeout: 5 * time.Second}
	// 优先测试门户；其次测试百度（校园网认证后通常可访问）
	for _, addr := range []string{"172.17.0.2:80", "183.2.172.177:80", "223.5.5.5:53"} {
		conn, err := d.Dial("tcp", addr)
		if err == nil {
			conn.Close()
			return true
		}
	}
	_ = iface
	return false
}

// resetGXUInterface 关闭再打开 gxu 网卡，然后重新触发 GXU-WLAN 连接。
func resetGXUInterface(cfg *config.Config, logf func(string, ...any)) {
	iface := cfg.AutoSwitch.GXUInterface
	logf("auto: 重置网卡 %s（disconnect -> connect）", iface)
	runCmd(10*time.Second, "nmcli", "device", "disconnect", iface)
	time.Sleep(2 * time.Second)
	if out, err := nmcli("con", "up", "GXU-WLAN", "ifname", iface); err != nil {
		logf("auto: 重置后拉起 GXU-WLAN 失败: %v %s", err, strings.TrimSpace(out))
	} else {
		logf("auto: GXU-WLAN 已重新拉起")
	}
	time.Sleep(4 * time.Second)
}

// resolveAccountByHint 用账号数字前缀（如 223 / 1995）或完整用户名匹配 accounts 索引。
func resolveAccountByHint(cfg *config.Config, hint string) (int, error) {
	if hint == "" {
		return -1, fmt.Errorf("空账号提示")
	}
	for i, a := range cfg.Accounts {
		if a.Username == hint || a.Username+a.ISPSuffix == hint {
			return i, nil
		}
	}
	for i, a := range cfg.Accounts {
		if strings.HasPrefix(a.Username, hint) || strings.HasPrefix(hint, a.Username) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("找不到账号 %q", hint)
}

// targetAccountAt 根据当前时间决定应登录的账号（白天 6:30-23:30 -> DayAccount，否则 NightAccount）。
func targetAccountAt(cfg *config.Config, now time.Time) (int, string, string, error) {
	dayIdx, err := resolveAccountByHint(cfg, cfg.AutoSwitch.DayAccount)
	if err != nil {
		return -1, "", "", err
	}
	nightIdx, err := resolveAccountByHint(cfg, cfg.AutoSwitch.NightAccount)
	if err != nil {
		return -1, "", "", err
	}
	parseHM := func(s string) (int, int, error) {
		var h, m int
		_, err := fmt.Sscanf(s, "%d:%d", &h, &m)
		return h, m, err
	}
	dh, dm, err := parseHM(cfg.AutoSwitch.DayStart)
	if err != nil {
		dh, dm = 6, 30
	}
	eh, em, err := parseHM(cfg.AutoSwitch.DayEnd)
	if err != nil {
		eh, em = 23, 30
	}
	cur := now.Hour()*60 + now.Minute()
	start := dh*60 + dm
	end := eh*60 + em
	inDay := (cur >= start && cur < end)
	if start > end { // 跨午夜
		inDay = cur >= start || cur < end
	}
	if inDay {
		return dayIdx, "白天", "6:30-23:30", nil
	}
	return nightIdx, "夜间", "其余时间", nil
}

// cmdAuto 管理主开关：drcom auto on|off|status
func cmdAuto(cfg *config.Config, args []string) int {
	sub := "status"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	path := cfg.Path()
	switch sub {
	case "on", "off", "enable", "disable":
		cfg.AutoSwitch.Enabled = sub == "on" || sub == "enable"
		if err := config.SaveAccounts(cfg, ""); err != nil {
			fmt.Fprintln(os.Stderr, "保存配置失败:", err)
			return 1
		}
		fmt.Printf("自动切换主开关: %v\n", cfg.AutoSwitch.Enabled)
		return 0
	case "status":
		idx, period, desc, err := targetAccountAt(cfg, time.Now())
		fmt.Printf("自动切换: %v  (配置: %s)\n", cfg.AutoSwitch.Enabled, path)
		if err == nil {
			a := cfg.Accounts[idx]
			fmt.Printf("当前时段: %s (%s) -> 应登录 [%d] %s%s\n", period, desc, idx, a.Username, a.ISPSuffix)
		}
		fmt.Printf("白天账号: %s  夜间账号: %s  时段: %s-%s  网卡: %s  SSID: %s\n",
			cfg.AutoSwitch.DayAccount, cfg.AutoSwitch.NightAccount, cfg.AutoSwitch.DayStart, cfg.AutoSwitch.DayEnd,
			cfg.AutoSwitch.GXUInterface, cfg.AutoSwitch.GXUSSID)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "用法: drcom auto on|off|status")
		return 2
	}
}

// cmdBoot 管理开机自动执行的任务（systemd unit，无需登录）：drcom boot install|uninstall|status
func cmdBoot(cfg *config.Config, args []string) int {
	sub := "status"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	const unitPath = "/etc/systemd/system/drcom-autoswitch.service"
	bin, _ := os.Executable()
	if bin == "" {
		bin = "/usr/local/bin/drcom"
	}
	unit := fmt.Sprintf(`[Unit]
Description=Dr.COM automatic account switch on boot (drcom-linux)
After=network-online.target NetworkManager.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s -c %s autoswitch
Restart=always
RestartSec=5
StandardOutput=journal
StandardError=journal
SyslogIdentifier=drcom-autoswitch

[Install]
WantedBy=multi-user.target
`, bin, cfg.Path())
	switch sub {
	case "install":
		if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "写入 unit 失败（需要 root）:", err)
			return 1
		}
		out, err := runCmd(15*time.Second, "systemctl", "daemon-reload")
		if err != nil {
			fmt.Fprintln(os.Stderr, "daemon-reload 失败:", err, out)
			return 1
		}
		out, err = runCmd(15*time.Second, "systemctl", "enable", "--now", "drcom-autoswitch.service")
		if err != nil {
			fmt.Fprintln(os.Stderr, "enable 失败:", err, out)
			return 1
		}
		fmt.Println("已安装并启用开机自动切换任务 drcom-autoswitch.service（无需登录即运行）")
		return 0
	case "uninstall":
		runCmd(15*time.Second, "systemctl", "disable", "--now", "drcom-autoswitch.service")
		os.Remove(unitPath)
		runCmd(10*time.Second, "systemctl", "daemon-reload")
		fmt.Println("已卸载 drcom-autoswitch.service")
		return 0
	case "status":
		out, _ := runCmd(10*time.Second, "systemctl", "status", "drcom-autoswitch.service", "--no-pager")
		fmt.Println(strings.TrimSpace(out))
		return 0
	default:
		fmt.Fprintln(os.Stderr, "用法: drcom boot install|uninstall|status")
		return 2
	}
}

// cmdAutoSwitch 常驻自动切换守护：
//   - 主开关 auto_switch.enabled 关闭时只睡眠，不做任何动作
//   - 网卡不存在（被拔）只记日志，不崩溃
//   - 扫到 GXU-WLAN：确保连上、门户路由、按时间登录正确账号（错账号先注销再登）
//   - 登录后联网校验；失败重试，连续失败 N 次后重置网卡再登录
//   - 同时按配置守护 AP 热点
func cmdAutoSwitch(cfg *config.Config, verbose bool) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logf := func(f string, a ...any) { logger.Printf("auto: "+f, a...) }

	interval := time.Duration(cfg.AutoSwitch.CheckIntervalSec) * time.Second
	if interval <= 0 {
		interval = 20 * time.Second
	}

	failCount := 0
	missingLogged, offLogged := false, false
	var hotspotCancel context.CancelFunc
	hotspotOn := false

	startHotspot := func() {
		if hotspotOn {
			return
		}
		hctx, hcancel := context.WithCancel(ctx)
		hotspotCancel = hcancel
		ag := apguard.New(cfg.APGuard)
		go ag.Run(hctx, func(f string, a ...any) { logf(f, a...) })
		logf("AP 热点守护已启用（%s）", cfg.APGuard.Connection)
		hotspotOn = true
	}
	stopHotspot := func() {
		if !hotspotOn {
			return
		}
		if hotspotCancel != nil {
			hotspotCancel()
		}
		hotspotOn = false
		hotspotCancel = nil
		logf("AP 热点守护已关闭")
	}

	for {
		if ctx.Err() != nil {
			stopHotspot()
			logf("收到退出信号")
			return 0
		}
		// 主开关每次循环重新读取配置，便于用户随时开关
		if fresh, err := config.Load(cfg.Path()); err == nil {
			cfg = fresh
		}
		// 热点守护：跟随 auto_switch.keep_hotspot 开关，随时可开/关
		if cfg.AutoSwitch.Enabled && cfg.AutoSwitch.KeepHotspot && !cfg.AutoSwitch.DisableHotspot {
			startHotspot()
		} else {
			stopHotspot()
		}
		if !cfg.AutoSwitch.Enabled {
			if !offLogged {
				logf("自动切换主开关已关闭，待机")
				offLogged = true
			}
			if !sleepCtx(ctx, interval) {
				return 0
			}
			continue
		}
		offLogged = false
		iface := cfg.AutoSwitch.GXUInterface
		ssid := cfg.AutoSwitch.GXUSSID
		if !ifaceExists(iface) {
			if !missingLogged {
				logf("网卡 %s 不存在（已拔出），暂停", iface)
				missingLogged = true
			}
			if !sleepCtx(ctx, interval) {
				return 0
			}
			continue
		}
		missingLogged = false

		idx, period, _, err := targetAccountAt(cfg, time.Now())
		if err != nil {
			logf("解析目标账号失败: %v", err)
			if !sleepCtx(ctx, interval) {
				return 0
			}
			continue
		}
		target := cfg.Accounts[idx]
		wantUID := target.Username + target.ISPSuffix

		if !gxuVisible(iface, ssid) {
			if verbose {
				logf("未扫描到 %s", ssid)
			}
			if !sleepCtx(ctx, interval) {
				return 0
			}
			continue
		}
		if !gxuActive(iface) {
			logf("扫描到 %s，重新拉起连接", ssid)
			nmcli("con", "up", "GXU-WLAN", "ifname", iface)
			if !sleepCtx(ctx, 4*time.Second) {
				return 0
			}
		}
		ensurePortalRoute(cfg)
		info, err := netinfo.Detect(iface, "", "")
		if err != nil {
			logf("网卡 %s 未就绪: %v", iface, err)
			if !sleepCtx(ctx, interval) {
				return 0
			}
			continue
		}

		c := cfg.Client()
		reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.HTTPTimeoutSec)*time.Second)
		s, cerr := c.ChkStatus(reqCtx)
		cancel()
		if cerr != nil {
			failCount++
			logf("chkstatus 失败(%d/%d): %v", failCount, cfg.AutoSwitch.RetriesBeforeReset, cerr)
			if failCount >= cfg.AutoSwitch.RetriesBeforeReset {
				resetGXUInterface(cfg, logf)
				failCount = 0
			} else if !sleepCtx(ctx, interval) {
				return 0
			}
			continue
		}

		onlineUID := strings.TrimSpace(s.UID())
		if s.Online() && onlineUID == wantUID {
			// 已在线且账号正确 -> 检查真实联网（不是只看门户）
			if !internetOK(iface) {
				// 重新登录：先注销再登
				reqCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.HTTPTimeoutSec)*time.Second)
				doLogoutOnce(reqCtx, cfg, c, info, verbose)
				cancel()
				time.Sleep(1 * time.Second)
				reqCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.HTTPTimeoutSec)*time.Second)
				r, lerr := doLogin(reqCtx, cfg, c, target, info, verbose)
				cancel()
				if lerr == nil && r.OK() {
					logf("%s 时段在线但无网络，已重新登录 %s", period, wantUID)
				} else {
					failCount++
					logf("重新登录失败(%d/%d): %v %v", failCount, cfg.AutoSwitch.RetriesBeforeReset, lerr, r)
					if failCount >= cfg.AutoSwitch.RetriesBeforeReset {
						resetGXUInterface(cfg, logf)
						failCount = 0
					}
				}
				if !sleepCtx(ctx, interval) {
					return 0
				}
				continue
			}
			if verbose {
				logf("在线且正常: %s (%s)", onlineUID, period)
			}
			failCount = 0
			if !sleepCtx(ctx, interval) {
				return 0
			}
			continue
		}

		// 在线但账号不对 -> 注销后登录正确账号
		if s.Online() && onlineUID != wantUID && onlineUID != "" {
			logf("在线账号 %s 不是本时段(%s)目标 %s，切换", onlineUID, period, wantUID)
			reqCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.HTTPTimeoutSec)*time.Second)
			r, lerr := doLogoutOnce(reqCtx, cfg, c, info, verbose)
			cancel()
			if lerr != nil || !r.OK() {
				logf("注销失败（继续尝试直接登录）: %v %v", lerr, r)
			}
			if !sleepCtx(ctx, 1*time.Second) {
				return 0
			}
		}

		// 登录目标账号
		reqCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.HTTPTimeoutSec)*time.Second)
		r, lerr := doLogin(reqCtx, cfg, c, target, info, verbose)
		cancel()
		if lerr != nil {
			failCount++
			logf("登录请求失败(%d/%d): %v", failCount, cfg.AutoSwitch.RetriesBeforeReset, lerr)
			if failCount >= cfg.AutoSwitch.RetriesBeforeReset {
				resetGXUInterface(cfg, logf)
				failCount = 0
			} else if !sleepCtx(ctx, 3*time.Second) {
				return 0
			}
			continue
		}
		if !r.OK() {
			failCount++
			logf("登录未成功(%d/%d) %s: %s", failCount, cfg.AutoSwitch.RetriesBeforeReset, wantUID, strings.TrimSpace(r.Msg))
			if failCount >= cfg.AutoSwitch.RetriesBeforeReset {
				resetGXUInterface(cfg, logf)
				failCount = 0
			} else if !sleepCtx(ctx, 3*time.Second) {
				return 0
			}
			continue
		}
		logf("已登录 %s (%s 时段)", wantUID, period)
		failCount = 0
		if !sleepCtx(ctx, interval) {
			return 0
		}
	}
}

// 编译期检查 portal 包被使用
var _ = portal.ResultOK
var _ = json.Marshal
var _ = accounts.Account{}
var _ = http.StatusOK
