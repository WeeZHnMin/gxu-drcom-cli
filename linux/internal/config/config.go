// Package config 读取 drcom-linux 的 JSON 配置文件。
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"drcom-linux/internal/accounts"
	"drcom-linux/internal/portal"
)

// HotspotConfig 控制 watch 模式下的 hostapd 热点守护。
type HotspotConfig struct {
	// Enabled 是否启用热点守护。
	Enabled bool `json:"enabled"`
	// Interface 热点网卡（与上网网卡不同；AP 模式网卡）。
	Interface string `json:"interface"`
	// SSID / Passphrase 仅用于日志/示例；实际配置以 hostapd_conf 为准。
	SSID       string `json:"ssid,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
	// HostapdConf hostapd 配置文件路径（默认 /etc/hostapd/hostapd.conf）。
	HostapdConf string `json:"hostapd_conf,omitempty"`
	// HostapdBin hostapd 可执行文件（默认 hostapd，走 PATH）。
	HostapdBin string `json:"hostapd_bin,omitempty"`
	// CheckIntervalSec 守护检查间隔（默认 5 秒）。
	CheckIntervalSec int `json:"check_interval_sec,omitempty"`
	// ConfigFile 是当前 drcom 配置文件路径，用于持久化 active 账号。
	ConfigFile string `json:"-"`
}

// Config 是配置文件结构。字段均有与广西大学 portal 对齐的默认值。
type Config struct {
	// PortalHost eportal/drcom 主机（IP 或域名）。默认 172.17.0.2。
	PortalHost string `json:"portal_host"`
	// PortalScheme http 或 https。默认 http。
	PortalScheme string `json:"portal_scheme"`
	// ChkPort chkstatus 端口。默认 80。
	ChkPort int `json:"chk_port"`
	// EportalPort eportal 端口。默认 801。
	EportalPort int `json:"eportal_port"`

	// Interface 网卡名；留空或 "auto" 自动选择带默认路由的网卡。
	Interface string `json:"interface"`
	// IP 手动指定 wlan_user_ip；留空自动取网卡 IPv4。
	IP string `json:"ip"`
	// MAC 手动指定 wlan_user_mac（12 位十六进制，不带分隔符）；留空自动取网卡 MAC。
	MAC string `json:"mac"`

	// 单账号（兼容旧配置）；accounts 非空时优先使用 accounts。
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
	ISPSuffix    string `json:"isp_suffix,omitempty"` // 如 "@cmcc"、"@unicom"、"@telecom"
	AccountPref  string `json:"account_prefix"`       // 默认 ",0,"
	RCN          string `json:"rcn"`                  // 默认 "ZZVMPfZk"
	JsVersion    string `json:"js_version"`           // 默认 "4.2.1"
	LoginMethod  int    `json:"login_method"`         // 默认 1
	TerminalType int    `json:"terminal_type"`        // 默认 1
	RegisterMode int    `json:"register_mode"`        // 默认 1
	ACLogout     int    `json:"ac_logout"`            // 默认 0

	// 多账号与轮换
	Accounts        []accounts.Account `json:"accounts,omitempty"`
	Active          int                `json:"active,omitempty"`           // 当前 active 索引（持久化）
	AccountsPersist bool               `json:"accounts_persist,omitempty"` // 轮换后写回配置文件
	RotateAfterFails int               `json:"rotate_after_fails,omitempty"` // 连续失败几次后切账号，默认 3

	// Hotspot hostapd 热点守护
	Hotspot HotspotConfig `json:"hotspot,omitempty"`

	// CheckIntervalSec watch 模式下两次在线检查间隔。默认 30。
	CheckIntervalSec int `json:"check_interval_sec"`
	// HTTPTimeoutSec 单次 HTTP 超时。默认 10。
	HTTPTimeoutSec int `json:"http_timeout_sec"`
	// ReconnectBackoffSec 失败后的初始重试间隔。默认 10。
	ReconnectBackoffSec int `json:"reconnect_backoff_sec"`
	// MaxBackoffSec 失败重试间隔上限。默认 300。
	MaxBackoffSec int `json:"max_backoff_sec"`

	// 运行期字段，不参与 JSON。
	configPath string
}

// Load 从路径读取配置，缺失字段用默认值补齐，并记录路径用于持久化。
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, err
	}
	c.configPath = path
	c.Hotspot.ConfigFile = path
	return c, nil
}

// Parse 解析 JSON 配置并补齐默认值。
func Parse(b []byte) (*Config, error) {
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	c.applyDefaults()
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.PortalHost == "" {
		c.PortalHost = "172.17.0.2"
	}
	if c.PortalScheme == "" {
		c.PortalScheme = "http"
	}
	if c.ChkPort == 0 {
		c.ChkPort = portal.DefaultChkPort
	}
	if c.EportalPort == 0 {
		c.EportalPort = portal.DefaultEportalPort
	}
	if c.AccountPref == "" {
		c.AccountPref = portal.DefaultAccountPref
	}
	if c.RCN == "" {
		c.RCN = portal.DefaultRCN
	}
	if c.JsVersion == "" {
		c.JsVersion = portal.DefaultJsVersion
	}
	if c.LoginMethod == 0 {
		c.LoginMethod = portal.DefaultLoginMethod
	}
	if c.TerminalType == 0 {
		c.TerminalType = portal.DefaultTerminalType
	}
	if c.RegisterMode == 0 {
		c.RegisterMode = portal.DefaultRegisterMode
	}
	if c.CheckIntervalSec == 0 {
		c.CheckIntervalSec = 30
	}
	if c.HTTPTimeoutSec == 0 {
		c.HTTPTimeoutSec = 10
	}
	if c.ReconnectBackoffSec == 0 {
		c.ReconnectBackoffSec = 10
	}
	if c.MaxBackoffSec == 0 {
		c.MaxBackoffSec = 300
	}
	if c.RotateAfterFails == 0 {
		c.RotateAfterFails = 3
	}
	if c.Hotspot.CheckIntervalSec == 0 {
		c.Hotspot.CheckIntervalSec = 5
	}
	if c.Hotspot.HostapdConf == "" {
		c.Hotspot.HostapdConf = "/etc/hostapd/hostapd.conf"
	}
	if c.Hotspot.HostapdBin == "" {
		c.Hotspot.HostapdBin = "hostapd"
	}
	if c.Active < 0 {
		c.Active = 0
	}
}

// Validate 校验配置完整性（账号、端口、热点的必要项）。
func (c *Config) Validate() error {
	if len(c.Accounts) > 0 {
		if c.Active < 0 || c.Active >= len(c.Accounts) {
			return fmt.Errorf("active=%d 超出 accounts 范围 [0,%d)", c.Active, len(c.Accounts))
		}
		allDisabled := true
		for i, a := range c.Accounts {
			if a.Username == "" || a.Password == "" {
				return fmt.Errorf("accounts[%d] 缺少 username 或 password", i)
			}
			if !a.Disabled {
				allDisabled = false
			}
		}
		if allDisabled {
			return fmt.Errorf("accounts 中所有账号都被 disabled")
		}
	} else if c.Username == "" || c.Password == "" {
		return fmt.Errorf("缺少 username/password（或配置 accounts 数组）")
	}
	if c.ChkPort <= 0 || c.ChkPort > 65535 || c.EportalPort <= 0 || c.EportalPort > 65535 {
		return fmt.Errorf("端口无效: chk_port=%d eportal_port=%d", c.ChkPort, c.EportalPort)
	}
	if c.Hotspot.Enabled && c.Hotspot.Interface == "" {
		return fmt.Errorf("hotspot.enabled=true 时必须指定 hotspot.interface")
	}
	if c.Hotspot.Enabled && (c.Interface == "" || c.Interface == "auto") {
		// 上网网卡是 auto 时，热点网卡必须显式指定，避免选到同一块
		return fmt.Errorf("hotspot 启用时配置 interface 不能为 auto（需明确指定上网网卡，避免与 hotspot.interface 冲突）")
	}
	if c.Hotspot.Enabled && c.Hotspot.Interface == c.Interface {
		return fmt.Errorf("hotspot.interface 与上网 interface 不能是同一块网卡 (%s)", c.Interface)
	}
	return nil
}

// Client 根据配置创建 portal 客户端。
func (c *Config) Client() *portal.Client {
	return portal.NewClient(c.PortalScheme, c.PortalHost, c.ChkPort, c.EportalPort,
		timeDuration(c.HTTPTimeoutSec))
}

// ActiveIndex 返回当前账号索引（多账号模式）。
func (c *Config) ActiveIndex() int {
	if len(c.Accounts) == 0 {
		return 0
	}
	if c.Active < 0 || c.Active >= len(c.Accounts) {
		return 0
	}
	return c.Active
}

// ActiveAccount 返回当前生效账号（多账号优先）。
func (c *Config) ActiveAccount() (accounts.Account, bool) {
	if len(c.Accounts) > 0 {
		return c.Accounts[c.ActiveIndex()], true
	}
	if c.Username == "" && c.Password == "" {
		return accounts.Account{}, false
	}
	return accounts.Account{Username: c.Username, Password: c.Password, ISPSuffix: c.ISPSuffix}, true
}

// RotateAccount 切换到下一个未禁用的账号，返回新索引。
func (c *Config) RotateAccount() int {
	n := len(c.Accounts)
	if n == 0 {
		return 0
	}
	cur := c.ActiveIndex()
	for i := 1; i <= n; i++ {
		next := (cur + i) % n
		if !c.Accounts[next].Disabled {
			c.Active = next
			return next
		}
	}
	return cur
}

// SaveAccounts 把 active 与账号状态原子写回配置文件（保留密码权限 0600）。
// path 为空时使用 Load 时记录的路径。
func SaveAccounts(c *Config, path string) error {
	if path == "" {
		path = c.configPath
	}
	if path == "" {
		return fmt.Errorf("未知配置文件路径，无法保存")
	}
	// 保留 accounts 里的运行时 fail_count 为 0（轮换后重置）
	for i := range c.Accounts {
		c.Accounts[i].FailCount = 0
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	// 尽量保留原文件权限
	if fi, err := os.Stat(path); err == nil {
		_ = os.Chmod(tmp, fi.Mode().Perm())
	}
	return os.Rename(tmp, path)
}

// Dir 返回配置文件所在目录（用于日志等）。
func (c *Config) Dir() string {
	if c.configPath == "" {
		return "."
	}
	return filepath.Dir(c.configPath)
}
