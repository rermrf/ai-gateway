package upstreamproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newForwardProxyServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for k, vals := range r.Header {
			for _, v := range vals {
				outReq.Header.Add(k, v)
			}
		}
		tr := &http.Transport{Proxy: nil}
		defer tr.CloseIdleConnections()
		resp, err := tr.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		for k, vals := range resp.Header {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
}

func TestValidateURLAndMasking(t *testing.T) {
	for _, valid := range []string{
		"http://127.0.0.1:7890",
		"https://proxy.example.com:8443",
		"socks5://127.0.0.1:1080",
		"socks5h://alice:s3cr3t@10.0.0.2:1080",
	} {
		u, norm, err := ValidateURL(valid)
		require.NoError(t, err, valid)
		require.NotNil(t, u)
		require.NotEmpty(t, norm)
	}

	for _, invalid := range []string{
		"",
		"ftp://127.0.0.1:21",
		"file:///etc/passwd",
		"http://",
		"http://127.0.0.1:99999",
		"http://127.0.0.1:7890?a=1",
		"socks5://127.0.0.1:1080#frag",
	} {
		_, _, err := ValidateURL(invalid)
		var invalidConfig ValidationError
		require.ErrorAs(t, err, &invalidConfig, invalid)
	}

	require.Equal(t, "socks5://alice:****@10.0.0.2:1080", MaskURL("socks5://alice:s3cr3t@10.0.0.2:1080"))
	require.Equal(t, "http://127.0.0.1:7890", MaskURL("http://127.0.0.1:7890"))
}

func TestNormalizeChannelProxy(t *testing.T) {
	mode, u, err := NormalizeChannelProxy("", "")
	require.NoError(t, err)
	require.Equal(t, ModeGlobal, mode)
	require.Empty(t, u)

	mode, u, err = NormalizeChannelProxy(ModeDirect, "http://ignored:7890")
	require.NoError(t, err)
	require.Equal(t, ModeDirect, mode)
	require.Empty(t, u)

	mode, u, err = NormalizeChannelProxy(ModeCustom, "HTTP://127.0.0.1:7890")
	require.NoError(t, err)
	require.Equal(t, ModeCustom, mode)
	require.Equal(t, "http://127.0.0.1:7890", u)

	_, _, err = NormalizeChannelProxy(ModeCustom, "")
	require.Error(t, err)
}

func TestMatchNoProxy(t *testing.T) {
	rules := "localhost,127.0.0.1,.internal,corp.local,10.0.0.0/8"
	require.True(t, matchNoProxy("localhost:8080", rules))
	require.True(t, matchNoProxy("127.0.0.1:13306", rules))
	require.True(t, matchNoProxy("llm.internal:443", rules))
	require.True(t, matchNoProxy("sub.corp.local", rules))
	require.True(t, matchNoProxy("10.12.34.56:8000", rules))
	require.False(t, matchNoProxy("api.openai.com:443", rules))
	require.False(t, matchNoProxy("192.168.1.5:8000", rules))
	require.True(t, matchNoProxy("anything.example.com", "*"))
}

func TestManagerRoutingModesAndLiveGlobalHotSwap(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	var global1Hits, global2Hits, customHits atomic.Int32
	globalProxy1 := newForwardProxyServer(t, &global1Hits)
	defer globalProxy1.Close()
	globalProxy2 := newForwardProxyServer(t, &global2Hits)
	defer globalProxy2.Close()
	customProxy := newForwardProxyServer(t, &customHits)
	defer customProxy.Close()

	mgr, err := NewManager(Config{
		Enabled: true,
		URL:     globalProxy1.URL,
	})
	require.NoError(t, err)

	globalClient, err := mgr.ClientFor(ModeGlobal, "", 5*time.Second, true)
	require.NoError(t, err)
	customClient, err := mgr.ClientFor(ModeCustom, customProxy.URL, 5*time.Second, true)
	require.NoError(t, err)
	directClient, err := mgr.ClientFor(ModeDirect, "", 5*time.Second, true)
	require.NoError(t, err)

	doGet := func(c *http.Client) {
		resp, reqErr := c.Get(upstream.URL)
		require.NoError(t, reqErr)
		defer func() { _ = resp.Body.Close() }()
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}

	// 1. global -> globalProxy1
	doGet(globalClient)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(0), customHits.Load())

	// 2. custom -> customProxy
	doGet(customClient)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(1), customHits.Load())

	// 3. direct -> 直连（不走任何代理）
	doGet(directClient)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(1), customHits.Load())

	// 4. 热切换全局代理到 globalProxy2：已创建的 globalClient 必须立即切换到新代理
	require.NoError(t, mgr.SetGlobalConfig(Config{
		Enabled: true,
		URL:     globalProxy2.URL,
	}))
	doGet(globalClient)
	require.Equal(t, int32(1), global1Hits.Load())
	require.Equal(t, int32(1), global2Hits.Load())

	// 5. 配置 noProxy 命中 127.0.0.1 时绕过全局代理
	require.NoError(t, mgr.SetGlobalConfig(Config{
		Enabled: true,
		URL:     globalProxy2.URL,
		NoProxy: "127.0.0.1",
	}))
	doGet(globalClient)
	require.Equal(t, int32(1), global2Hits.Load())

	// 6. TestConnectivity 验证连通性检测
	probe, err := mgr.TestConnectivity(t.Context(), ModeCustom, customProxy.URL, upstream.URL)
	require.NoError(t, err)
	require.True(t, probe.OK)
	require.Equal(t, http.StatusOK, probe.StatusCode)
	require.Equal(t, int32(2), customHits.Load())
}
