package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateProxyPersistsEmptyStringNotDefault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)

	if err := SaveSettings(NormalizeSettings(&Settings{
		Theme:       "dark",
		UpdateProxy: "   ",
	})); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings().UpdateProxy; got != "" {
		t.Fatalf("空白代理应保存为空字符串，实际 %q", got)
	}
	text := readSettingsFile(t)
	if !strings.Contains(text, `"updateProxy": ""`) {
		t.Fatalf("未自定义时应显式保存空字符串：%s", text)
	}
	if strings.Contains(text, "7897") || strings.Contains(text, "127.0.0.1") {
		t.Fatalf("未自定义时不应写入默认代理：%s", text)
	}

	if err := SaveSettings(NormalizeSettings(&Settings{
		Theme:       "dark",
		UpdateProxy: "http://127.0.0.1:10090",
	})); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings().UpdateProxy; got != "http://127.0.0.1:10090" {
		t.Fatalf("自定义代理 = %q", got)
	}
	text = readSettingsFile(t)
	if !strings.Contains(text, `"updateProxy": "http://127.0.0.1:10090"`) {
		t.Fatalf("自定义代理未写入：%s", text)
	}
	if strings.Contains(text, "7897") {
		t.Fatalf("自定义代理不应被换成默认地址：%s", text)
	}

	if err := SaveSettings(NormalizeSettings(&Settings{
		Theme:       "dark",
		UpdateProxy: "",
	})); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings().UpdateProxy; got != "" {
		t.Fatalf("清空后应为未自定义，实际 %q", got)
	}
	text = readSettingsFile(t)
	if !strings.Contains(text, `"updateProxy": ""`) || strings.Contains(text, "7897") || strings.Contains(text, "10090") {
		t.Fatalf("清空后应只留下空字符串：%s", text)
	}
}

func TestLoadSettingsWithoutProxyFieldStaysUnset(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)

	path := settingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "{\n  \"theme\": \"light\"\n}\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded := LoadSettings()
	if loaded.UpdateProxy != "" {
		t.Fatalf("旧配置没有代理字段时应视为未自定义，实际 %q", loaded.UpdateProxy)
	}
	if loaded.Theme != "light" {
		t.Fatalf("主题 = %q", loaded.Theme)
	}
	if !loaded.Recursive || !loaded.SkipExisting || !loaded.KeepStructure || !loaded.AutoFixExt {
		t.Fatalf("缺省项被覆盖：%+v", loaded)
	}
}

func readSettingsFile(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
