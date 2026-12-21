// Package upstreamproxy 提供全局代理与单渠道独立代理的校验、动态热切换与连接池复用能力。
// 基于 Go 1.24 标准库 net/http.Transport.Proxy，原生支持 http、https、socks5 与 socks5h 协议。
package upstreamproxy

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-gateway/internal/errs"
)

const (
	// ModeGlobal 跟随全局代理配置（若全局代理未启用，则回退环境变量 HTTP_PROXY/HTTPS_PROXY）。
	ModeGlobal = "global"
	// ModeDirect 强制直连上游，忽略全局代理与进程环境变量。
	ModeDirect = "direct"
	// ModeCustom 使用当前渠道专属的独立代理地址。
	ModeCustom = "custom"

	maxCachedCustomTransports = 64
)

// Config 表示全局出站代理配置。
type Config struct {
	Enabled bool   `json:"enabled" yaml:"enabled"`
	URL     string `json:"url" yaml:"url"`
	NoProxy string `json:"noProxy" yaml:"noProxy"`
}

// ProbeResult 表示代理连通性测试的结果（不含任何响应体或凭据）。
type ProbeResult struct {
	OK             bool   `json:"ok"`
	StatusCode     int    `json:"statusCode,omitempty"`
	LatencyMs      int64  `json:"latencyMs"`
	EffectiveProxy string `json:"effectiveProxy"`
	TargetURL      string `json:"targetURL"`
	Message        string `json:"message"`
}

// NormalizeMode 规范化渠道代理模式（历史空值视作 global）。
func NormalizeMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", ModeGlobal:
		return ModeGlobal, nil
	case ModeDirect:
		return ModeDirect, nil
	case ModeCustom:
		return ModeCustom, nil
	default:
		return "", errs.New(errs.CodeInvalidParameter, "不支持的代理模式，仅支持 global、direct 或 custom")
	}
}

// ValidateURL 校验代理地址格式，支持 http / https / socks5 / socks5h，并允许携带认证信息。
func ValidateURL(raw string) (*url.URL, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", errs.New(errs.CodeInvalidParameter, "代理地址不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, "", errs.New(errs.CodeInvalidParameter, "代理地址格式无效，例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, "", errs.New(errs.CodeInvalidParameter, "代理协议仅支持 http、https、socks5 或 socks5h")
	}
	if u.Hostname() == "" {
		return nil, "", errs.New(errs.CodeInvalidParameter, "代理地址缺少主机名")
	}
	if port := u.Port(); port != "" {
		n, convErr := strconv.Atoi(port)
		if convErr != nil || n < 1 || n > 65535 {
			return nil, "", errs.New(errs.CodeInvalidParameter, "代理端口无效，范围应为 1-65535")
		}
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, "", errs.New(errs.CodeInvalidParameter, "代理地址不能包含查询参数或片段")
	}
	u.Scheme = scheme
	return u, u.String(), nil
}

// NormalizeChannelProxy 校验并规范化单渠道代理配置。
// 若未显式传 mode 但填写了 proxyURL，则自动视为 custom；若为 global/direct 则清空冗余 URL。
func NormalizeChannelProxy(mode, rawURL string) (string, string, error) {
	trimmedMode := strings.TrimSpace(mode)
	trimmedURL := strings.TrimSpace(rawURL)
	if trimmedMode == "" && trimmedURL != "" {
		trimmedMode = ModeCustom
	}
	normMode, err := NormalizeMode(trimmedMode)
	if err != nil {
		return "", "", err
	}
	if normMode != ModeCustom {
		return normMode, "", nil
	}
	_, normURL, err := ValidateURL(trimmedURL)
	if err != nil {
		return "", "", err
	}
	return ModeCustom, normURL, nil
}

// ValidateGlobalConfig 校验并规范化全局代理配置。
func ValidateGlobalConfig(cfg Config) (Config, error) {
	out := Config{
		Enabled: cfg.Enabled,
		URL:     strings.TrimSpace(cfg.URL),
		NoProxy: normalizeNoProxy(cfg.NoProxy),
	}
	if out.Enabled && out.URL == "" {
		return Config{}, errs.New(errs.CodeInvalidParameter, "启用全局代理时必须填写代理地址")
	}
	if out.URL != "" {
		_, normURL, err := ValidateURL(out.URL)
		if err != nil {
			return Config{}, err
		}
		out.URL = normURL
	}
	return out, nil
}

// MaskURL 屏蔽代理 URL 中的密码字段，安全用于日志与前端表格展示。
func MaskURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.User == nil {
		return trimmed
	}
	username := u.User.Username()
	if _, hasPass := u.User.Password(); hasPass {
		return fmt.Sprintf("%s://%s:****@%s%s", u.Scheme, username, u.Host, u.EscapedPath())
	}
	return u.String()
}

// EnvFallbackSummary 返回进程环境变量中已配置的代理地址（脱敏后），供管理界面提示。
func EnvFallbackSummary() string {
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return MaskURL(v)
		}
	}
	return ""
}

// Manager 维护全局代理热配置及按代理目标复用的 http.Transport 连接池。
type Manager struct {
	mu               sync.RWMutex
	global           Config
	globalTransport  *http.Transport
	directTransport  *http.Transport
	customTransports map[string]*http.Transport
}

// NewManager 创建代理管理器。若初始配置非法则返回错误。
func NewManager(cfg Config) (*Manager, error) {
	norm, err := ValidateGlobalConfig(cfg)
	if err != nil {
		return nil, err
	}
	globalTr, err := buildGlobalTransport(norm)
	if err != nil {
		return nil, err
	}
	return &Manager{
		global:           norm,
		globalTransport:  globalTr,
		directTransport:  buildTransport(nil),
		customTransports: make(map[string]*http.Transport),
	}, nil
}

// NewDefaultManager 创建默认代理管理器（全局关闭，跟随环境变量）。
func NewDefaultManager() *Manager {
	m, _ := NewManager(Config{})
	return m
}

// GlobalConfig 返回当前生效的全局代理配置副本。
func (m *Manager) GlobalConfig() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.global
}

// SetGlobalConfig 校验并热更新全局代理配置，后续及运行中的 global 模式客户端立即生效。
func (m *Manager) SetGlobalConfig(cfg Config) error {
	norm, err := ValidateGlobalConfig(cfg)
	if err != nil {
		return err
	}
	nextTr, err := buildGlobalTransport(norm)
	if err != nil {
		return err
	}

	m.mu.Lock()
	prev := m.globalTransport
	m.global = norm
	m.globalTransport = nextTr
	m.mu.Unlock()

	if prev != nil {
		prev.CloseIdleConnections()
	}
	return nil
}

// ClientFor 根据渠道代理配置返回复用连接池的 http.Client。
// 当 mode 为 global 时，底层 RoundTripper 会动态读取当前全局代理，支持运行时热切换无需重建。
func (m *Manager) ClientFor(mode, proxyURL string, timeout time.Duration, noRedirect bool) (*http.Client, error) {
	rt, err := m.TransportFor(mode, proxyURL)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Transport: rt,
		Timeout:   timeout,
	}
	if noRedirect {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return client, nil
}

// GlobalClient 返回始终跟随当前全局代理的 http.Client。
func (m *Manager) GlobalClient(timeout time.Duration, noRedirect bool) *http.Client {
	client, _ := m.ClientFor(ModeGlobal, "", timeout, noRedirect)
	return client
}

// TransportFor 返回对应代理策略的 RoundTripper。
func (m *Manager) TransportFor(mode, proxyURL string) (http.RoundTripper, error) {
	normMode, normURL, err := NormalizeChannelProxy(mode, proxyURL)
	if err != nil {
		return nil, err
	}
	switch normMode {
	case ModeDirect:
		return m.directTransport, nil
	case ModeCustom:
		return m.getOrCreateCustomTransport(normURL)
	default:
		return &dynamicGlobalRoundTripper{mgr: m}, nil
	}
}

// EffectiveProxyLabel 返回面向日志与排障的可读脱敏代理描述。
func (m *Manager) EffectiveProxyLabel(mode, proxyURL string) string {
	normMode, normURL, err := NormalizeChannelProxy(mode, proxyURL)
	if err != nil {
		return "invalid"
	}
	switch normMode {
	case ModeDirect:
		return "direct"
	case ModeCustom:
		return MaskURL(normURL)
	default:
		g := m.GlobalConfig()
		if g.Enabled && g.URL != "" {
			return "global:" + MaskURL(g.URL)
		}
		if env := EnvFallbackSummary(); env != "" {
			return "env:" + env
		}
		return "direct"
	}
}

// TestConnectivity 使用临时独立连接池测试指定代理（或全局代理）对目标 URL 的端到端连通性。
func (m *Manager) TestConnectivity(ctx context.Context, mode, proxyURL, targetURL string) (*ProbeResult, error) {
	targetURL = strings.TrimSpace(targetURL)
	if targetURL == "" {
		targetURL = "https://auth.openai.com/.well-known/openid-configuration"
	}
	tu, err := url.Parse(targetURL)
	if err != nil || (tu.Scheme != "http" && tu.Scheme != "https") || tu.Hostname() == "" {
		return nil, errs.New(errs.CodeInvalidParameter, "目标检测地址必须为有效的 HTTP(S) URL")
	}

	normMode, normURL, err := NormalizeChannelProxy(mode, proxyURL)
	if err != nil {
		return nil, err
	}

	var tr *http.Transport
	var effectiveLabel string
	switch normMode {
	case ModeDirect:
		tr = buildTransport(nil)
		effectiveLabel = "直连（无代理）"
	case ModeCustom:
		pu, _, _ := ValidateURL(normURL)
		tr = buildTransport(http.ProxyURL(pu))
		effectiveLabel = MaskURL(normURL)
	default:
		g := m.GlobalConfig()
		tr, err = buildGlobalTransport(g)
		if err != nil {
			return nil, err
		}
		if g.Enabled && g.URL != "" {
			effectiveLabel = "全局代理 · " + MaskURL(g.URL)
		} else if env := EnvFallbackSummary(); env != "" {
			effectiveLabel = "环境变量 · " + env
		} else {
			effectiveLabel = "直连（全局代理未开启）"
		}
	}
	defer tr.CloseIdleConnections()

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, errs.New(errs.CodeInvalidParameter, "无法构造探测请求")
	}
	req.Header.Set("User-Agent", "ai-gateway-proxy-probe/1.0")

	start := time.Now()
	resp, doErr := client.Do(req)
	latency := time.Since(start).Milliseconds()

	if doErr != nil {
		msg := "连接失败，请检查代理地址、端口、认证信息或目标可达性"
		if probeCtx.Err() == context.DeadlineExceeded {
			msg = "代理连接超时（>10s），请检查代理节点是否可用"
		} else if strings.Contains(strings.ToLower(doErr.Error()), "proxyconnect") ||
			strings.Contains(strings.ToLower(doErr.Error()), "authentication required") {
			msg = "代理服务器握手或认证失败，请核对代理协议与账号密码"
		}
		return &ProbeResult{
			OK:             false,
			LatencyMs:      latency,
			EffectiveProxy: effectiveLabel,
			TargetURL:      targetURL,
			Message:        msg,
		}, nil
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
	}()

	return &ProbeResult{
		OK:             true,
		StatusCode:     resp.StatusCode,
		LatencyMs:      latency,
		EffectiveProxy: effectiveLabel,
		TargetURL:      targetURL,
		Message:        fmt.Sprintf("代理链路连通正常（上游返回 HTTP %d，耗时 %dms）", resp.StatusCode, latency),
	}, nil
}

func (m *Manager) currentGlobalTransport() *http.Transport {
	m.mu.RLock()
	tr := m.globalTransport
	m.mu.RUnlock()
	return tr
}

func (m *Manager) getOrCreateCustomTransport(normURL string) (*http.Transport, error) {
	m.mu.RLock()
	if tr, ok := m.customTransports[normURL]; ok {
		m.mu.RUnlock()
		return tr, nil
	}
	m.mu.RUnlock()

	pu, _, err := ValidateURL(normURL)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if tr, ok := m.customTransports[normURL]; ok {
		return tr, nil
	}
	if len(m.customTransports) >= maxCachedCustomTransports {
		for k, old := range m.customTransports {
			old.CloseIdleConnections()
			delete(m.customTransports, k)
			break
		}
	}
	tr := buildTransport(http.ProxyURL(pu))
	m.customTransports[normURL] = tr
	return tr, nil
}

type dynamicGlobalRoundTripper struct {
	mgr *Manager
}

func (d *dynamicGlobalRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return d.mgr.currentGlobalTransport().RoundTrip(req)
}

func buildGlobalTransport(cfg Config) (*http.Transport, error) {
	if !cfg.Enabled || cfg.URL == "" {
		return buildTransport(http.ProxyFromEnvironment), nil
	}
	pu, _, err := ValidateURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	noProxy := cfg.NoProxy
	proxyFn := func(req *http.Request) (*url.URL, error) {
		if req != nil && req.URL != nil && matchNoProxy(req.URL.Host, noProxy) {
			return nil, nil
		}
		return pu, nil
	}
	return buildTransport(proxyFn), nil
}

func buildTransport(proxyFn func(*http.Request) (*url.URL, error)) *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr := base.Clone()
		tr.Proxy = proxyFn
		return tr
	}
	return &http.Transport{
		Proxy: proxyFn,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

func normalizeNoProxy(raw string) string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return strings.Join(out, ",")
}

// matchNoProxy 判断目标 host[:port] 是否命中 noProxy 绕过列表（支持精确主机、域名后缀、CIDR 与 *）。
func matchNoProxy(targetHostPort, noProxy string) bool {
	noProxy = strings.TrimSpace(noProxy)
	if noProxy == "" {
		return false
	}
	host := extractHostname(targetHostPort)
	if host == "" {
		return false
	}
	hostLower := strings.ToLower(host)
	targetAddr, isIP := parseAddr(hostLower)

	for _, entry := range strings.Split(noProxy, ",") {
		rule := strings.ToLower(strings.TrimSpace(entry))
		if rule == "" {
			continue
		}
		if rule == "*" {
			return true
		}
		if isIP && strings.Contains(rule, "/") {
			if prefix, err := netip.ParsePrefix(rule); err == nil && prefix.Contains(targetAddr) {
				return true
			}
			continue
		}
		ruleHost := extractHostname(rule)
		if ruleHost == "" {
			continue
		}
		if isIP {
			if ruleAddr, ok := parseAddr(ruleHost); ok && ruleAddr == targetAddr {
				return true
			}
			continue
		}
		if strings.HasPrefix(ruleHost, ".") {
			if strings.HasSuffix(hostLower, ruleHost) || hostLower == strings.TrimPrefix(ruleHost, ".") {
				return true
			}
		} else if hostLower == ruleHost || strings.HasSuffix(hostLower, "."+ruleHost) {
			return true
		}
	}
	return false
}

func extractHostname(hostPort string) string {
	h := strings.TrimSpace(hostPort)
	if h == "" {
		return ""
	}
	if strings.HasPrefix(h, "[") {
		if host, _, err := net.SplitHostPort(h); err == nil {
			return host
		}
		return strings.Trim(h, "[]")
	}
	if strings.Count(h, ":") == 1 {
		if host, _, err := net.SplitHostPort(h); err == nil {
			return host
		}
	}
	return h
}

func parseAddr(s string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}
