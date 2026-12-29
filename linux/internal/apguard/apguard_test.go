package apguard

import (
	"context"
	"strings"
	"testing"
	"time"

	"drcom-linux/internal/config"
)

func TestReenableAPWhenDisconnected(t *testing.T) {
	var calls []string
	active := false
	w := New(config.APGuardConfig{Enabled: true, Connection: "WeizmComp", CheckIntervalSec: 1})
	w.ifaceExists = func(string) bool { return true }
	w.nm = func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		if len(args) >= 2 && args[0] == "-t" {
			if active {
				return "GXU-WLAN\nWeizmComp\n", nil
			}
			return "GXU-WLAN\n", nil
		}
		active = true
		return "active", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	w.Run(ctx, func(string, ...any) {})
	if len(calls) == 0 {
		t.Fatal("应至少调用一次 nmcli")
	}
	foundUp := false
	for _, c := range calls {
		if c == "con up WeizmComp" {
			foundUp = true
		}
	}
	if !foundUp {
		t.Fatalf("应在未激活时拉起热点，calls=%v", calls)
	}
}

func TestSkipWhenActivated(t *testing.T) {
	upCalled := false
	w := New(config.APGuardConfig{Enabled: true, Connection: "WeizmComp", CheckIntervalSec: 1})
	w.ifaceExists = func(string) bool { return true }
	w.nm = func(args ...string) (string, error) {
		if len(args) >= 2 && args[1] == "up" {
			upCalled = true
		}
		return "GXU-WLAN\nWeizmComp\n", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	w.Run(ctx, nil)
	if upCalled {
		t.Fatal("已激活时不应再 con up")
	}
}

func TestNoCrashWhenIfacesMissing(t *testing.T) {
	w := New(config.APGuardConfig{Enabled: true, Connection: "WeizmComp", Interface: "wlxmissing", CheckIntervalSec: 1})
	w.ifaceExists = func(string) bool { return false }
	upCalled := false
	w.nm = func(args ...string) (string, error) {
		if len(args) >= 2 && args[1] == "up" {
			upCalled = true
		}
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	w.Run(ctx, nil)
	if upCalled {
		t.Fatal("网卡不存在时不应尝试拉起")
	}
}

func TestDisabledByConfig(t *testing.T) {
	w := New(config.APGuardConfig{Enabled: false, Connection: "WeizmComp", CheckIntervalSec: 1})
	if !w.Disabled() {
		t.Fatal("Enabled=false 应视为关闭")
	}
}
