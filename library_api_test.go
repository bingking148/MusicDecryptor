package main

import (
	"embed"
	"os"
	"path/filepath"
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
