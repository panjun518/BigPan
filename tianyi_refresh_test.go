package main

import (
	"strings"
	"testing"
	"time"
)

func TestTianyiNeedsRefresh(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.Local)
	cases := []struct {
		name string
		acc  *Account
		want bool
	}{
		{"nil账号", nil, false},
		{"未登录", &Account{Provider: "tianyi"}, false},
		{"老账号无钥匙已过期", &Account{Cookie: "tok", TokenExpires: now.Add(-time.Hour).UnixMilli()}, false},
		{"有钥匙剩余7天", &Account{Cookie: "tok", TianyiSessionKey: "sk", TokenExpires: now.Add(7 * 24 * time.Hour).UnixMilli()}, false},
		{"有钥匙剩余23小时", &Account{Cookie: "tok", TianyiSessionKey: "sk", TokenExpires: now.Add(23 * time.Hour).UnixMilli()}, true},
		{"有refreshToken已过期", &Account{Cookie: "tok", TianyiRefreshToken: "rt", TokenExpires: now.Add(-time.Hour).UnixMilli()}, true},
		{"有钥匙刚好24小时", &Account{Cookie: "tok", TianyiSessionKey: "sk", TokenExpires: now.Add(24 * time.Hour).UnixMilli()}, false},
	}
	for _, c := range cases {
		if got := tianyiNeedsRefresh(c.acc, now); got != c.want {
			t.Errorf("%s: tianyiNeedsRefresh=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestTianyiExpiryNote(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.Local)
	if got := tianyiExpiryNote(nil, now); got != "" {
		t.Errorf("nil账号应返回空，got %q", got)
	}
	withKey := &Account{Cookie: "tok", TianyiSessionKey: "sk", TokenExpires: now.Add(7 * 24 * time.Hour).UnixMilli()}
	if got := tianyiExpiryNote(withKey, now); !strings.Contains(got, "自动续期") {
		t.Errorf("有钥匙未过期应提示自动续期，got %q", got)
	}
	expired := &Account{Cookie: "tok", TianyiSessionKey: "sk", TokenExpires: now.Add(-time.Hour).UnixMilli()}
	if got := tianyiExpiryNote(expired, now); !strings.Contains(got, "重新扫码") {
		t.Errorf("已过期应提示重扫，got %q", got)
	}
	noKey := &Account{Cookie: "tok", TokenExpires: now.Add(7 * 24 * time.Hour).UnixMilli()}
	if got := tianyiExpiryNote(noKey, now); !strings.Contains(got, "重扫一次即可开启自动续期") {
		t.Errorf("老账号应提示重扫开启自动续期，got %q", got)
	}
}

// ensureTianyiFresh 对无钥匙/未到期账号应原样返回、不打网络。
func TestEnsureTianyiFreshNoop(t *testing.T) {
	as, err := NewAccountStore(t.TempDir() + "/accounts.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := ensureTianyiFresh(as); got != nil {
		t.Errorf("无天翼账号应返回 nil，got %+v", got)
	}
	as.Put(Account{Provider: "tianyi", Cookie: "tok", TokenExpires: time.Now().Add(7 * 24 * time.Hour).UnixMilli()})
	got := ensureTianyiFresh(as)
	if got == nil || got.Cookie != "tok" {
		t.Errorf("未到期无钥匙应原样返回，got %+v", got)
	}
}
