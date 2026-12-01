package main

import (
	"embed"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"musicdecryptor/engine"
)

func TestRefreshLibraryIncludesOutputDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "陈粒 - 小半.mp3"), []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := NewApp(embed.FS{})
	app.settings = &engine.Settings{OutputDir: dir, Theme: "dark"}
	view := app.RefreshLibrary()
	if len(view.Tracks) != 1 || view.Tracks[0].Title != "小半" || view.Tracks[0].Artist != "陈粒" {
		t.Fatalf("曲库 = %+v", view.Tracks)
	}
	extra := t.TempDir()
	if err := os.WriteFile(filepath.Join(extra, "b.ogg"), []byte("OggS"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.rememberOutput(extra)
	view = app.RefreshLibrary()
	if len(view.Tracks) != 2 {
		t.Fatalf("解密目录没有并入曲库: %+v", view.Tracks)
	}
}

func TestOrganizeRootUsesPathNormalization(t *testing.T) {
	app := NewApp(embed.FS{})
	plan := app.PlanOrganize(nil, "  \"E：\\音乐\\曲库\"  ", "copy", false)
	if strings.Contains(plan.Root, "：") || strings.Contains(plan.Root, `"`) {
		t.Fatalf("曲库目录仍带着全角冒号或引号: %s", plan.Root)
	}
	if !strings.Contains(plan.Root, `音乐`) || !strings.Contains(plan.Root, `曲库`) {
		t.Fatalf("规范化后的目录丢失: %s", plan.Root)
	}
}
