package updater

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultUpdateProxy 是用户没有自定义代理时，检查更新和下载安装包使用的地址。
// 偏好设置留空时不会把这个地址写入 settings.json，输入框只把它显示为灰色占位。
const DefaultUpdateProxy = "http://127.0.0.1:7897"

// NormalizeProxy 整理用户填写的代理。空字符串表示未自定义，调用方再改用默认代理。
func NormalizeProxy(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("代理地址无效，不能包含空格")
	}
	u, err := url.Parse(raw)
	if err != nil || !proxyScheme(u.Scheme) || u.Hostname() == "" {
		return "", errors.New("代理地址无效，请使用 http:// 或 https:// 开头的地址")
	}
	if u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("代理地址无效，请只填写协议、主机和端口")
	}
	u.Path = ""
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func proxyScheme(scheme string) bool {
	return scheme == "http" || scheme == "https"
}

// EffectiveProxy 返回这次更新实际使用的代理。未填写时为 DefaultUpdateProxy。
func EffectiveProxy(configured string) (string, error) {
	normalized, err := NormalizeProxy(configured)
	if err != nil {
		return "", err
	}
	if normalized == "" {
		return DefaultUpdateProxy, nil
	}
	return normalized, nil
}

func (c *Client) httpClient() (*http.Client, error) {
	if c != nil && c.HTTP != nil {
		return c.HTTP, nil
	}
	configured := ""
	if c != nil {
		configured = c.Proxy
	}
	raw, err := EffectiveProxy(configured)
	if err != nil {
		return nil, err
	}
	proxyURL, err := url.Parse(raw)
	if err != nil || !proxyScheme(proxyURL.Scheme) || proxyURL.Hostname() == "" {
		return nil, errors.New("代理地址无效，请使用 http:// 或 https:// 开头的地址")
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok || base == nil {
		base = &http.Transport{}
	}
	transport := base.Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	return &http.Client{
		Timeout:       20 * time.Minute,
		CheckRedirect: secureRedirect,
		Transport:     transport,
	}, nil
}
