package anthropic

import (
	"context"
	"encoding/json"
	"io"

	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/providers/native"
)

func (p *Provider) sendMessages(ctx context.Context, req *domain.ChatRequest) (io.ReadCloser, error) {
	if p.subscription {
		return p.sendSubscriptionMessages(ctx, req)
	}
	var body []byte
	var err error
	if req.IsNative() {
		body, err = converter.NativeMessageBody(req)
	} else {
		converted := p.toClaudeRequest(req)
		converted.Stream = req.Stream
		body, err = json.Marshal(converted)
	}
	if err != nil {
		return nil, err
	}
	return native.Post(ctx, p.client, p.baseURL+"/v1/messages", req, body, p.setRequestHeaders, p.logger)
}

// message_start 的输出只是初值；只有最后一次内容之后的 message_delta 才能确认输出总量。
type messageObserver struct {
	usage          *claudeUsage
	outputReported bool
}

func (o *messageObserver) update(u *claudeUsage) {
	if u == nil {
		return
	}
	if u.OutputTokens > 0 {
		o.outputReported = true
	}
	o.usage = mergeUsage(o.usage, u)
}

func (o *messageObserver) tokens() *domain.TokenUsage {
	if o.usage == nil {
		return nil
	}
	u := o.usage.tokens()
	u.PartialOutput = !o.outputReported
	return u
}

func (o *messageObserver) decode(data []byte) domain.StreamDelta {
	var ev struct {
		Type    string          `json:"type"`
		Error   json.RawMessage `json:"error"`
		Message struct {
			Usage *claudeUsage `json:"usage"`
		} `json:"message"`
		Usage *claudeUsage `json:"usage"`
		Block struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content_block"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type == "" || ev.Type == "error" || (ev.Error != nil && string(ev.Error) != "null") {
		return domain.StreamDelta{Type: "error"}
	}
	d := domain.StreamDelta{Type: "event", EventType: ev.Type}
	switch ev.Type {
	case "message_start":
		o.usage = ev.Message.Usage
	case "content_block_start":
		d.HasOutput = ev.Block.Text != "" || ev.Block.Type == "tool_use" || ev.Block.Type == "server_tool_use"
	case "content_block_delta":
		d.HasOutput = true
	case "message_delta":
		o.update(ev.Usage)
	case "message_stop":
		d.Type = "done"
	}
	if d.HasOutput {
		o.outputReported = false
	}
	if ev.Type == "message_start" || ev.Type == "message_delta" || ev.Type == "message_stop" {
		d.Usage = o.tokens()
	}
	return d
}

// 后续事件可能用 0 占位。正值为最新累计值，不累加各帧。
func mergeUsage(initial, latest *claudeUsage) *claudeUsage {
	if initial == nil {
		return latest
	}
	merge := func(prev, next *int) *int {
		if next == nil || (*next <= 0 && prev != nil && *prev > 0) {
			return prev
		}
		return next
	}
	if latest.InputTokens == 0 {
		latest.InputTokens = initial.InputTokens
	}
	if latest.OutputTokens == 0 {
		latest.OutputTokens = initial.OutputTokens
	}
	latest.CachedTokens = merge(initial.CachedTokens, latest.CachedTokens)
	latest.CacheWriteTokens = merge(initial.CacheWriteTokens, latest.CacheWriteTokens)
	latest.Creation.FiveMinute = merge(initial.Creation.FiveMinute, latest.Creation.FiveMinute)
	latest.Creation.OneHour = merge(initial.Creation.OneHour, latest.Creation.OneHour)
	return latest
}
