package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"musicdecryptor/engine"
	"musicdecryptor/library"
)

// LibraryView 是前端看到的曲库快照。
type LibraryView struct {
	Tracks         []library.Track  `json:"tracks"`
	Roots          []string         `json:"roots"`
	Notice         string           `json:"notice,omitempty"`
	Playback       library.Playback `json:"playback"`
	LibraryDir     string           `json:"libraryDir"`
	OutputDir      string           `json:"outputDir"`
	PlaylistDir    string           `json:"playlistDir"`
	OrganizePrompt bool             `json:"organizePrompt"`
}

func (a *App) MediaHandler() http.Handler {
	return library.NewHandler(a.catalog)
}

func (a *App) currentLibraryView(snap library.Snapshot) LibraryView {
	view := LibraryView{
		Tracks:   snap.Tracks,
		Roots:    snap.Roots,
		Notice:   snap.Notice,
		Playback: snap.Playback,
	}
	if view.Tracks == nil {
		view.Tracks = []library.Track{}
	}
	if a.settings != nil {
		view.LibraryDir = a.settings.LibraryDir
		view.OutputDir = a.settings.OutputDir
		view.PlaylistDir = a.settings.PlaylistDir
		view.OrganizePrompt = a.settings.OrganizePrompt
	}
	return view
}

func (a *App) libraryRoots() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var libraryDir, outputDir string
	if a.settings != nil {
		libraryDir = a.settings.LibraryDir
		outputDir = a.settings.OutputDir
	}
	extra := append([]string(nil), a.sessionOutputs...)
	return library.MergeRoots([]string{libraryDir, outputDir}, extra)
}

func (a *App) rememberOutput(dir string) {
	dir = engine.NormalizeUserPath(dir)
	if dir == "" {
		return
	}
	a.mu.Lock()
	a.sessionOutputs = append(a.sessionOutputs, dir)
	a.mu.Unlock()
}

func (a *App) publishLibrary(reason string) LibraryView {
	view := a.currentLibraryView(a.catalog.Refresh(a.libraryRoots()))
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "library:updated", map[string]any{
			"view":   view,
			"reason": reason,
		})
	}
	return view
}

// GetLibrary 返回当前曲库，不重新扫描。
func (a *App) GetLibrary() LibraryView {
	return a.currentLibraryView(a.catalog.Snapshot())
}

// RefreshLibrary 重新扫描曲库目录和输出目录。
func (a *App) RefreshLibrary() LibraryView {
	return a.currentLibraryView(a.catalog.Refresh(a.libraryRoots()))
}

// SetLibraryDir 记住曲库目录。解密输出目录保持原样。
func (a *App) SetLibraryDir(dir string) LibraryView {
	a.ensureSettings()
	a.mu.Lock()
	a.settings.LibraryDir = engine.NormalizeUserPath(dir)
	settings := a.settings
	a.mu.Unlock()
	_ = engine.SaveSettings(settings)
	return a.RefreshLibrary()
}

// SetPlaylistDir 记住歌单文件夹。
func (a *App) SetPlaylistDir(dir string) library.PlaylistTree {
	a.ensureSettings()
	a.mu.Lock()
	a.settings.PlaylistDir = engine.NormalizeUserPath(dir)
	settings := a.settings
	a.mu.Unlock()
	_ = engine.SaveSettings(settings)
	return a.PlaylistTree()
}

func (a *App) ensureSettings() {
	if a.settings == nil {
		a.settings = engine.LoadSettings()
	}
}

func (a *App) PlayTrack(id string, order []string) (library.Playback, error) {
	playback, ok := a.catalog.Play(id, order)
	if !ok {
		return playback, fmt.Errorf("找不到这首曲目")
	}
	return playback, nil
}

func (a *App) PlayPaths(paths []string, start int) (library.Playback, error) {
	ids := make([]string, 0, len(paths))
	for _, path := range paths {
		track, ok := a.catalog.Attach(path)
		if !ok {
			continue
		}
		ids = append(ids, track.ID)
	}
	if len(ids) == 0 {
		return library.Playback{}, fmt.Errorf("这些文件暂时不能播放")
	}
	if start < 0 || start >= len(ids) {
		start = 0
	}
	playback, ok := a.catalog.Play(ids[start], ids)
	if !ok {
		return playback, fmt.Errorf("找不到这首曲目")
	}
	return playback, nil
}

func (a *App) PlayerNext() library.Playback { return a.catalog.Next() }

func (a *App) PlayerPrevious() library.Playback { return a.catalog.Prev() }

func (a *App) CoverPalette(id string) []string {
	colors := a.catalog.Palette(id)
	if colors == nil {
		return []string{}
	}
	return colors
}

func (a *App) DigestOutputs(paths []string) library.Digest {
	if len(paths) > 400 {
		paths = paths[:400]
	}
	return library.DigestFiles(paths)
}

func (a *App) PlanOrganize(paths []string, root, mode string, fillTags bool) library.OrganizePlan {
	root = a.organizeRoot(root)
	return library.PlanOrganize(normalizeList(paths), root, mode, fillTags)
}

func (a *App) ApplyOrganize(paths []string, root, mode string, fillTags bool) library.OrganizeResult {
	root = a.organizeRoot(root)
	result := library.ApplyOrganize(normalizeList(paths), root, mode, fillTags)
	moves := map[string]string{}
	for _, item := range result.Items {
		if item.Action == "move" && item.Src != "" && item.Dest != "" {
			moves[item.Src] = item.Dest
		}
	}
	if len(moves) > 0 {
		_ = library.RetargetPlaylists(a.playlistRoot(), moves)
	}
	if result.Copied+result.Moved+result.Filled > 0 && a.ctx != nil {
		view := a.RefreshLibrary()
		runtime.EventsEmit(a.ctx, "library:updated", map[string]any{"view": view, "reason": "organize"})
	}
	return result
}

func (a *App) organizeRoot(root string) string {
	root = engine.NormalizeUserPath(root)
	if root == "" && a.settings != nil {
		root = engine.NormalizeUserPath(a.settings.LibraryDir)
	}
	return root
}

func (a *App) playlistRoot() string {
	if a.settings == nil {
		return ""
	}
	return engine.NormalizeUserPath(a.settings.PlaylistDir)
}

func normalizeList(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		path = engine.NormalizeUserPath(path)
		if path == "" {
			continue
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	return out
}

func (a *App) PlaylistTree() library.PlaylistTree {
	return library.LoadPlaylistTree(a.playlistRoot())
}

func (a *App) ImportPlaylists(dir string) (library.PlaylistTree, error) {
	root := a.playlistRoot()
	if root == "" {
		return library.PlaylistTree{}, fmt.Errorf("请先选择歌单目录")
	}
	dir = engine.NormalizeUserPath(dir)
	if err := library.ImportFolder(dir, root); err != nil {
		if os.IsNotExist(err) {
			return library.PlaylistTree{}, fmt.Errorf("找不到要导入的文件夹")
		}
		return library.PlaylistTree{}, fmt.Errorf("导入失败，请换一个和曲库不同的文件夹")
	}
	return library.LoadPlaylistTree(root), nil
}

func (a *App) ExportPlaylists(copyAudio bool) (string, error) {
	root := a.playlistRoot()
	if root == "" {
		return "", fmt.Errorf("请先选择歌单目录")
	}
	if a.ctx == nil {
		return "", fmt.Errorf("窗口还没有准备好")
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "选择歌单导出位置",
		CanCreateDirectories: true,
	})
	if err != nil || dir == "" {
		return "", nil
	}
	if err := library.ExportTree(root, dir, copyAudio); err != nil {
		return "", fmt.Errorf("导出失败，请选择歌单目录以外的位置")
	}
	return dir, nil
}

func (a *App) CreatePlaylistGroup(parent, name string) (library.PlaylistTree, error) {
	if err := library.CreateGroup(a.playlistRoot(), parent, name); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法创建分组")
	}
	return a.PlaylistTree(), nil
}

func (a *App) RenamePlaylistGroup(group, name string) (library.PlaylistTree, error) {
	if err := library.RenameGroup(a.playlistRoot(), group, name); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法重命名分组")
	}
	return a.PlaylistTree(), nil
}

func (a *App) CreatePlaylist(group, name string) (library.PlaylistTree, error) {
	if err := library.CreatePlaylist(a.playlistRoot(), group, name); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法创建歌单")
	}
	return a.PlaylistTree(), nil
}

func (a *App) RenamePlaylist(group, name, newName string) (library.PlaylistTree, error) {
	if err := library.RenamePlaylist(a.playlistRoot(), group, name, newName); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法重命名歌单")
	}
	return a.PlaylistTree(), nil
}

func (a *App) DeletePlaylist(group, name string) (library.PlaylistTree, error) {
	if err := library.DeletePlaylist(a.playlistRoot(), group, name); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法删除歌单")
	}
	return a.PlaylistTree(), nil
}

func (a *App) AddPlaylistTracks(group, name string, paths []string) (library.PlaylistTree, error) {
	if err := library.AddPlaylistTracks(a.playlistRoot(), group, name, paths); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法加入歌单")
	}
	return a.PlaylistTree(), nil
}

func (a *App) RemovePlaylistTrack(group, name string, index int) (library.PlaylistTree, error) {
	if err := library.RemovePlaylistTrack(a.playlistRoot(), group, name, index); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法移除曲目")
	}
	return a.PlaylistTree(), nil
}

func (a *App) ReorderPlaylistTracks(group, name string, from, to int) (library.PlaylistTree, error) {
	if err := library.ReorderPlaylistTracks(a.playlistRoot(), group, name, from, to); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法调整顺序")
	}
	return a.PlaylistTree(), nil
}

func (a *App) ReorderPlaylists(group, name string, to int) (library.PlaylistTree, error) {
	if err := library.ReorderPlaylists(a.playlistRoot(), group, name, to); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法调整歌单顺序")
	}
	return a.PlaylistTree(), nil
}

func (a *App) DailyMix() []library.Track {
	snap := a.catalog.Snapshot()
	tracks := library.Daily(snap.Tracks, library.LoadHistory(a.historyPath()), time.Now(), 20)
	if tracks == nil {
		return []library.Track{}
	}
	return tracks
}

func (a *App) SaveDailyMix(group, name string) (library.PlaylistTree, error) {
	mix := a.DailyMix()
	paths := make([]string, 0, len(mix))
	for _, track := range mix {
		paths = append(paths, track.Path)
	}
	if err := library.SaveTracksAsPlaylist(a.playlistRoot(), group, name, paths); err != nil {
		return library.PlaylistTree{}, fmt.Errorf("无法保存每日推荐")
	}
	return a.PlaylistTree(), nil
}

func (a *App) RecordPlay(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	file := a.historyPath()
	events := library.RememberPlay(library.LoadHistory(file), path, time.Now(), 500)
	_ = library.SaveHistory(file, events)
}

func (a *App) historyPath() string {
	if a.historyFile != "" {
		return a.historyFile
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "MusicDecryptorDesktop", "play-history.json")
}

func (a *App) SavePoster(filename, pngBase64 string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(pngBase64)
	if err != nil || len(data) < 8 {
		return "", fmt.Errorf("海报数据无效")
	}
	if a.ctx == nil {
		return "", fmt.Errorf("窗口还没有准备好")
	}
	filename = safePosterName(filename)
	if len(data) < 8 || data[0] != 0x89 || data[1] != 'P' || data[2] != 'N' || data[3] != 'G' {
		return "", fmt.Errorf("海报数据无效")
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "保存歌词海报",
		DefaultFilename: filename,
		Filters: []runtime.FileFilter{{
			DisplayName: "PNG 图片 (*.png)",
			Pattern:     "*.png",
		}},
	})
	if err != nil || path == "" {
		return "", nil
	}
	if !strings.HasSuffix(strings.ToLower(path), ".png") {
		path += ".png"
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("海报保存失败")
	}
	return path, nil
}

func safePosterName(name string) string {
	name = strings.TrimSpace(filepath.Base(name))
	name = strings.Map(func(r rune) rune {
		switch r {
		case '\\', '/', ':', '*', '?', '"', '<', '>', '|', 0:
			return ' '
		default:
			return r
		}
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		return "歌词海报.png"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".png") {
		name += ".png"
	}
	return name
}
