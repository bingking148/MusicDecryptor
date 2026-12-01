package updater

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizeAndEffectiveProxy(t *testing.T) {
	if DefaultUpdateProxy != "http://127.0.0.1:7897" {
		t.Fatalf("默认代理 = %s", DefaultUpdateProxy)
	}
	for _, raw := range []string{"", "   ", "\t\r\n"} {
		normalized, err := NormalizeProxy(raw)
		if err != nil || normalized != "" {
			t.Fatalf("未填写 %q 应整理为空字符串，得到 %q %v", raw, normalized, err)
		}
		got, err := EffectiveProxy(raw)
		if err != nil || got != "http://127.0.0.1:7897" {
			t.Fatalf("未填写 %q 应使用默认代理，得到 %q %v", raw, got, err)
		}
	}

	got, err := NormalizeProxy("http://127.0.0.1:10090/")
	if err != nil || got != "http://127.0.0.1:10090" {
		t.Fatalf("自定义代理 = %q %v", got, err)
	}
	got, err = EffectiveProxy("  http://127.0.0.1:10090/  ")
	if err != nil || got != "http://127.0.0.1:10090" {
		t.Fatalf("自定义代理应覆盖默认值，得到 %q %v", got, err)
	}
	if strings.Contains(got, "7897") {
		t.Fatalf("自定义代理不应回落到 7897：%s", got)
	}

	bad := []string{
		"127.0.0.1:7897",
		"ftp://127.0.0.1:1",
		"socks5://127.0.0.1:7897",
		"http://",
		"://bad",
		"http://127.0.0.1:7897/extra",
		"not a url",
		"http://127.0.0.1:7897?x=1",
	}
	for _, raw := range bad {
		_, err := NormalizeProxy(raw)
		if err == nil || !strings.Contains(err.Error(), "代理地址无效") {
			t.Fatalf("%q 应返回中文错误，实际 %v", raw, err)
		}
		_, err = EffectiveProxy(raw)
		if err == nil || !strings.Contains(err.Error(), "代理地址无效") {
			t.Fatalf("%q 在实际生效时应拒绝，实际 %v", raw, err)
		}
	}
}

func TestTransportUsesDefaultOrCustomProxy(t *testing.T) {
	unset := &Client{}
	assertProxyTarget(t, unset, "http://127.0.0.1:7897")

	custom := &Client{Proxy: "http://127.0.0.1:10090"}
	assertProxyTarget(t, custom, "http://127.0.0.1:10090")
}

func assertProxyTarget(t *testing.T, client *Client, want string) {
	t.Helper()
	hc, err := client.httpClient()
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := hc.Transport.(*http.Transport)
	if !ok || transport.Proxy == nil {
		t.Fatal("更新客户端应设置代理传输")
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/bingking148/MusicDecryptor/releases?per_page=20", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := transport.Proxy(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != want {
		t.Fatalf("代理目标 = %s，期望 %s", got, want)
	}
}

func TestBadProxyDoesNotPanic(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("无效代理不应导致崩溃：%v", recovered)
		}
	}()
	client := &Client{
		Proxy:       "not a url",
		ReleasesURL: "https://api.github.com/repos/bingking148/MusicDecryptor/releases?per_page=20",
	}
	_, err := client.Check(context.Background(), "1.1.3")
	if err == nil || !strings.Contains(err.Error(), "代理地址无效") {
		t.Fatalf("检查更新应返回中文错误，实际 %v", err)
	}
	err = client.Download(
		context.Background(),
		"https://github.com/bingking148/MusicDecryptor/releases/download/v9.9.9/MusicDecryptor-v9.9.9-windows-amd64.exe",
		12,
		filepath.Join(t.TempDir(), "update.exe"),
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "代理地址无效") {
		t.Fatalf("下载应返回中文错误，实际 %v", err)
	}
}

func TestUnsetProxyUses7897ForCheckAndDownload(t *testing.T) {
	payload := []byte("MZ-default-proxy")
	origin, originHits := startReleaseOrigin(t, payload)
	proxyURL, proxyHits := startForwardProxy(t, "127.0.0.1:7897")
	if proxyURL != "http://127.0.0.1:7897" {
		t.Fatalf("默认代理监听在 %s", proxyURL)
	}
	for _, configured := range []string{"", "   "} {
		t.Run(configured, func(t *testing.T) {
			client := &Client{ReleasesURL: origin.URL + "/releases", AllowLocal: true, Proxy: configured}
			assertCheckAndDownloadUseProxy(t, client, payload, originHits, proxyHits)
		})
	}
}

func TestCustomProxyUsedForCheckAndDownload(t *testing.T) {
	payload := []byte("MZ-custom-proxy")
	origin, originHits := startReleaseOrigin(t, payload)
	proxyURL, proxyHits := startForwardProxy(t, "127.0.0.1:0")
	if proxyURL == DefaultUpdateProxy || strings.HasSuffix(proxyURL, ":7897") {
		t.Fatalf("自定义代理测试占用了默认端口：%s", proxyURL)
	}
	client := &Client{ReleasesURL: origin.URL + "/releases", AllowLocal: true, Proxy: proxyURL}
	assertCheckAndDownloadUseProxy(t, client, payload, originHits, proxyHits)
}

func assertCheckAndDownloadUseProxy(t *testing.T, client *Client, payload []byte, originHits, proxyHits *atomic.Int32) {
	t.Helper()
	beforeOrigin := originHits.Load()
	beforeProxy := proxyHits.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := client.Check(ctx, "1.1.3")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Available || result.AssetSize != int64(len(payload)) {
		t.Fatalf("检查结果不符合预期：%+v", result)
	}
	dest := filepath.Join(t.TempDir(), "update.exe")
	if err := client.Download(ctx, result.AssetURL, result.AssetSize, dest, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatal("下载内容与发布文件不一致")
	}
	if originHits.Load()-beforeOrigin != 2 || proxyHits.Load()-beforeProxy != 2 {
		t.Fatalf("源站增加 %d 次，代理增加 %d 次，检查和下载都应只经过配置的代理", originHits.Load()-beforeOrigin, proxyHits.Load()-beforeProxy)
	}
}

func startReleaseOrigin(t *testing.T, payload []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	var body string
	mux := http.NewServeMux()
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/app.exe", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(payload)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	body = `[{"tag_name":"v9.9.9","draft":false,"prerelease":false,"html_url":"https://github.com/bingking148/MusicDecryptor/releases/tag/v9.9.9","body":"说明","assets":[{"name":"MusicDecryptor-v9.9.9-windows-amd64.exe","size":` +
		strconv.Itoa(len(payload)) + `,"browser_download_url":"` + server.URL + `/app.exe"}]}]`
	return server, &hits
}

func startForwardProxy(t *testing.T, addr string) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("监听代理 %s 失败：%v", addr, err)
	}
	var hits atomic.Int32
	direct := &http.Transport{Proxy: nil}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		target := r.URL
		if target == nil || !target.IsAbs() {
			parsed, parseErr := url.ParseRequestURI(r.RequestURI)
			if parseErr != nil || !parsed.IsAbs() {
				http.Error(w, "需要绝对地址", http.StatusBadRequest)
				return
			}
			target = parsed
		}
		req, reqErr := http.NewRequestWithContext(r.Context(), r.Method, target.String(), r.Body)
		if reqErr != nil {
			http.Error(w, "无法转发", http.StatusBadGateway)
			return
		}
		for key, values := range r.Header {
			if isHopByHop(key) {
				continue
			}
			for _, value := range values {
				req.Header.Add(key, value)
			}
		}
		resp, roundErr := direct.RoundTrip(req)
		if roundErr != nil {
			http.Error(w, "无法转发", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for key, values := range resp.Header {
			if isHopByHop(key) {
				continue
			}
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})}
	go func() { _ = server.Serve(ln) }()
	t.Cleanup(func() { _ = server.Close() })
	return "http://" + ln.Addr().String(), &hits
}

func isHopByHop(key string) bool {
	switch strings.ToLower(key) {
	case "connection", "proxy-connection", "keep-alive", "transfer-encoding", "upgrade", "te", "trailer":
		return true
	default:
		return false
	}
}
