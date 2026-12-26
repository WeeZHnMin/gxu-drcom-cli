package main

import (
	"testing"

	"drcom-linux/internal/config"
)

func TestTryRotateThresholdAndPersist(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"accounts":[{"username":"a","password":"p"},{"username":"b","password":"p","isp_suffix":"@cmcc"}],"rotate_after_fails":2}`))
	if err != nil {
		t.Fatal(err)
	}
	failStreak := 0
	if tryRotate(cfg, &failStreak, 2, false) {
		t.Fatal("未达阈值不应轮换")
	}
	failStreak = 1
	if tryRotate(cfg, &failStreak, 2, false) {
		t.Fatal("1 次失败不应轮换")
	}
	failStreak = 2
	if !tryRotate(cfg, &failStreak, 2, false) {
		t.Fatal("达到阈值应轮换")
	}
	if cfg.Active != 1 || failStreak != 0 {
		t.Fatalf("轮换后 active=%d failStreak=%d", cfg.Active, failStreak)
	}
}

func TestTryRotateSingleAccountNoop(t *testing.T) {
	cfg, _ := config.Parse([]byte(`{"username":"a","password":"p"}`))
	failStreak := 10
	if tryRotate(cfg, &failStreak, 1, false) {
		t.Fatal("单账号不应轮换")
	}
}

func TestTryRotateSkipsDisabled(t *testing.T) {
	cfg, _ := config.Parse([]byte(`{"accounts":[{"username":"a","password":"p"},{"username":"b","password":"p","disabled":true},{"username":"c","password":"p"}],"rotate_after_fails":1}`))
	failStreak := 1
	if !tryRotate(cfg, &failStreak, 1, false) {
		t.Fatal("应触发轮换")
	}
	if cfg.Active != 2 {
		t.Fatalf("应跳过 disabled 到 2，实际 %d", cfg.Active)
	}
}
