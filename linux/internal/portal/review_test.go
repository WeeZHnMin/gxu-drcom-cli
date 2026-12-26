package portal

import "testing"

func TestChkStatusNotOnline(t *testing.T) {
	s := ChkStatus{"result": 0, "uid": ""}
	if s.Online() { t.Fatal("result=0 不应判在线") }
	if s.Summary() == "" { t.Fatal("Summary 不应为空") }
}

func TestResultOKTypes(t *testing.T) {
	for _, v := range []any{1, "1", "ok", "OK", true} {
		if !ResultOK(v) { t.Fatalf("%v 应 OK", v) }
	}
	for _, v := range []any{0, "0", "fail", false, nil, ""} {
		if ResultOK(v) { t.Fatalf("%v 不应 OK", v) }
	}
}

func TestLoginPayloadAccountPrefix(t *testing.T) {
	p := NewLoginPayload("u1", "pw", "@cmcc", "", "1.2.3.4", "aabbccddeeff", "", "", 0, 0)
	if p.UserAccount != ",0,u1@cmcc" {
		t.Fatalf("账号拼接不对: %q", p.UserAccount)
	}
	if p.LoginMethod != 1 || p.TerminalType != 1 || p.Rcn != "ZZVMPfZk" || p.JsVersion != "4.2.1" {
		t.Fatalf("默认值不对: %+v", p)
	}
}
