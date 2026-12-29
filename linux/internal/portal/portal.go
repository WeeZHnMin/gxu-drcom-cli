// Package portal 实现广西大学 Dr.COM eportal 网页认证协议。
// 行为与 Windows 端 scripts/drcom.mjs 及 portal 页面 page.js 对齐：
//   - 登录/注销：JSON 参数 AES-128-ECB(PKCS#7, key=5c1d5ad4dea0e8dd) -> base64 -> URL 编码，走 eportal 端口 801
//   - 在线状态：GET /drcom/chkstatus（JSONP，明文，走 80 端口）
//   - 在线列表：GET /eportal/portal/online_list（JSONP，明文）
package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// 默认值，与 portal 页面 / scripts/drcom.mjs 一致。
const (
	DefaultJsVersion    = "4.2.1"
	DefaultCallback     = "dr1001"
	DefaultLang         = "zh"
	DefaultAccountPref  = ",0,"
	DefaultRCN          = "ZZVMPfZk"
	DefaultLoginMethod  = 1
	DefaultTerminalType = 1
	DefaultEportalPort  = 801
	DefaultChkPort      = 80
	DefaultRegisterMode = 1
	DefaultLangBody     = "zh-cn"
)

// Client 是对 eportal 的 HTTP 客户端。
type Client struct {
	// Scheme http（页面 enable_https=0）
	Scheme string
	// Host portal 主机（IP 或域名），例如 172.17.0.2
	Host string
	// ChkPort chkstatus 端口，默认 80
	ChkPort int
	// EportalPort eportal 端口，默认 801
	EportalPort int

	JsVersion string
	Callback  string
	HTTP      *http.Client

	// Rand 返回 [500, 10499]，与页面 Math.floor(Math.random()*10000+500) 一致；测试可注入。
	Rand func() int

	// BindIF 非空时，所有请求的 socket 绑定到该网卡（SO_BINDTODEVICE）。
	// 用于多网卡环境下强制门户流量走指定网卡，不受系统默认路由影响。
	BindIF string
	dialer *net.Dialer
}

// NewClient 创建客户端，空字段使用默认值。
func NewClient(scheme, host string, chkPort, eportalPort int, timeout time.Duration) *Client {
	if scheme == "" {
		scheme = "http"
	}
	if chkPort == 0 {
		chkPort = DefaultChkPort
	}
	if eportalPort == 0 {
		eportalPort = DefaultEportalPort
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{
		Scheme:       scheme,
		Host:         host,
		ChkPort:      chkPort,
		EportalPort:  eportalPort,
		JsVersion:    DefaultJsVersion,
		Callback:     DefaultCallback,
		HTTP:         &http.Client{Timeout: timeout},
		Rand:         func() int { return rand.Intn(10000) + 500 },
	}
}

// SetBindInterface 让后续所有请求绑定到指定网卡（空字符串=解除绑定，走系统默认路由）。
func (c *Client) SetBindInterface(iface string) {
	c.BindIF = iface
	c.dialer = bindDialer(iface)
	if c.HTTP != nil {
		tr := &http.Transport{
			Proxy: http.ProxyFromEnvironment,
		}
		if c.dialer != nil {
			d := c.dialer
			tr.DialContext = d.DialContext
		}
		c.HTTP.Transport = tr
	}
}

func (c *Client) jsv() string {
	if c.JsVersion == "" {
		return DefaultJsVersion
	}
	return c.JsVersion
}

func (c *Client) cb() string {
	if c.Callback == "" {
		return DefaultCallback
	}
	return c.Callback
}

func (c *Client) rnd() int {
	if c.Rand == nil {
		return rand.Intn(10000) + 500
	}
	return c.Rand()
}

func (c *Client) chkBase() string {
	return fmt.Sprintf("%s://%s:%d", c.Scheme, c.Host, c.ChkPort)
}

func (c *Client) eportalBase() string {
	return fmt.Sprintf("%s://%s:%d", c.Scheme, c.Host, c.EportalPort)
}

// ChkStatus 对应 GET http://host/drcom/chkstatus?callback=dr1001&v=<rand>&lang=zh&jsVersion=4.2.1
func (c *Client) ChkStatus(ctx context.Context) (ChkStatus, error) {
	q := url.Values{}
	q.Set("callback", c.cb())
	q.Set("v", fmt.Sprint(c.rnd()))
	q.Set("lang", DefaultLang)
	q.Set("jsVersion", c.jsv())
	u := c.chkBase() + "/drcom/chkstatus?" + q.Encode()
	m, err := c.getJSONP(ctx, u)
	if err != nil {
		return nil, err
	}
	return ChkStatus(m), nil
}

// OnlineList 对应 GET http://host:801/eportal/portal/online_list?callback=dr1001&v=1&lang=zh&jsVersion=4.2.1&wlan_user_ip=<ip>
func (c *Client) OnlineList(ctx context.Context, ip string) (map[string]any, error) {
	q := url.Values{}
	q.Set("callback", c.cb())
	q.Set("v", "1")
	q.Set("lang", DefaultLang)
	q.Set("jsVersion", c.jsv())
	q.Set("wlan_user_ip", ip)
	u := c.eportalBase() + "/eportal/portal/online_list?" + q.Encode()
	return c.getJSONP(ctx, u)
}

// Login 对应 page.portal_api+'login'，参数顺序/类型与 drcom.mjs 一致。
func (c *Client) Login(ctx context.Context, p LoginPayload) (Response, error) {
	raw, err := marshalJSON(p)
	if err != nil {
		return Response{}, err
	}
	return c.postEncrypted(ctx, "login", raw)
}

// Logout 对应 page.portal_api+'logout'，参数顺序/类型与 drcom.mjs 一致。
func (c *Client) Logout(ctx context.Context, p LogoutPayload) (Response, error) {
	raw, err := marshalJSON(p)
	if err != nil {
		return Response{}, err
	}
	return c.postEncrypted(ctx, "logout", raw)
}

func (c *Client) postEncrypted(ctx context.Context, action string, jsonBody []byte) (Response, error) {
	enc, err := AESEncrypt(string(jsonBody), DefaultKey)
	if err != nil {
		return Response{}, err
	}
	q := url.Values{}
	q.Set("callback", c.cb())
	q.Set("jsVersion", c.jsv())
	q.Set("v", fmt.Sprint(c.rnd()))
	q.Set("lang", DefaultLang)
	u := c.eportalBase() + "/eportal/portal/" + action + "?params=" + url.QueryEscape(enc) + "&" + q.Encode()
	m, err := c.getJSONP(ctx, u)
	if err != nil {
		return Response{}, err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return Response{}, err
	}
	var r Response
	if err := json.Unmarshal(b, &r); err != nil {
		return Response{}, err
	}
	r.Fields = m
	return r, nil
}

var jsonpRe = regexp.MustCompile(`(?s)^\s*[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*\s*\((.*)\)\s*;?\s*$`)

// ParseJSONP 解析 dr1001({...}) 形式；也兼容纯 JSON。
func ParseJSONP(body []byte) (map[string]any, error) {
	s := strings.TrimSpace(string(body))
	if s == "" {
		return nil, fmt.Errorf("空响应")
	}
	if m := jsonpRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	var out map[string]any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		preview := s
		if len(preview) > 120 {
			preview = preview[:120] + "..."
		}
		return nil, fmt.Errorf("响应不是合法 JSON/JSONP: %v (前 120 字节: %q)", err, preview)
	}
	return out, nil
}

func (c *Client) getJSONP(ctx context.Context, u string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (drcom-linux)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return ParseJSONP(body)
}
