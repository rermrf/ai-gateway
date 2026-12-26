package anthropic

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strings"

	"ai-gateway/internal/errs"
)

type cacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitempty"`
}

// 只管理网关重建的 Messages。原生调用的断点由调用方选择。
func encodeConvertedMessages(req *messagesRequest, ttl string) ([]byte, error) {
	if ttl == "off" {
		return json.Marshal(req)
	}
	cc := &cacheControl{Type: "ephemeral", TTL: ttl}
	var system []contentBlock
	if strings.TrimSpace(req.System) != "" {
		// system 断点已经覆盖前面的工具定义。
		system = []contentBlock{{Type: "text", Text: req.System, CacheControl: cc}}
	} else if n := len(req.Tools); n > 0 {
		req.Tools[n-1].CacheControl = cc
	}
	// 长工具链可能超过上游的 20 块回看范围，再保留前一次用户/工具结果的边界。
	users := 0
	for i := len(req.Messages) - 1; i >= 0; i-- {
		msg := req.Messages[i]
		if msg.Role != "user" {
			continue
		}
		placed := false
		for j := len(msg.Content) - 1; j >= 0; j-- {
			b := &msg.Content[j]
			if (b.Type == "text" && strings.TrimSpace(b.Text) != "") || b.Type == "tool_result" || b.Type == "image" {
				b.CacheControl = cc
				placed = true
				break
			}
		}
		if placed {
			users++
			if users == 2 || len(req.Messages) < 4 {
				break
			}
		}
	}
	return json.Marshal(struct {
		*messagesRequest
		System []contentBlock `json:"system,omitempty"`
	}{req, system})
}

// inspectCache 只读取协议规定的断点位置，不遍历工具参数、JSON schema 或工具结果正文。
func inspectCache(body []byte) ([32]byte, error) {
	type block struct {
		Type    string        `json:"type"`
		Control *cacheControl `json:"cache_control"`
	}
	var payload struct {
		Tools    json.RawMessage `json:"tools"`
		System   json.RawMessage `json:"system"`
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Control *cacheControl `json:"cache_control"`
	}
	var empty [32]byte
	if json.Unmarshal(body, &payload) != nil {
		return empty, errs.ErrInvalidRequest
	}
	count := 0
	short := false
	check := func(b block) error {
		if b.Control == nil {
			return nil
		}
		count++
		if count > 4 {
			return errs.New(errs.CodeInvalidRequest, "Claude accepts at most four cache breakpoints, including top-level cache_control")
		}
		if b.Type == "thinking" || b.Type == "redacted_thinking" {
			return errs.New(errs.CodeInvalidRequest, "Claude thinking blocks cannot carry cache_control")
		}
		switch b.Control.TTL {
		case "", "5m":
			short = true
		case "1h":
			if short {
				return errs.New(errs.CodeInvalidRequest, "Claude 1h cache breakpoints must precede 5m breakpoints")
			}
		default:
			return errs.New(errs.CodeInvalidRequest, "Claude cache_control.ttl must be 5m or 1h")
		}
		return nil
	}
	blocks := func(raw json.RawMessage) error {
		if len(raw) == 0 || raw[0] != '[' || (!bytes.Contains(raw, []byte("cache_control")) && !bytes.Contains(raw, []byte(`\u`))) {
			return nil
		}
		var items []block
		if json.Unmarshal(raw, &items) != nil {
			return errs.ErrInvalidRequest
		}
		for _, item := range items {
			if err := check(item); err != nil {
				return err
			}
		}
		return nil
	}
	if err := blocks(payload.Tools); err != nil {
		return empty, err
	}
	if err := blocks(payload.System); err != nil {
		return empty, err
	}
	for _, msg := range payload.Messages {
		if err := blocks(msg.Content); err != nil {
			return empty, err
		}
	}
	if err := check(block{Control: payload.Control}); err != nil {
		return empty, err
	}

	// 只观测固定部分，历史追加不影响比较。原始请求和摘要都不进入审计。
	h := sha256.New()
	h.Write(payload.Tools)
	h.Write([]byte{0})
	h.Write(payload.System)
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest, nil
}
