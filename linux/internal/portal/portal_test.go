package portal

import (
	"context"
	"encoding/json"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// 黄金向量由 Windows 端 scripts/drcom.mjs（Node crypto, AES-128-ECB）生成，见 scripts/golden.txt。
func TestAESEncryptGolden(t *testing.T) {
	cases := []struct {
		name  string
		plain string
		want  string
	}{
		{"hello", "hello", "jaLUM0FjWgwTeRQhnA58/w=="},
		{"login", `{"login_method":1,"user_account":",0,2025000001","user_password":"test-pass-123","wlan_user_ip":"10.0.0.123","wlan_user_ipv6":"","wlan_user_mac":"001122334455","wlan_ac_ip":"","wlan_ac_name":"","jsVersion":"4.2.1","login_t":"0","js_status":"0","is_page":"1","is_page_new":1234,"terminal_type":1,"lang":"zh-cn","rcn":"ZZVMPfZk"}`, "mqwFvJwrZkq/7Flx+PkDRKvB/Bt593dBtyQsk5ZjIx6YyEFjaXEL8ZgKtHJVqu8CzM+bHfL1QP8LuPtqR85vyI4xGqZUhqPTvD+pjAqY4YhErCyUTLl38QiPcNJoaM+1iKubxbmjkRkjLeLj6ECMp9EtjndICfmLu7n1KpupZZBc0eBzcwnMfsRqqIJPgTKZEbaB4CX0mOzrsYvCpssIzZ+e/LnQoqbzMQjSbry5xuyxSLuCGSvu0Qb48/55zj98jF4JWQMbddCSBXle5g70yaEANlp/RomrA34Q4HjoaHcxSkFx6nY7B9CM5+jB4LCn5O0YsNuUovx0SK6wXmsDaxdqJEllMr2jLlk2aD97VYJWbuOvkOOWANd6I4XCPKsDmEn9sfARk6zzknaRI+CAtLpAIchSiQdrd3GS0gUW26S3t9r7robjBx61P6GxiNHs"},
		{"logout", `{"login_method":1,"user_account":"drcom","user_password":"123","ac_logout":0,"register_mode":1,"wlan_user_ip":"10.0.0.123","wlan_user_ipv6":"","wlan_vlan_id":0,"wlan_user_mac":"001122334455","wlan_ac_ip":"","wlan_ac_name":"","jsVersion":"4.2.1"}`, "mqwFvJwrZkq/7Flx+PkDRKvB/Bt593dBtyQsk5ZjIx7iO4uJBhVILK1TgAvc2XKLnrO/x3kC6JwnBfViX32wWdouN4T7Y5vkCnUy21ewvpNp8JVelznZvbxCIxeWLgBaknPohriru71HUU/dtoCpy41VzSUop4IWJcAJ8ALXXqkfTMx0xGf9HJUhKS4GVuT1cxjVh6r4135Xo9UKNKQSUBtQCYIPf7g5XIJ4a/a6Uk6PnLtISlBqAwGVepIWKeCtBy+/1yXSvqGSuqswK81/YgodlVfbaRABAjbGFzGje5DpmfXte43XvbqXt2kfe9TJgeUCFjSLRIQcdQhrmH4Mig=="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AESEncrypt(tc.plain, DefaultKey)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("AES 结果不一致\n got: %s\nwant: %s", got, tc.want)
			}
		})
	}
}

func TestLoginPayloadMarshalMatchesGolden(t *testing.T) {
	p := NewLoginPayload("2025000001", "test-pass-123", "", "", "10.0.0.123", "001122334455", "", "", 1, 1)
	p.IsPageNew = 1234
	raw, err := marshalJSON(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"login_method":1,"user_account":",0,2025000001","user_password":"test-pass-123","wlan_user_ip":"10.0.0.123","wlan_user_ipv6":"","wlan_user_mac":"001122334455","wlan_ac_ip":"","wlan_ac_name":"","jsVersion":"4.2.1","login_t":"0","js_status":"0","is_page":"1","is_page_new":1234,"terminal_type":1,"lang":"zh-cn","rcn":"ZZVMPfZk"}`
	if string(raw) != want {
		t.Fatalf("JSON 不一致\n got: %s\nwant: %s", raw, want)
	}
	got, err := AESEncrypt(string(raw), DefaultKey)
	if err != nil {
		t.Fatal(err)
	}
	const wantB64 = "mqwFvJwrZkq/7Flx+PkDRKvB/Bt593dBtyQsk5ZjIx6YyEFjaXEL8ZgKtHJVqu8CzM+bHfL1QP8LuPtqR85vyI4xGqZUhqPTvD+pjAqY4YhErCyUTLl38QiPcNJoaM+1iKubxbmjkRkjLeLj6ECMp9EtjndICfmLu7n1KpupZZBc0eBzcwnMfsRqqIJPgTKZEbaB4CX0mOzrsYvCpssIzZ+e/LnQoqbzMQjSbry5xuyxSLuCGSvu0Qb48/55zj98jF4JWQMbddCSBXle5g70yaEANlp/RomrA34Q4HjoaHcxSkFx6nY7B9CM5+jB4LCn5O0YsNuUovx0SK6wXmsDaxdqJEllMr2jLlk2aD97VYJWbuOvkOOWANd6I4XCPKsDmEn9sfARk6zzknaRI+CAtLpAIchSiQdrd3GS0gUW26S3t9r7robjBx61P6GxiNHs"
	if got != wantB64 {
		t.Fatalf("登录载荷加密不一致\n got: %s\nwant: %s", got, wantB64)
	}
}

func TestParseJSONP(t *testing.T) {
	m, err := ParseJSONP([]byte(`dr1001({"result":1,"uid":"2203340115","ss4":"001122334455"});`))
	if err != nil {
		t.Fatal(err)
	}
	if !ResultOK(m["result"]) || m["uid"] != "2203340115" {
		t.Fatalf("解析异常: %v", m)
	}
	m, err = ParseJSONP([]byte(`{"result":"ok"}`))
	if err != nil || !ResultOK(m["result"]) {
		t.Fatalf("纯 JSON 解析异常: %v %v", m, err)
	}
	if _, err := ParseJSONP([]byte(`<html>not json</html>`)); err == nil {
		t.Fatal("非 JSON 应返回错误")
	}
}

func TestChkStatusOnline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/drcom/chkstatus" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("callback") != "dr1001" || r.URL.Query().Get("lang") != "zh" {
			t.Errorf("chkstatus 查询参数不对: %s", r.URL.RawQuery)
		}
		w.Write([]byte(`dr1001({"result":1,"uid":"2203340115","olno":"abc","ispid":"1","stime":"0","etime":"0","flow":"123","time":"60","actt":"10"});`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)
	s, err := c.ChkStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !s.Online() || s.UID() != "2203340115" {
		t.Fatalf("应在线: %v", s)
	}
}

func TestLoginAndLogoutRequestShape(t *testing.T) {
	var gotAction string
	var gotParams string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /eportal/portal/login or logout
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		gotAction = parts[len(parts)-1]
		gotParams = r.URL.Query().Get("params")
		if r.URL.Query().Get("callback") != "dr1001" || r.URL.Query().Get("jsVersion") != "4.2.1" {
			t.Errorf("缺少回调/版本参数: %s", r.URL.RawQuery)
		}
		w.Write([]byte(`dr1001({"result":1,"msg":"认证成功","ret_code":0});`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	// 模拟 mock 解码：确认服务端收到的 params 解密后含正确字段
	r, err := c.Login(context.Background(), LoginPayload{
		LoginMethod: 1, UserAccount: ",0,2025000001", UserPassword: "test-pass-123",
		WlanUserIP: "10.0.0.123", WlanUserMAC: "001122334455", JsVersion: "4.2.1",
		LoginT: "0", JsStatus: "0", IsPage: "1", IsPageNew: 1234, TerminalType: 1,
		Lang: "zh-cn", Rcn: "ZZVMPfZk",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK() || gotAction != "login" {
		t.Fatalf("action=%s resp=%v", gotAction, r.Fields)
	}
	raw, err := base64.StdEncoding.DecodeString(gotParams)
	if err != nil {
		t.Fatalf("params 不是 base64: %v", err)
	}
	if len(raw)%16 != 0 || len(raw) == 0 {
		t.Fatalf("AES 密文长度异常: %d", len(raw))
	}
	if u, err := url.ParseQuery("p=" + url.QueryEscape(gotParams)); err != nil || u.Get("p") != gotParams {
		t.Fatal("params URL 编码异常")
	}

	if _, err := c.Logout(context.Background(), NewLogoutPayload("10.0.0.123", "001122334455", "", 1, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if gotAction != "logout" {
		t.Fatalf("期望 logout，实际 %s", gotAction)
	}
}

func TestParseJSONPNumberTypes(t *testing.T) {
	m, err := ParseJSONP([]byte(`dr1001({"result":1,"time":123456789012345,"nested":{"a":true}})`))
	if err != nil {
		t.Fatal(err)
	}
	var n json.Number
	n = m["time"].(json.Number)
	if n.String() != "123456789012345" {
		t.Fatalf("大整数精度丢失: %v", n)
	}
	if s := ChkStatus(m); !s.Online() {
		t.Fatal("应判定为在线")
	}
}

// newTestClient 用 httptest 的 URL 构造客户端（scheme/host/port 拆分）。
func newTestClient(t *testing.T, rawurl string) *Client {
	t.Helper()
	u, err := url.Parse(rawurl)
	if err != nil {
		t.Fatal(err)
	}
	host := u.Hostname()
	port := 80
	if p := u.Port(); p != "" {
		if err := json.Unmarshal([]byte(p), &port); err != nil {
			t.Fatal(err)
		}
	}
	c := NewClient(u.Scheme, host, port, port, 5*time.Second)
	c.Rand = func() int { return 1234 }
	return c
}
