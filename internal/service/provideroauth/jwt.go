// Package provideroauth 提供上游供应商 OAuth 授权与凭据生命周期管理。
package provideroauth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

type jwtClaims struct {
	Email     string
	AccountID string
	PlanType  string
	ExpiresAt time.Time
}

// decodeJWTClaims 解析 JWT payload 中的非敏感元数据（email、exp 及 OpenAI auth namespace）。
// 仅用于从 OAuth 令牌提取展示与路由头信息，不作为鉴权验签依据。
func decodeJWTClaims(token string) jwtClaims {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return jwtClaims{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return jwtClaims{}
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(payload, &raw) != nil {
		return jwtClaims{}
	}
	var out jwtClaims
	if v, ok := raw["email"]; ok {
		_ = json.Unmarshal(v, &out.Email)
	}
	if out.Email == "" {
		if v, ok := raw["https://api.openai.com/profile"]; ok {
			var profile struct {
				Email string `json:"email"`
			}
			if json.Unmarshal(v, &profile) == nil {
				out.Email = profile.Email
			}
		}
	}
	if v, ok := raw["exp"]; ok {
		var expFloat float64
		if json.Unmarshal(v, &expFloat) == nil && expFloat > 0 {
			out.ExpiresAt = time.Unix(int64(expFloat), 0)
		}
	}
	if v, ok := raw["https://api.openai.com/auth"]; ok {
		var authClaim struct {
			AccountID string `json:"chatgpt_account_id"`
			PlanType  string `json:"chatgpt_plan_type"`
		}
		if json.Unmarshal(v, &authClaim) == nil {
			out.AccountID = strings.TrimSpace(authClaim.AccountID)
			out.PlanType = strings.TrimSpace(authClaim.PlanType)
		}
	}
	out.Email = strings.TrimSpace(out.Email)
	return out
}

func mergeClaims(primary, fallback jwtClaims) jwtClaims {
	out := primary
	if out.Email == "" {
		out.Email = fallback.Email
	}
	if out.AccountID == "" {
		out.AccountID = fallback.AccountID
	}
	if out.PlanType == "" {
		out.PlanType = fallback.PlanType
	}
	if out.ExpiresAt.IsZero() {
		out.ExpiresAt = fallback.ExpiresAt
	}
	return out
}
