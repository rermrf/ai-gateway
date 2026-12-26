package domain

import (
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

// SubscriptionModel 只保留允许展示的目录字段。上游指令、请求头与原始响应不进入缓存。
type SubscriptionModel struct {
	ID               string   `json:"id"`
	ParallelTools    bool     `json:"parallelTools,omitempty"`
	ReasoningSummary bool     `json:"reasoningSummary,omitempty"`
	Verbosity        bool     `json:"verbosity,omitempty"`
	SearchTool       bool     `json:"searchTool,omitempty"`
	ApplyPatch       bool     `json:"applyPatch,omitempty"`
	DisplayName      string   `json:"displayName,omitempty"`
	ContextWindow    int      `json:"contextWindow,omitempty"`
	MaxContextWindow int      `json:"maxContextWindow,omitempty"`
	MaxOutputTokens  int      `json:"maxOutputTokens,omitempty"`
	ReasoningLevels  []string `json:"reasoningLevels,omitempty"`
	DefaultReasoning string   `json:"defaultReasoning,omitempty"`
	InputModalities  []string `json:"inputModalities,omitempty"`
}

func ValidSubscriptionModelID(id string) bool {
	return len(id) > 0 && len(id) <= 255 && !strings.ContainsAny(id, "*,") &&
		strings.IndexFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func (m SubscriptionModel) Normalized() SubscriptionModel {
	m.ID = strings.TrimSpace(m.ID)
	m.DisplayName = strings.TrimSpace(m.DisplayName)
	if len(m.DisplayName) > 256 || strings.IndexFunc(m.DisplayName, unicode.IsControl) >= 0 {
		m.DisplayName = ""
	}
	for _, n := range []*int{&m.ContextWindow, &m.MaxContextWindow, &m.MaxOutputTokens} {
		if *n < 0 || *n > 100_000_000 {
			*n = 0
		}
	}
	var levels, modalities []string
	for _, level := range m.ReasoningLevels {
		switch level {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
			if !slices.Contains(levels, level) {
				levels = append(levels, level)
			}
		}
	}
	if !slices.Contains(levels, m.DefaultReasoning) {
		m.DefaultReasoning = ""
	}
	for _, v := range m.InputModalities {
		if (v == "text" || v == "image") && !slices.Contains(modalities, v) {
			modalities = append(modalities, v)
		}
	}
	m.ReasoningLevels, m.InputModalities = levels, modalities
	return m
}

func SubscriptionModelIDs(models []SubscriptionModel) []string {
	ids := make([]string, len(models))
	for i, m := range models {
		ids[i] = m.ID
	}
	return ids
}

type ModelCheck struct {
	At        time.Time `json:"at"`
	Available bool      `json:"available"`
}

// SubscriptionDirectory 按订阅身份与上游地址隔离。查询失败、验证结果与最后成功的目录独立合并。
type SubscriptionDirectory struct {
	Models      []SubscriptionModel   `json:"models"`
	SyncedAt    time.Time             `json:"syncedAt"`
	AttemptedAt time.Time             `json:"attemptedAt"`
	RetryAt     time.Time             `json:"retryAt"`
	Failure     string                `json:"failure,omitempty"`
	AuthScope   string                `json:"authScope,omitempty"`
	Checks      map[string]ModelCheck `json:"checks,omitempty"`
}

func (s SubscriptionDirectory) Merge(next SubscriptionDirectory) SubscriptionDirectory {
	if next.SyncedAt.After(s.SyncedAt) {
		s.Models, s.SyncedAt = next.Models, next.SyncedAt
	}
	if next.AttemptedAt.After(s.AttemptedAt) {
		s.AttemptedAt, s.Failure, s.RetryAt = next.AttemptedAt, next.Failure, next.RetryAt
		s.AuthScope = next.AuthScope
	}
	if len(next.Checks) != 0 {
		checks := maps.Clone(s.Checks)
		if checks == nil {
			checks = make(map[string]ModelCheck)
		}
		now := time.Now()
		for id, c := range checks {
			if !c.Active(now) {
				delete(checks, id)
			}
		}
		for id, c := range next.Checks {
			if c.Active(now) && c.At.After(checks[id].At) {
				checks[id] = c
			}
		}
		s.Checks = checks
	}
	return s
}

const (
	ModelDirectoryFresh     = 6 * time.Hour
	ModelDirectoryRetention = 24 * time.Hour
)

func (c ModelCheck) Active(now time.Time) bool {
	return !c.At.IsZero() && now.Before(c.At.Add(ModelDirectoryFresh))
}

// 预设是可搜索的候选，不能据此推断当前账号拥有推理权限。来源见 README 订阅模型目录。
func SubscriptionCandidates(vendor, plan string) []string {
	switch vendor {
	case ProtocolAnthropic:
		return []string{
			"claude-sonnet-5-6", "claude-opus-5-6", "claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5",
			"claude-sonnet-5", "claude-opus-5", "claude-fable-5-2", "claude-fable-5-1", "claude-fable-5",
			"claude-opus-4-8", "claude-opus-4-7", "claude-sonnet-4-6", "claude-opus-4-6",
			"claude-haiku-4-5-20251001", "claude-sonnet-4-5-20250929", "claude-opus-4-5-20251101",
		}
	case ProtocolOpenAI:
		common := []string{"gpt-6-chat-thinking", "gpt-6-luna", "gpt-5.6-terra", "gpt-5.6-luna"}
		switch strings.ToLower(strings.TrimSpace(plan)) {
		case "plus", "pro", "team", "business", "go", "enterprise":
			return append([]string{"gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-astra", "gpt-6-sol", "gpt-5.6-sol"}, common...)
		default:
			return common
		}
	}
	return nil
}
