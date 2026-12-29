package main

import (
	"fmt"
	"log"
	"sync"
	"time"

	tclient "bigpan/internal/tianyi/client"
)

// ---------------------------------------------------------------------------
// 天翼令牌自动续期
//
// 扫码登录时存下的 refreshToken/sessionKey 是「续期钥匙」：accessToken
// 过期或剩余不足 24 小时时，拿钥匙换新令牌并回写账号库，用户无感、
// 不用重扫。两处触发：
//   ① 播放取流前（tianyiCredOf 每次取凭证时顺带检查）；
//   ② 后台每 6 小时巡检（没人播放时也提前续好）。
//
// 钥匙也会被天翼作废（改密码/异地登录/长期不用）：续期失败明确记日志，
// 凭证按过期处理，播放时提示重扫——不静默假装成功。
// 老版本账号没存钥匙：行为与以前完全一致，过期重扫一次后自动续。
// ---------------------------------------------------------------------------

// tianyiRefreshAhead 剩余有效期不足这个时长就提前续期。
const tianyiRefreshAhead = 24 * time.Hour

var tianyiRefreshMu sync.Mutex // 续期串行化，避免并发重复换令牌

// tianyiNeedsRefresh 纯判断：凭证是否需要续期（已过期或剩余 <24h 且有钥匙）。
func tianyiNeedsRefresh(acc *Account, now time.Time) bool {
	if acc == nil || acc.Cookie == "" {
		return false
	}
	if acc.TianyiRefreshToken == "" && acc.TianyiSessionKey == "" {
		return false // 没钥匙（老账号），续不了，维持原行为
	}
	return acc.TokenExpires-now.UnixMilli() < tianyiRefreshAhead.Milliseconds()
}

// ensureTianyiFresh 必要时自动续期并回写账号库；返回续期后的账号
// （无需续期或续期失败时返回原账号，失败原因记日志）。
func ensureTianyiFresh(as *AccountStore) *Account {
	if as == nil {
		return nil
	}
	acc := as.Get("tianyi")
	if !tianyiNeedsRefresh(acc, time.Now()) {
		return acc
	}

	tianyiRefreshMu.Lock()
	defer tianyiRefreshMu.Unlock()

	// 锁内重读：可能刚被另一条路径（播放/巡检）续过
	acc = as.Get("tianyi")
	if !tianyiNeedsRefresh(acc, time.Now()) {
		return acc
	}

	resp, err := tclient.RefreshAccessToken(acc.TianyiRefreshToken, acc.TianyiSessionKey)
	if err != nil {
		log.Printf("[天翼] 令牌自动续期失败（%s）：%v —— 钥匙可能已被天翼作废，过期后需重新扫码一次", acc.Label, err)
		return acc
	}

	acc.Cookie = resp.AccessToken
	acc.TokenExpires = tianyiExpiresAt(resp.ExpiresIn)
	if resp.RefreshToken != "" {
		acc.TianyiRefreshToken = resp.RefreshToken
	}
	if resp.SessionKey != "" {
		acc.TianyiSessionKey = resp.SessionKey
	}
	as.Put(*acc)
	tianyiResetClients()   // 旧 token 的 API 门面不能复用
	dropAllPlayTargets()   // 旧令牌签发的直链作废，下次播放重新解析
	log.Printf("[天翼] 令牌已自动续期（%s），新过期时间 %s",
		acc.Label, time.UnixMilli(acc.TokenExpires).Format("2006-01-02 15:04"))
	return acc
}

// startTianyiTokenRefresher 后台巡检：每 6 小时检查一次天翼令牌，
// 快过期就提前续好。启动后先等 1 分钟避开开机高峰。
func startTianyiTokenRefresher(as *AccountStore) {
	if as == nil {
		return
	}
	goSafeLoop("天翼令牌续期", time.Minute, func() {
		log.Printf("[天翼] 令牌自动续期巡检已开启（每 6 小时检查，剩余不足 24 小时提前续期）")
		time.Sleep(time.Minute)
		ensureTianyiFresh(as)
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for range t.C {
			ensureTianyiFresh(as)
		}
	})
}

// tianyiExpiryNote 账号页展示用的一句话状态（到期时间/自动续期/需重扫）。
func tianyiExpiryNote(acc *Account, now time.Time) string {
	if acc == nil || acc.TokenExpires <= 0 {
		return ""
	}
	exp := time.UnixMilli(acc.TokenExpires)
	hasKey := acc.TianyiRefreshToken != "" || acc.TianyiSessionKey != ""
	switch {
	case now.After(exp) && hasKey:
		return fmt.Sprintf("令牌已过期，自动续期未成功，请重新扫码一次")
	case now.After(exp):
		return fmt.Sprintf("令牌已于 %s 过期，请重新扫码", exp.Format("2006-01-02 15:04"))
	case hasKey:
		return fmt.Sprintf("令牌 %s 到期，已开启自动续期", exp.Format("2006-01-02 15:04"))
	default:
		return fmt.Sprintf("令牌 %s 到期，过期后重扫一次即可开启自动续期", exp.Format("2006-01-02 15:04"))
	}
}
