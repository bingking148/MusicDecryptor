package main

import (
	"embed"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"musicdecryptor/engine"
	"musicdecryptor/updater"
)

func TestSaveSettingsProxyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)

	app := NewApp(embed.FS{})
	custom, err := app.SaveSettings(&engine.Settings{
		Theme:       "dark",
		UpdateProxy: "  http://127.0.0.1:10090/  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if custom.UpdateProxy != "http://127.0.0.1:10090" {
		t.Fatalf("保存后的代理 = %q", custom.UpdateProxy)
	}

	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "MusicDecryptorDesktop", "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"updateProxy": "http://127.0.0.1:10090"`) {
		t.Fatalf("自定义代理未写入：%s", data)
	}
	if strings.Contains(string(data), "7897") {
		t.Fatalf("自定义代理不应写成默认地址：%s", data)
	}

	cleared, err := app.SaveSettings(&engine.Settings{Theme: "light", UpdateProxy: " \t "})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.UpdateProxy != "" || cleared.Theme != "light" {
		t.Fatalf("清空结果不符合预期：%+v", cleared)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `"updateProxy": ""`) || strings.Contains(text, "7897") || strings.Contains(text, "10090") {
		t.Fatalf("清空后应保存空字符串而不是默认地址：%s", text)
	}

	effective, err := updater.EffectiveProxy(cleared.UpdateProxy)
	if err != nil || effective != "http://127.0.0.1:7897" {
		t.Fatalf("空设置实际生效的代理 = %s %v", effective, err)
	}
	client := app.updateClient()
	if client.Proxy != "" {
		t.Fatalf("未自定义时客户端应保留空配置，实际 %q", client.Proxy)
	}
	got, err := updater.EffectiveProxy(client.Proxy)
	if err != nil || got != updater.DefaultUpdateProxy {
		t.Fatalf("更新客户端实际代理 = %s %v", got, err)
	}

	if _, err := app.SaveSettings(&engine.Settings{Theme: "dark", UpdateProxy: "ftp://127.0.0.1:1"}); err == nil || !strings.Contains(err.Error(), "代理地址无效") {
		t.Fatalf("无效代理应返回中文错误，实际 %v", err)
	}
	again := engine.LoadSettings()
	if again.UpdateProxy != "" || again.Theme != "light" {
		t.Fatalf("无效代理不应覆盖已保存设置：%+v", again)
	}
}
