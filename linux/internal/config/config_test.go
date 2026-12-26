package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"drcom-linux/internal/accounts"
)

func TestParseDefaults(t *testing.T) {
	c, err := Parse([]byte(`{"username":"u1","password":"p1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.PortalHost != "172.17.0.2" || c.ChkPort != 80 || c.EportalPort != 801 {
		t.Fatalf("portal 默认值不对: %+v", c)
	}
	if c.AccountPref != ",0," || c.RCN != "ZZVMPfZk" || c.JsVersion != "4.2.1" {
		t.Fatalf("协议默认值不对: %+v", c)
	}
	if c.RotateAfterFails != 3 || c.Hotspot.CheckIntervalSec != 5 {
		t.Fatalf("轮换/热点默认值不对: %+v", c)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("单账号配置应有效: %v", err)
	}
}

func TestParseInvalidDefaults(t *testing.T) {
	// 负数/越界值必须被纠正或拒绝
	if _, err := Parse([]byte(`{"accounts":[{"username":"a","password":"b"}],"active":5}`)); err != nil {
		t.Fatal(err)
	}
	c, _ := Parse([]byte(`{"accounts":[{"username":"a","password":"b"}],"active":5}`))
	if err := c.Validate(); err == nil {
		t.Fatal("active 越界应校验失败")
	}
}

func TestActiveAndRotate(t *testing.T) {
	c, err := Parse([]byte(`{"accounts":[
		{"username":"a","password":"p"},
		{"username":"b","password":"p","disabled":true},
		{"username":"c","password":"p"}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.ActiveIndex() != 0 {
		t.Fatalf("默认 active 应为 0")
	}
	// 轮换应跳过 disabled 的 b
	if next := c.RotateAccount(); next != 2 {
		t.Fatalf("应跳过禁用账号到 2，实际 %d", next)
	}
	if next := c.RotateAccount(); next != 0 {
		t.Fatalf("应环绕回 0，实际 %d", next)
	}
	a, ok := c.ActiveAccount()
	if !ok || a.Username != "a" {
		t.Fatalf("ActiveAccount 不对: %+v %v", a, ok)
	}
}

func TestRotateAllDisabled(t *testing.T) {
	c, _ := Parse([]byte(`{"accounts":[{"username":"a","password":"p","disabled":true}]}`))
	// 全部禁用：轮换回到自身
	if next := c.RotateAccount(); next != 0 {
		t.Fatalf("全部禁用应返回 0，实际 %d", next)
	}
	if err := c.Validate(); err == nil {
		t.Fatal("全部禁用应校验失败")
	}
}

func TestValidateMissingAccount(t *testing.T) {
	c, _ := Parse([]byte(`{}`))
	if err := c.Validate(); err == nil {
		t.Fatal("无账号应校验失败")
	}
}

func TestValidateHotspotConflicts(t *testing.T) {
	base := `{"username":"u","password":"p","hotspot":{"enabled":true,"interface":"%s"},"interface":"%s"}`
	cases := []struct {
		name string
		hs   string
		iface string
		wantErr bool
	}{
		{"auto iface", "wlan1", "auto", true},
		{"same iface", "wlan1", "wlan1", true},
		{"ok", "wlan1", "wlan0", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := []byte(fmt.Sprintf(base, tc.hs, tc.iface))
			c, err := Parse(b)
			if err != nil {
				t.Fatal(err)
			}
			err = c.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("wantErr=%v got %v", tc.wantErr, err)
			}
		})
	}
}

func TestSaveAccountsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	raw := `{"username":"u","password":"p","accounts":[{"username":"a","password":"pa"},{"username":"b","password":"pb","isp_suffix":"@cmcc"}],"active":0}`
	if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	c.RotateAccount()
	if err := SaveAccounts(c, ""); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Active != 1 {
		t.Fatalf("active 应持久化为 1，实际 %d", c2.Active)
	}
	a, _ := c2.ActiveAccount()
	if a.Username != "b" || a.ISPSuffix != "@cmcc" {
		t.Fatalf("轮换后账号不对: %+v", a)
	}
	// 轮换后 fail_count 归零
	for i, x := range c2.Accounts {
		if x.FailCount != 0 {
			t.Fatalf("accounts[%d].FailCount 应归零: %d", i, x.FailCount)
		}
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	// Windows 上权限位由 NTFS 模拟，不校验 0600（Linux 上必须为 0600）
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("权限应保持 0600，实际 %o", fi.Mode().Perm())
	}
}

func TestSaveAccountsNoPath(t *testing.T) {
	c, _ := Parse([]byte(`{"username":"u","password":"p"}`))
	if err := SaveAccounts(c, ""); err == nil {
		t.Fatal("无路径应报错")
	}
}

func TestAccountsDefaultsNotClobbered(t *testing.T) {
	// 解析含 accounts 的配置时顶层 username/password 允许为空
	c, err := Parse([]byte(`{"accounts":[{"username":"a","password":"p"}],"hotspot":{"enabled":true,"interface":"wlan1"},"interface":"wlan0"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("多账号配置应有效: %v", err)
	}
	if len(c.Accounts) != 1 || c.Accounts[0] != (accounts.Account{Username: "a", Password: "p"}) {
		t.Fatalf("accounts 解析不对: %+v", c.Accounts)
	}
}
