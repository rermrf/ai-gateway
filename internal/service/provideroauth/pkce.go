package provideroauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"ai-gateway/internal/errs"
)

func generatePKCE() (verifier, challenge, state string, err error) {
	verifierBytes := make([]byte, 32)
	if _, err := rand.Read(verifierBytes); err != nil {
		return "", "", "", fmt.Errorf("generate code_verifier: %w", err)
	}
	verifier = base64.RawURLEncoding.EncodeToString(verifierBytes)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])

	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return "", "", "", fmt.Errorf("generate state: %w", err)
	}
	state = hex.EncodeToString(stateBytes)
	return verifier, challenge, state, nil
}

// parseCallbackInput 从管理员粘贴的完整回调 URL（或显式 code/state）提取授权码与状态值。
func parseCallbackInput(callbackURL, code, state string) (string, string, error) {
	callbackURL = strings.TrimSpace(callbackURL)
	code = strings.TrimSpace(code)
	state = strings.TrimSpace(state)

	if callbackURL != "" {
		var query url.Values
		if strings.Contains(callbackURL, "://") {
			u, err := url.Parse(callbackURL)
			if err != nil {
				return "", "", errs.New(errs.CodeInvalidParameter, "回调 URL 格式无效，请完整复制浏览器地址栏链接")
			}
			query = u.Query()
		} else {
			rawQuery := strings.TrimPrefix(callbackURL, "?")
			if idx := strings.Index(rawQuery, "?"); idx >= 0 {
				rawQuery = rawQuery[idx+1:]
			}
			q, err := url.ParseQuery(rawQuery)
			if err != nil {
				return "", "", errs.New(errs.CodeInvalidParameter, "回调参数格式无效")
			}
			query = q
		}
		if oauthErr := strings.TrimSpace(query.Get("error")); oauthErr != "" {
			desc := strings.TrimSpace(query.Get("error_description"))
			if desc != "" {
				return "", "", errs.New(errs.CodeInvalidParameter, "OpenAI 授权被拒绝: "+desc)
			}
			return "", "", errs.New(errs.CodeInvalidParameter, "OpenAI 授权被拒绝: "+oauthErr)
		}
		if c := strings.TrimSpace(query.Get("code")); c != "" {
			code = c
		}
		if s := strings.TrimSpace(query.Get("state")); s != "" {
			state = s
		}
	}

	if code == "" {
		return "", "", errs.New(errs.CodeInvalidParameter, "回调链接中缺少授权码 code，请确认已完整复制地址栏 URL")
	}
	if state == "" {
		return "", "", errs.New(errs.CodeInvalidParameter, "回调链接中缺少状态参数 state，请重新发起授权")
	}
	return code, state, nil
}
