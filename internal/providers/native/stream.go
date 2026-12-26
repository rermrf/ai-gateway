package native

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"strings"
	"time"

	"ai-gateway/internal/domain"
)

const maxEventBytes = 16 << 20

// Stream 保留 SSE 帧中的 id、event、retry 及多行 data。回调只提取统计和终态，
// 失败帧由网关统一脱敏。跨协议时只发送回调转换后的增量。
func Stream(ctx context.Context, body io.ReadCloser, passThrough bool, decode func([]byte) domain.StreamDelta) <-chan domain.StreamDelta {
	out := make(chan domain.StreamDelta, 16)
	go func() {
		defer close(out)
		defer func() { _ = body.Close() }()
		send := func(d domain.StreamDelta) bool {
			select {
			case out <- d:
				return true
			case <-ctx.Done():
				return false
			}
		}
		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 4096), maxEventBytes)
		var frame, data []byte
		var event string
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(frame)+len(line)+2 > maxEventBytes {
				break
			}
			frame = append(frame, line...)
			frame = append(frame, '\n')
			if len(line) > 0 {
				key, value, _ := bytes.Cut(line, []byte(":"))
				value = bytes.TrimPrefix(value, []byte(" "))
				switch string(key) {
				case "event":
					event = string(value)
				case "data":
					if len(data) == 0 {
						// 单行 JSON（最常见）直接引用当前帧。限制容量，避免拼接多行时覆盖原文。
						end := len(frame) - 1
						data = frame[end-len(value) : end : end]
					} else {
						data = append(data, '\n')
						data = append(data, value...)
					}
				}
				continue
			}
			if len(data) == 0 {
				frame = nil
				event = ""
				continue
			}
			at := time.Now()
			d := domain.StreamDelta{Type: "error", FinishReason: domain.FinishReasonError}
			if event != "error" {
				d = decode(data)
			}
			d.ObservedAt = at
			if passThrough && d.Type != "error" {
				// 部分上游只写 data，仍需为按名称订阅的 Responses / Messages 客户端补充事件名。
				if event == "" && d.EventType != "" && !strings.ContainsAny(d.EventType, "\r\n") {
					frame = append([]byte("event: "+d.EventType+"\n"), frame...)
				}
				d.NativeFrame = frame
			}
			if d.Type != "" && !send(d) {
				return
			}
			if d.Type == "done" || d.Type == "error" {
				return
			}
			frame, data, event = nil, nil, ""
		}
		if ctx.Err() == nil {
			send(domain.StreamDelta{Type: "error", FailureReason: "early_eof", FinishReason: domain.FinishReasonError})
		}
	}()
	return out
}
