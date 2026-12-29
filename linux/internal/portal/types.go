package portal

import (
	"encoding/json"
	"fmt"
	"strings"
)

// LoginPayload 字段顺序必须与 scripts/drcom.mjs 的 data 对象一致（影响 AES 加密结果）。
type LoginPayload struct {
	LoginMethod  int    `json:"login_method"`
	UserAccount  string `json:"user_account"`
	UserPassword string `json:"user_password"`
	WlanUserIP   string `json:"wlan_user_ip"`
	WlanUserIPv6 string `json:"wlan_user_ipv6"`
	WlanUserMAC  string `json:"wlan_user_mac"`
	WlanACIP     string `json:"wlan_ac_ip"`
	WlanACName   string `json:"wlan_ac_name"`
	JsVersion    string `json:"jsVersion"`
	LoginT       string `json:"login_t"`
	JsStatus     string `json:"js_status"`
	IsPage       string `json:"is_page"`
	IsPageNew    int    `json:"is_page_new"`
	TerminalType int    `json:"terminal_type"`
	Lang         string `json:"lang"`
	Rcn          string `json:"rcn"`
}

// LogoutPayload 字段顺序必须与 scripts/drcom.mjs 的 data 对象一致。
type LogoutPayload struct {
	LoginMethod  int    `json:"login_method"`
	UserAccount  string `json:"user_account"`
	UserPassword string `json:"user_password"`
	ACLogout     int    `json:"ac_logout"`
	RegisterMode int    `json:"register_mode"`
	WlanUserIP   string `json:"wlan_user_ip"`
	WlanUserIPv6 string `json:"wlan_user_ipv6"`
	WlanVlanID   int    `json:"wlan_vlan_id"`
	WlanUserMAC  string `json:"wlan_user_mac"`
	WlanACIP     string `json:"wlan_ac_ip"`
	WlanACName   string `json:"wlan_ac_name"`
	JsVersion    string `json:"jsVersion"`
}

// NewLoginPayload 按 GXU 参数生成登录载荷。
// 账号格式：<account_prefix><username><isp_suffix>，如 ",0,2203340115@cmcc"。
func NewLoginPayload(username, password, ispSuffix, accountPrefix, ip, mac, rcn, jsVersion string, loginMethod, terminalType int) LoginPayload {
	if accountPrefix == "" {
		accountPrefix = DefaultAccountPref
	}
	if rcn == "" {
		rcn = DefaultRCN
	}
	if jsVersion == "" {
		jsVersion = DefaultJsVersion
	}
	if loginMethod == 0 {
		loginMethod = DefaultLoginMethod
	}
	if terminalType == 0 {
		terminalType = DefaultTerminalType
	}
	return LoginPayload{
		LoginMethod:  loginMethod,
		UserAccount:  accountPrefix + username + ispSuffix,
		UserPassword: password,
		WlanUserIP:   ip,
		WlanUserIPv6: "",
		WlanUserMAC:  mac,
		WlanACIP:     "",
		WlanACName:   "",
		JsVersion:    jsVersion,
		LoginT:       "0",
		JsStatus:     "0",
		IsPage:       "1",
		IsPageNew:    0, // 实际由 FillRandom 生成
		TerminalType: terminalType,
		Lang:         DefaultLangBody,
		Rcn:          rcn,
	}
}

// NewLogoutPayload 生成注销载荷（与 drcom.mjs logout 一致）。
func NewLogoutPayload(ip, mac, jsVersion string, loginMethod, registerMode, acLogout int) LogoutPayload {
	if jsVersion == "" {
		jsVersion = DefaultJsVersion
	}
	if loginMethod == 0 {
		loginMethod = DefaultLoginMethod
	}
	if registerMode == 0 {
		registerMode = DefaultRegisterMode
	}
	return LogoutPayload{
		LoginMethod:  loginMethod,
		UserAccount:  "drcom",
		UserPassword: "123",
		ACLogout:     acLogout,
		RegisterMode: registerMode,
		WlanUserIP:   ip,
		WlanUserIPv6: "",
		WlanVlanID:   0,
		WlanUserMAC:  mac,
		WlanACIP:     "",
		WlanACName:   "",
		JsVersion:    jsVersion,
	}
}

// Response 是 login/logout 的返回。
type Response struct {
	Result any            `json:"result"`
	Msg    string         `json:"msg"`
	Fields map[string]any `json:"-"` // 原始字段，便于诊断（如 ret_code、mcode）
}

// OK 判断 result 是否为 1 / "1" / "ok"（页面中 json.result==1||json.result=='ok'）。
func (r Response) OK() bool { return ResultOK(r.Result) }

// String 返回可读摘要。
func (r Response) String() string {
	return fmt.Sprintf("result=%v msg=%q", r.Result, r.Msg)
}

// ResultOK 兼容数字、字符串、布尔的 result 字段。
func ResultOK(v any) bool {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return err == nil && f == 1
	case float64:
		return x == 1
	case int:
		return x == 1
	case string:
		s := strings.TrimSpace(strings.ToLower(x))
		return s == "1" || s == "ok"
	case bool:
		return x
	}
	return false
}

// ChkStatus 是 /drcom/chkstatus 的返回（result: 0 不在线，1 在线，10 快速登录页）。
type ChkStatus map[string]any

// Result 返回原始 result。
func (s ChkStatus) Result() any { return s["result"] }

// Online 是否在线。
func (s ChkStatus) Online() bool { return ResultOK(s["result"]) }

// ResultNum 返回数字形式的 result（无法解析时为 -1）。
func (s ChkStatus) ResultNum() float64 {
	switch x := s["result"].(type) {
	case json.Number:
		f, err := x.Float64()
		if err == nil {
			return f
		}
		return -1
	case float64:
		return x
	case string:
		if x == "ok" {
			return 1
		}
		var f float64
		if _, err := fmt.Sscanf(x, "%g", &f); err == nil {
			return f
		}
	}
	return -1
}

// UID 当前在线账号（离线时为空）。
func (s ChkStatus) UID() string {
	if v, ok := s["uid"]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// Field 返回指定字段的字符串形式（不存在或为 nil 时返回空串）。
func (s ChkStatus) Field(name string) string {
	if v, ok := s[name]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// Summary 输出类似 diag.mjs 的状态摘要。
func (s ChkStatus) Summary() string {
	if !s.Online() {
		return fmt.Sprintf("result=%v (不在线)", s.Result())
	}
	return fmt.Sprintf("result=%v uid=%v olno=%v ispid=%v stime=%v etime=%v flow=%v time=%v actt=%v",
		s["result"], s["uid"], s["olno"], s["ispid"], s["stime"], s["etime"], s["flow"], s["time"], s["actt"])
}
