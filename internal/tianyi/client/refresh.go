package client

import (
	"fmt"
	"net/url"

	"github.com/pkg/errors"
)

// ---------------------------------------------------------------------------
// 天翼令牌自动续期
//
// 扫码登录时天翼下发两把「续期钥匙」：sessionKey 与 refreshToken。
// accessToken 快过期时拿钥匙换新令牌，不用重扫码。
//
// 两条换新链路，按确定性排序：
//  ① sessionKey → getAccessTokenBySsKey.action：登录流程本身就在用
//     这条链路（见 LoginQuery 第三步），确定性最高，优先走它。
//  ② refreshToken → open.e.189.cn/api/oauth2/refreshToken.do：社区项目
//     （cloud189-checkin 等）长期在用的 OAuth 续期接口，作兜底。
//     注意该接口有限流（429），调用方不要高频重试。
//
// 钥匙本身也会被天翼作废（改密码、异地登录、长期不用等），两条都失败时
// 调用方应提示用户重扫一次——频率从「每隔几天」降到「极少」。
// ---------------------------------------------------------------------------

// refreshBySessionKey 用 sessionKey 换新 accessToken（与登录第三步同一接口）。
func refreshBySessionKey(sessionKey string) (*AccessTokenResponse, error) {
	if sessionKey == "" {
		return nil, errors.New("sessionKey 为空")
	}
	var (
		respErr         = new(RespErr)
		accessTokenResp = new(AccessTokenResponse)
		values          = url.Values{}
	)
	if _, err := httpClient.R().
		SetForceResponseContentType("application/json").
		SetResult(accessTokenResp).SetError(&respErr).
		SetHeaders(signatureHeaderC(values, "sessionKey", sessionKey)).
		Get(fmt.Sprintf("%s/open/oauth2/getAccessTokenBySsKey.action?%s", ApiUrl, values.Encode())); err != nil {
		return nil, err
	}
	if respErr.HasError() {
		return nil, respErr
	}
	if accessTokenResp.AccessToken == "" {
		return nil, errors.New("sessionKey 续期未返回 accessToken")
	}
	accessTokenResp.SessionKey = sessionKey
	return accessTokenResp, nil
}

// refreshByRefreshToken 用 refreshToken 走 OAuth 接口换新 accessToken。
// clientId 8025431004 是社区项目通用的天翼云盘客户端 ID。
func refreshByRefreshToken(refreshToken string) (*AccessTokenResponse, error) {
	if refreshToken == "" {
		return nil, errors.New("refreshToken 为空")
	}
	var (
		respErr         = new(RespErr)
		accessTokenResp = new(AccessTokenResponse)
	)
	if _, err := httpClient.R().
		SetForceResponseContentType("application/json").
		SetResult(accessTokenResp).SetError(&respErr).
		SetFormData(map[string]string{
			"clientId":     "8025431004",
			"grantType":    "refresh_token",
			"refreshToken": refreshToken,
			"format":       "json",
		}).
		Post("https://open.e.189.cn/api/oauth2/refreshToken.do"); err != nil {
		return nil, err
	}
	if respErr.HasError() {
		return nil, respErr
	}
	if accessTokenResp.AccessToken == "" {
		return nil, errors.New("refreshToken 续期未返回 accessToken")
	}
	accessTokenResp.RefreshToken = refreshToken
	return accessTokenResp, nil
}

// RefreshAccessToken 用续期钥匙换新 accessToken：先 sessionKey（登录同款
// 链路），失败再 refreshToken（社区验证的 OAuth 接口）。两把钥匙都为空
// 或都失败时返回错误，调用方据此提示重扫。
func RefreshAccessToken(refreshToken, sessionKey string) (*AccessTokenResponse, error) {
	if refreshToken == "" && sessionKey == "" {
		return nil, errors.New("无续期钥匙（旧版登录未保存），需重新扫码一次")
	}
	var firstErr error
	if sessionKey != "" {
		resp, err := refreshBySessionKey(sessionKey)
		if err == nil {
			// 保留另一把钥匙，下次还能兜底
			resp.RefreshToken = refreshToken
			return resp, nil
		}
		firstErr = err
	}
	if refreshToken != "" {
		resp, err := refreshByRefreshToken(refreshToken)
		if err == nil {
			resp.SessionKey = sessionKey
			return resp, nil
		}
		if firstErr != nil {
			return nil, fmt.Errorf("sessionKey 续期失败（%v）；refreshToken 续期也失败（%w）", firstErr, err)
		}
		return nil, err
	}
	return nil, firstErr
}
