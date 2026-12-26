// drcom-linux: 广西大学 Dr.COM eportal 网页认证的 Linux 客户端。
//
// 与 Windows 端 scripts/drcom.mjs 行为对齐：
//   - 登录：GET http://<portal>:801/eportal/portal/login?params=<AES-128-ECB(JSON)>&callback=dr1001&...
//   - 注销：GET http://<portal>:801/eportal/portal/logout?params=<AES-128-ECB(JSON)>&...
//   - 状态：GET http://<portal>/drcom/chkstatus?callback=dr1001&v=<rand>&lang=zh&jsVersion=4.2.1
//   - 在线列表：GET http://<portal>:801/eportal/portal/online_list?...
//
// 生产形态：watch 常驻。多账号轮换（accounts 数组）、hostapd 热点守护（hotspot 段）。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"drcom-linux/internal/accounts"
	"drcom-linux/internal/config"
	"drcom-linux/internal/hotspot"
	"drcom-linux/internal/netinfo"
	"drcom-linux/internal/portal"
)

const version = "1.1.1"

const usage = `drcom-linux %s — Dr.COM 网页认证 Linux 客户端

用法:
  drcom -c <config.json> status    查看在线状态（chkstatus）
  drcom -c <config.json> online    查看在线列表（online_list）
  drcom -c <config.json> login     登录（单账号用 username，多账号用 accounts[active]）
  drcom -c <config.json> logout    注销
  drcom -c <config.json> watch     常驻：在线检查、多账号自动轮换、失败退避重连、hostapd 热点守护
  drcom -c <config.json> check     离线自检：打印配置/网卡解析结果（不发请求）
  drcom -c <config.json> accounts  显示 accounts 列表与当前 active 账号
  drcom version                    显示版本
  drcom init-config [path]         写出示例配置（默认 ./config.json）

选项:
  -c <path>      配置文件路径（默认 ./config.json）
  -timeout <秒>  单次 HTTP 超时，覆盖配置
  -v             详细输出（打印请求 URL 与字段，注意会暴露密码）
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, version)
		return 2
	}
	switch args[0] {
	case "version", "-version", "--version":
		fmt.Printf("drcom-linux %s\n", version)
		return 0
	case "help", "-h", "--help":
		fmt.Printf(usage, version)
		return 0
	case "init-config":
		path := "config.json"
		if len(args) > 1 {
			path = args[1]
		}
		if err := writeExampleConfig(path); err != nil {
			fmt.Fprintln(os.Stderr, "写入失败:", err)
			return 1
		}
		fmt.Println("已写出示例配置:", path)
		fmt.Println("请编辑 username/password/isp_suffix（或多账号 accounts 数组），以及 (如需要) portal_host、interface、hotspot。")
		return 0
	}

	// 允许 `drcom -c x status` 和 `drcom status -c x` 两种顺序：
	// 把第一个非选项参数当作子命令，其余选项交给 flag 解析。
	cmd := ""
	flagArgs := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-c" || a == "-timeout" || a == "--c" || a == "--timeout":
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "选项 %s 缺少参数\n", a)
				return 2
			}
			flagArgs = append(flagArgs, a, args[i+1])
			i++
		case strings.HasPrefix(a, "-c=") || strings.HasPrefix(a, "-timeout=") || strings.HasPrefix(a, "--c=") || strings.HasPrefix(a, "--timeout=") || a == "-v" || a == "--v":
			flagArgs = append(flagArgs, a)
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "未知选项 %s\n", a)
			return 2
		case cmd == "":
			cmd = a
		default:
			fmt.Fprintf(os.Stderr, "多余参数 %q\n", a)
			return 2
		}
	}
	if cmd == "" {
		fmt.Fprintf(os.Stderr, usage, version)
		return 2
	}

	fs := flag.NewFlagSet("drcom", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfgPath := fs.String("c", "config.json", "配置文件路径")
	timeout := fs.Int("timeout", 0, "单次 HTTP 超时（秒），0 表示用配置")
	verbose := fs.Bool("v", false, "详细输出")
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取配置失败:", err)
		fmt.Fprintln(os.Stderr, "提示：先执行 `drcom init-config` 生成示例配置。")
		return 1
	}
	if *timeout > 0 {
		cfg.HTTPTimeoutSec = *timeout
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "配置有误:", err)
		return 1
	}

	switch cmd {
	case "check":
		return cmdCheck(cfg)
	case "accounts":
		return cmdAccounts(cfg)
	case "status":
		return cmdStatus(cfg, *verbose)
	case "online":
		return cmdOnline(cfg)
	case "login":
		return cmdLogin(cfg, *verbose)
	case "logout":
		return cmdLogout(cfg, *verbose)
	case "watch":
		return cmdWatch(cfg, *verbose)
	default:
		fmt.Fprintf(os.Stderr, "未知命令 %q\n\n", cmd)
		fmt.Fprintf(os.Stderr, usage, version)
		return 2
	}
}

// logger 是 watch 模式的日志器：输出到 stdout，带时间戳。
var logger = log.New(os.Stdout, "", log.LstdFlags)

func logf(format string, a ...any) {
	logger.Printf(format, a...)
}

// activeAccount 返回当前生效账号：多账号时取 accounts.Active，否则取顶层 username/password。
func activeAccount(cfg *config.Config) (accounts.Account, error) {
	if len(cfg.Accounts) > 0 {
		a, ok := cfg.ActiveAccount()
		if !ok {
			return accounts.Account{}, fmt.Errorf("accounts 列表为空或 active 索引越界")
		}
		return a, nil
	}
	if cfg.Username == "" || cfg.Password == "" {
		return accounts.Account{}, errors.New("配置缺少 username 或 password")
	}
	return accounts.Account{Username: cfg.Username, Password: cfg.Password, ISPSuffix: cfg.ISPSuffix}, nil
}

func resolve(cfg *config.Config, acc accounts.Account) (netinfo.Info, error) {
	if acc.Username == "" || acc.Password == "" {
		return netinfo.Info{}, errors.New("账号缺少 username 或 password")
	}
	info, err := netinfo.Detect(cfg.Interface, cfg.IP, cfg.MAC)
	if err != nil {
		return netinfo.Info{}, err
	}
	if info.MAC == "" || info.MAC == "000000000000" {
		return netinfo.Info{}, fmt.Errorf("网卡 %q 没有可用 MAC，请在配置中指定 mac", info.Interface)
	}
	return info, nil
}

func cmdCheck(cfg *config.Config) int {
	acc, err := activeAccount(cfg)
	if err != nil {
		fmt.Println("账号配置错误:", err)
		return 1
	}
	info, err := resolve(cfg, acc)
	if err != nil {
		fmt.Println("网卡解析失败:", err)
		return 1
	}
	fmt.Printf("portal : %s://%s chk=%d eportal=%d\n", cfg.PortalScheme, cfg.PortalHost, cfg.ChkPort, cfg.EportalPort)
	fmt.Printf("iface  : %s\n", info.Interface)
	fmt.Printf("ip     : %s\n", info.IP)
	fmt.Printf("mac    : %s\n", info.MAC)
	fmt.Printf("account: %s%s%s\n", cfg.AccountPref, acc.Username, acc.ISPSuffix)
	fmt.Printf("rcn    : %s  jsVersion: %s  login_method: %d  terminal_type: %d\n", cfg.RCN, cfg.JsVersion, cfg.LoginMethod, cfg.TerminalType)
	if cfg.Hotspot.Enabled {
		fmt.Printf("hotspot: enabled iface=%s ssid=%s %s\n", cfg.Hotspot.Interface, cfg.Hotspot.SSID, cfg.Hotspot.HostapdConf)
	} else {
		fmt.Println("hotspot: disabled")
	}
	return 0
}

func cmdAccounts(cfg *config.Config) int {
	if len(cfg.Accounts) == 0 {
		acc, err := activeAccount(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("单账号模式: %s%s\n", acc.Username, acc.ISPSuffix)
		return 0
	}
	act, _ := cfg.ActiveAccount()
	for i, a := range cfg.Accounts {
		mark := " "
		if i == cfg.ActiveIndex() {
			mark = "*"
		}
		fmt.Printf("%s [%d] %s%s  fail_count=%d\n", mark, i, a.Username, a.ISPSuffix, a.FailCount)
	}
	fmt.Printf("当前 active=%d -> %s%s\n", cfg.ActiveIndex(), act.Username, act.ISPSuffix)
	return 0
}

func cmdStatus(cfg *config.Config, verbose bool) int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.HTTPTimeoutSec)*time.Second)
	defer cancel()
	c := cfg.Client()
	s, err := c.ChkStatus(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "chkstatus 失败:", err)
		return 1
	}
	if verbose {
		b, _ := json.MarshalIndent(s, "", "  ")
		fmt.Println(string(b))
	}
	fmt.Println(s.Summary())
	if s.Online() {
		return 0
	}
	return 1
}

func cmdOnline(cfg *config.Config) int {
	acc, err := activeAccount(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	info, err := resolve(cfg, acc)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.HTTPTimeoutSec)*time.Second)
	defer cancel()
	m, err := cfg.Client().OnlineList(ctx, info.IP)
	if err != nil {
		fmt.Fprintln(os.Stderr, "online_list 失败:", err)
		return 1
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	fmt.Println(string(b))
	if total, ok := m["total"]; ok {
		fmt.Println("total =", total)
	}
	return 0
}

func doLogin(ctx context.Context, cfg *config.Config, c *portal.Client, acc accounts.Account, info netinfo.Info, verbose bool) (portal.Response, error) {
	p := portal.NewLoginPayload(acc.Username, acc.Password, acc.ISPSuffix, cfg.AccountPref,
		info.IP, info.MAC, cfg.RCN, cfg.JsVersion, cfg.LoginMethod, cfg.TerminalType)
	p.IsPageNew = c.Rand()
	if verbose {
		b, _ := json.Marshal(p)
		logf("login payload: %s", b)
	}
	r, err := c.Login(ctx, p)
	if err != nil {
		return r, err
	}
	if verbose {
		rb, _ := json.Marshal(r.Fields)
		logf("login response: %s", rb)
	}
	return r, nil
}

func cmdLogin(cfg *config.Config, verbose bool) int {
	acc, err := activeAccount(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	info, err := resolve(cfg, acc)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.HTTPTimeoutSec)*time.Second)
	defer cancel()
	c := cfg.Client()
	r, err := doLogin(ctx, cfg, c, acc, info, verbose)
	if err != nil {
		fmt.Fprintln(os.Stderr, "login 失败:", err)
		return 1
	}
	fmt.Println("login:", r.String())
	if r.OK() {
		// 登录后再查一次状态确认（与 diag.mjs 一致）
		time.Sleep(1200 * time.Millisecond)
		if s, err := c.ChkStatus(ctx); err == nil {
			logf("chkstatus: %s", s.Summary())
		}
		return 0
	}
	return 1
}

func cmdLogout(cfg *config.Config, verbose bool) int {
	acc, err := activeAccount(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	info, err := resolve(cfg, acc)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.HTTPTimeoutSec)*time.Second)
	defer cancel()
	c := cfg.Client()
	p := portal.NewLogoutPayload(info.IP, info.MAC, cfg.JsVersion, cfg.LoginMethod, cfg.RegisterMode, cfg.ACLogout)
	if verbose {
		b, _ := json.Marshal(p)
		logf("logout payload: %s", b)
	}
	r, err := c.Logout(ctx, p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "logout 失败:", err)
		return 1
	}
	fmt.Println("logout:", r.String())
	if r.OK() {
		return 0
	}
	return 1
}

// cmdWatch 常驻主循环：
//   - hostapd 热点守护（hotspot.enabled 时）
//   - 多账号轮换：登录失败/达到失败阈值后切到下一个账号（accounts.persist 时写回文件）
//   - 在线检查 -> 未在线登录 -> 退避重连
func cmdWatch(cfg *config.Config, verbose bool) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	c := cfg.Client()
	checkEvery := time.Duration(cfg.CheckIntervalSec) * time.Second
	backoff := time.Duration(cfg.ReconnectBackoffSec) * time.Second
	maxBackoff := time.Duration(cfg.MaxBackoffSec) * time.Second

	// 热点守护：独立 goroutine，不影响认证主循环
	if cfg.Hotspot.Enabled {
		hs := hotspot.New(cfg.Hotspot)
		go hs.Run(ctx, func(f string, a ...any) { logf(f, a...) })
	}

	curBackoff := backoff
	lastIP := ""
	failStreak := 0
	rotateAfter := cfg.RotateAfterFails
	if rotateAfter <= 0 {
		rotateAfter = 3
	}

	for {
		if ctx.Err() != nil {
			logf("收到退出信号，停止。")
			return 0
		}
		reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.HTTPTimeoutSec)*time.Second)

		acc, err := activeAccount(cfg)
		if err != nil {
			logf("账号配置错误: %v（%s 后重试）", err, curBackoff)
			cancel()
			if !sleepCtx(ctx, curBackoff) {
				return 0
			}
			continue
		}

		info, err := netinfo.Detect(cfg.Interface, cfg.IP, cfg.MAC)
		if err != nil {
			// 可能网卡还没就绪/没拿到 IP，稍后重试
			logf("网卡未就绪: %v（%s 后重试）", err, curBackoff)
			cancel()
			if !sleepCtx(ctx, curBackoff) {
				return 0
			}
			curBackoff = nextBackoff(curBackoff, maxBackoff)
			continue
		}
		if info.IP != lastIP {
			logf("使用网卡 %s ip=%s mac=%s", info.Interface, info.IP, info.MAC)
			lastIP = info.IP
		}

		s, err := c.ChkStatus(reqCtx)
		if err != nil {
			logf("chkstatus 失败: %v（%s 后重试）", err, curBackoff)
			cancel()
			if !sleepCtx(ctx, curBackoff) {
				return 0
			}
			curBackoff = nextBackoff(curBackoff, maxBackoff)
			continue
		}
		if s.Online() {
			if verbose {
				logf("在线: %s", s.Summary())
			}
			curBackoff = backoff
			failStreak = 0
			cancel()
			if !sleepCtx(ctx, checkEvery) {
				return 0
			}
			continue
		}

		// 不在线 -> 用当前账号登录
		r, err := doLogin(reqCtx, cfg, c, acc, info, verbose)
		if err == nil && !r.OK() {
			// 账号问题（密码错/已在线/欠费/达上限）才计入轮换失败；
			// 传输层异常（超时/连接失败）是网络问题，换账号也没用，单独退避。
			failStreak++
			logf("登录未成功（%s%s）: %s，连续失败 %d/%d", acc.Username, acc.ISPSuffix,
				strings.TrimSpace(r.Msg), failStreak, rotateAfter)
		}
		cancel()
		if err != nil {
			logf("登录请求异常（%s%s）: %v（%s 后重试）", acc.Username, acc.ISPSuffix, err, curBackoff)
			if !sleepCtx(ctx, curBackoff) {
				return 0
			}
			curBackoff = nextBackoff(curBackoff, maxBackoff)
			continue
		}
		logf("登录（%s%s）: %s", acc.Username, acc.ISPSuffix, r.String())
		if r.OK() {
			curBackoff = backoff
			if !sleepCtx(ctx, 2*time.Second) {
				return 0
			}
			// 复核
			vctx, vcancel := context.WithTimeout(ctx, time.Duration(cfg.HTTPTimeoutSec)*time.Second)
			vs, verr := c.ChkStatus(vctx)
			vcancel()
			if verr == nil {
				logf("复核: %s", vs.Summary())
				if vs.Online() {
					failStreak = 0
					if !sleepCtx(ctx, checkEvery) {
						return 0
					}
					continue
				}
			} else if verbose {
				logf("复核 chkstatus 失败: %v", verr)
			}
			// 登录返回成功但复核不在线：当作失败处理，可能触发轮换
			failStreak++
			if tryRotate(cfg, &failStreak, rotateAfter, verbose) {
				continue
			}
			if !sleepCtx(ctx, curBackoff) {
				return 0
			}
			curBackoff = nextBackoff(curBackoff, maxBackoff)
			continue
		}

		// result 非 1：可能是账号已在别处在线/密码错误/欠费/达上限等
		if tryRotate(cfg, &failStreak, rotateAfter, verbose) {
			continue
		}
		if !sleepCtx(ctx, curBackoff) {
			return 0
		}
		curBackoff = nextBackoff(curBackoff, maxBackoff)
	}
}

// tryRotate 在连续失败达到阈值时切换到下一个账号。
func tryRotate(cfg *config.Config, failStreak *int, rotateAfter int, verbose bool) bool {
	if len(cfg.Accounts) < 2 || *failStreak < rotateAfter {
		return false
	}
	old := cfg.ActiveIndex()
	next := cfg.RotateAccount()
	*failStreak = 0
	if verbose {
		logf("账号 %s%s 连续失败 %d 次，轮换到 %s%s",
			cfg.Accounts[old].Username, cfg.Accounts[old].ISPSuffix, rotateAfter,
			cfg.Accounts[next].Username, cfg.Accounts[next].ISPSuffix)
	} else {
		logf("账号轮换: %d -> %d (%s%s)", old, next, cfg.Accounts[next].Username, cfg.Accounts[next].ISPSuffix)
	}
	if cfg.AccountsPersist {
		if err := config.SaveAccounts(cfg, ""); err != nil {
			logf("保存账号状态失败: %v", err)
		}
	}
	return true
}

func nextBackoff(cur, max time.Duration) time.Duration {
	cur *= 2
	if cur > max {
		return max
	}
	return cur
}

// sleepCtx 等待 d 或 ctx 取消；返回 false 表示被取消。
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func writeExampleConfig(path string) error {
	ex := config.Config{
		PortalHost:          "172.17.0.2",
		PortalScheme:        "http",
		ChkPort:             80,
		EportalPort:         801,
		Interface:           "auto",
		Username:            "2203340115",
		Password:            "在此填写密码",
		ISPSuffix:           "",
		AccountPref:         ",0,",
		RCN:                 "ZZVMPfZk",
		JsVersion:           "4.2.1",
		LoginMethod:         1,
		TerminalType:        1,
		RegisterMode:        1,
		ACLogout:            0,
		CheckIntervalSec:    30,
		HTTPTimeoutSec:      10,
		ReconnectBackoffSec: 10,
		MaxBackoffSec:       300,
		RotateAfterFails:    3,
		Accounts: []accounts.Account{
			{Username: "2203340115", Password: "在此填写密码", ISPSuffix: ""},
			{Username: "2201300223", Password: "在此填写密码", ISPSuffix: "@cmcc"},
		},
		Hotspot: config.HotspotConfig{
			Enabled:     false,
			Interface:   "wlan1",
			SSID:        "drcom-ap",
			HostapdConf: "/etc/hostapd/hostapd.conf",
		},
	}
	b, err := json.MarshalIndent(&ex, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o600)
}
