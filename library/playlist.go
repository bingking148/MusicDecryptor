package library

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"musicdecryptor/engine"
)

// PlaylistTrack 是歌单里的一条路径。
type PlaylistTrack struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Missing bool   `json:"missing"`
}

// Playlist 对应一个标准 M3U 文件。
type Playlist struct {
	Name   string          `json:"name"`
	File   string          `json:"file"`
	Tracks []PlaylistTrack `json:"tracks"`
}

// PlaylistGroup 是歌单目录中的一层文件夹。
type PlaylistGroup struct {
	Name      string          `json:"name"`
	Path      string          `json:"path"`
	Playlists []Playlist      `json:"playlists"`
	Children  []PlaylistGroup `json:"children"`
}

// PlaylistTree 以文件夹为唯一来源。
type PlaylistTree struct {
	Root   string          `json:"root"`
	Groups []PlaylistGroup `json:"groups"`
	Notice string          `json:"notice,omitempty"`
}

func LoadPlaylistTree(root string) PlaylistTree {
	root = cleanRoot(root)
	tree := PlaylistTree{Root: root, Groups: []PlaylistGroup{}}
	if root == "" {
		tree.Notice = "还没有歌单目录"
		return tree
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		tree.Notice = "歌单目录不存在或无法读取"
		return tree
	}
	group := readGroup(root, "")
	tree.Groups = group.Children
	if len(group.Playlists) > 0 {
		tree.Groups = append([]PlaylistGroup{{
			Name: "未分组", Path: "", Playlists: group.Playlists,
		}}, tree.Groups...)
	}
	return tree
}

func readGroup(dir, rel string) PlaylistGroup {
	group := PlaylistGroup{Name: filepath.Base(dir), Path: filepath.ToSlash(rel), Playlists: []Playlist{}, Children: []PlaylistGroup{}}
	if rel == "" {
		group.Name = filepath.Base(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return group
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		if entry.IsDir() {
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			group.Children = append(group.Children, readGroup(full, childRel))
			continue
		}
		if strings.EqualFold(filepath.Ext(name), ".m3u") || strings.EqualFold(filepath.Ext(name), ".m3u8") {
			group.Playlists = append(group.Playlists, readM3U(full, displayPlaylistName(name)))
		}
	}
	return group
}

func displayPlaylistName(file string) string {
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	if len(base) >= 3 && base[2] == ' ' && base[0] >= '0' && base[0] <= '9' && base[1] >= '0' && base[1] <= '9' {
		return strings.TrimSpace(base[3:])
	}
	return base
}

func readM3U(path, name string) Playlist {
	list := Playlist{Name: name, File: path, Tracks: []PlaylistTrack{}}
	data, err := os.ReadFile(path)
	if err != nil {
		return list
	}
	text := decodeText(data)
	var pending string
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if strings.HasPrefix(strings.ToUpper(line), "#EXTINF:") {
				if comma := strings.Index(line, ","); comma >= 0 {
					pending = strings.TrimSpace(line[comma+1:])
				}
			}
			continue
		}
		resolved := resolveM3UPath(filepath.Dir(path), line)
		title, artist := splitExtinf(pending)
		if title == "" {
			title = fileStem(resolved)
		}
		_, statErr := os.Stat(resolved)
		list.Tracks = append(list.Tracks, PlaylistTrack{
			Path: resolved, Title: title, Artist: artist, Missing: statErr != nil,
		})
		pending = ""
	}
	return list
}

func splitExtinf(value string) (title, artist string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", ""
	}
	if artist, title, ok := ParseLooseName(value); ok {
		return title, artist
	}
	return value, ""
}

func writeM3U(path string, tracks []PlaylistTrack) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("\uFEFF#EXTM3U\r\n")
	for _, track := range tracks {
		label := track.Title
		if track.Artist != "" && track.Title != "" {
			label = track.Artist + " - " + track.Title
		}
		if label == "" {
			label = fileStem(track.Path)
		}
		buf.WriteString("#EXTINF:-1,")
		buf.WriteString(strings.ReplaceAll(strings.ReplaceAll(label, "\r", " "), "\n", " "))
		buf.WriteString("\r\n")
		buf.WriteString(m3uPath(track.Path))
		buf.WriteString("\r\n")
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func resolveM3UPath(dir, line string) string {
	line = engine.NormalizeUserPath(line)
	if pathIsAbsolute(line) {
		return line
	}
	return filepath.Join(dir, filepath.FromSlash(line))
}

func m3uPath(path string) string {
	path = strings.ReplaceAll(strings.ReplaceAll(path, "\r", ""), "\n", "")
	if pathIsAbsolute(path) {
		return path
	}
	return filepath.ToSlash(path)
}

func relInside(root, rel string) (string, error) {
	root = cleanRoot(root)
	if root == "" {
		return "", os.ErrInvalid
	}
	rel = strings.Trim(filepath.ToSlash(strings.TrimSpace(rel)), "/")
	if rel == "" {
		return root, nil
	}
	if strings.Contains(rel, "..") {
		return "", os.ErrInvalid
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	if !pathWithin(root, full) && pathKey(full) != pathKey(root) {
		return "", os.ErrInvalid
	}
	return full, nil
}

// CreateGroup 在歌单目录里新建文件夹。
func CreateGroup(root, parent, name string) error {
	dir, err := relInside(root, parent)
	if err != nil {
		return err
	}
	name = safeComponent(name, "")
	if name == "" {
		return os.ErrInvalid
	}
	return os.MkdirAll(filepath.Join(dir, name), 0o755)
}

// CreatePlaylist 新建一个 M3U，文件名带序号，便于排序和导出。
func CreatePlaylist(root, group, name string) error {
	dir, err := relInside(root, group)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name = safeComponent(name, "")
	if name == "" {
		return os.ErrInvalid
	}
	if existing, err := findPlaylistFile(root, group, name); err == nil && existing != "" {
		return os.ErrExist
	}
	file := filepath.Join(dir, nextPrefix(dir)+" "+name+".m3u")
	return writeM3U(file, nil)
}

func nextPrefix(dir string) string {
	maxN := 0
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		base := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if len(base) >= 2 && unicode.IsDigit(rune(base[0])) && unicode.IsDigit(rune(base[1])) {
			n, _ := strconv.Atoi(base[:2])
			if n > maxN {
				maxN = n
			}
		}
	}
	return pad2(maxN + 1)
}

func pad2(n int) string {
	if n < 0 {
		n = 0
	}
	if n > 99 {
		return strconv.Itoa(n)
	}
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func findPlaylistFile(root, group, name string) (string, error) {
	dir, err := relInside(root, group)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := filepath.Ext(entry.Name())
		if !strings.EqualFold(ext, ".m3u") && !strings.EqualFold(ext, ".m3u8") {
			continue
		}
		if displayPlaylistName(entry.Name()) == name {
			return filepath.Join(dir, entry.Name()), nil
		}
	}
	return "", os.ErrNotExist
}

// RenamePlaylist 只改显示名，保留序号。
func RenamePlaylist(root, group, name, newName string) error {
	file, err := findPlaylistFile(root, group, name)
	if err != nil {
		return err
	}
	newName = safeComponent(newName, "")
	if newName == "" {
		return os.ErrInvalid
	}
	base := filepath.Base(file)
	prefix := ""
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if len(stem) >= 3 && stem[2] == ' ' && stem[0] >= '0' && stem[0] <= '9' && stem[1] >= '0' && stem[1] <= '9' {
		prefix = stem[:3]
	}
	dest := filepath.Join(filepath.Dir(file), prefix+newName+filepath.Ext(file))
	if pathKey(dest) == pathKey(file) {
		return nil
	}
	if other, err := findPlaylistFile(root, group, newName); err == nil && pathKey(other) != pathKey(file) {
		return os.ErrExist
	}
	return os.Rename(file, dest)
}

// DeletePlaylist 只删除 M3U，不删除音频文件。
func DeletePlaylist(root, group, name string) error {
	file, err := findPlaylistFile(root, group, name)
	if err != nil {
		return err
	}
	return os.Remove(file)
}

// RenameGroup 重命名文件夹，里面的歌单一起跟着走。
func RenameGroup(root, group, newName string) error {
	dir, err := relInside(root, group)
	if err != nil || pathKey(dir) == pathKey(cleanRoot(root)) {
		return os.ErrInvalid
	}
	newName = safeComponent(newName, "")
	if newName == "" {
		return os.ErrInvalid
	}
	dest := filepath.Join(filepath.Dir(dir), newName)
	if !pathWithin(cleanRoot(root), dest) {
		return os.ErrInvalid
	}
	return os.Rename(dir, dest)
}

func mutatePlaylist(root, group, name string, fn func([]PlaylistTrack) []PlaylistTrack) error {
	file, err := findPlaylistFile(root, group, name)
	if err != nil {
		return err
	}
	list := readM3U(file, name)
	return writeM3U(file, fn(list.Tracks))
}

// AddPlaylistTracks 把音频路径追加到 M3U。
func AddPlaylistTracks(root, group, name string, paths []string) error {
	return mutatePlaylist(root, group, name, func(tracks []PlaylistTrack) []PlaylistTrack {
		seen := map[string]bool{}
		for _, track := range tracks {
			seen[pathKey(track.Path)] = true
		}
		for _, path := range paths {
			path = engine.NormalizeUserPath(path)
			if strings.TrimSpace(path) == "" || seen[pathKey(path)] {
				continue
			}
			if _, ok := audioKind(filepath.Base(path)); !ok {
				continue
			}
			seen[pathKey(path)] = true
			title := fileStem(path)
			artist := ""
			if a, t, ok := ParseLooseName(title); ok {
				artist, title = a, t
			}
			_, err := os.Stat(path)
			tracks = append(tracks, PlaylistTrack{Path: path, Title: title, Artist: artist, Missing: err != nil})
		}
		return tracks
	})
}

// RemovePlaylistTrack 按序号删除一首。
func RemovePlaylistTrack(root, group, name string, index int) error {
	return mutatePlaylist(root, group, name, func(tracks []PlaylistTrack) []PlaylistTrack {
		if index < 0 || index >= len(tracks) {
			return tracks
		}
		return append(tracks[:index], tracks[index+1:]...)
	})
}

// ReorderPlaylistTracks 调整 M3U 里的顺序。
func ReorderPlaylistTracks(root, group, name string, from, to int) error {
	return mutatePlaylist(root, group, name, func(tracks []PlaylistTrack) []PlaylistTrack {
		return moveItem(tracks, from, to)
	})
}

func moveItem[T any](items []T, from, to int) []T {
	if from < 0 || to < 0 || from >= len(items) || to >= len(items) || from == to {
		return items
	}
	item := items[from]
	items = append(items[:from], items[from+1:]...)
	if to > len(items) {
		to = len(items)
	}
	items = append(items[:to], append([]T{item}, items[to:]...)...)
	return items
}

// ReorderPlaylists 通过重写文件名前缀保持文件夹里的顺序。
func ReorderPlaylists(root, group, name string, to int) error {
	dir, err := relInside(root, group)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var files []string
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.IsDir() || (!strings.EqualFold(ext, ".m3u") && !strings.EqualFold(ext, ".m3u8")) {
			continue
		}
		files = append(files, entry.Name())
	}
	sort.Strings(files)
	from := -1
	for i, file := range files {
		if displayPlaylistName(file) == name {
			from = i
			break
		}
	}
	if from < 0 {
		return os.ErrNotExist
	}
	files = moveItem(files, from, to)
	for i, file := range files {
		tmp := filepath.Join(dir, ".reorder-"+pad2(i)+"-"+file)
		if err := os.Rename(filepath.Join(dir, file), tmp); err != nil {
			return err
		}
		files[i] = filepath.Base(tmp)
	}
	for i, file := range files {
		display := displayPlaylistName(strings.TrimPrefix(file, ".reorder-"+pad2(i)+"-"))
		// displayPlaylistName on a name that still has the reorder prefix is wrong.
		raw := strings.TrimPrefix(file, ".reorder-"+pad2(i)+"-")
		display = displayPlaylistName(raw)
		dest := pad2(i+1) + " " + display + filepath.Ext(raw)
		if err := os.Rename(filepath.Join(dir, file), filepath.Join(dir, dest)); err != nil {
			return err
		}
	}
	return nil
}

type importBucket struct {
	path   string
	tracks []PlaylistTrack
	locked bool
}

// ImportFolder 按来源文件夹生成分组，并把音频与已有 M3U 写成标准 M3U。
// 同名的现成 M3U 优先保留，散落音频会改用另一个文件名，避免互相覆盖。
func ImportFolder(src, destRoot string) error {
	src = cleanRoot(engine.NormalizeUserPath(src))
	destRoot = cleanRoot(engine.NormalizeUserPath(destRoot))
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return os.ErrNotExist
	}
	if pathWithin(src, destRoot) || pathWithin(destRoot, src) {
		return os.ErrInvalid
	}
	buckets := map[string]*importBucket{}
	type pendingAudio struct {
		preferred string
		track     PlaylistTrack
	}
	var audios []pendingAudio
	walkErr := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(info.Name()))
		rel, relErr := filepath.Rel(src, path)
		if relErr != nil {
			return nil
		}
		relDir := filepath.Dir(rel)
		if relDir == "." {
			relDir = ""
		}
		switch ext {
		case ".m3u", ".m3u8":
			target := filepath.Join(destRoot, relDir, filepath.Base(path))
			list := readM3U(path, displayPlaylistName(info.Name()))
			buckets[pathKey(target)] = &importBucket{path: target, tracks: list.Tracks, locked: true}
		default:
			if _, ok := audioKind(info.Name()); !ok {
				return nil
			}
			groupDir := filepath.Join(destRoot, relDir)
			base := filepath.Base(filepath.Dir(path))
			if relDir == "" {
				base = filepath.Base(src)
				groupDir = filepath.Join(destRoot, base)
			}
			title := fileStem(path)
			artist := ""
			if a, t, ok := ParseLooseName(title); ok {
				artist, title = a, t
			}
			audios = append(audios, pendingAudio{
				preferred: filepath.Join(groupDir, safeComponent(base, "曲目")+".m3u"),
				track:     PlaylistTrack{Path: path, Title: title, Artist: artist},
			})
		}
		return nil
	})
	if walkErr != nil {
		return walkErr
	}
	for _, audio := range audios {
		target := audio.preferred
		if bucket := buckets[pathKey(target)]; bucket != nil && bucket.locked {
			dir := filepath.Dir(target)
			stem := strings.TrimSuffix(filepath.Base(target), filepath.Ext(target))
			target = filepath.Join(dir, stem+" 曲目.m3u")
		}
		bucket := buckets[pathKey(target)]
		if bucket == nil {
			bucket = &importBucket{path: target}
			buckets[pathKey(target)] = bucket
		}
		if bucket.locked {
			continue
		}
		seen := false
		for _, track := range bucket.tracks {
			if pathKey(track.Path) == pathKey(audio.track.Path) {
				seen = true
				break
			}
		}
		if !seen {
			bucket.tracks = append(bucket.tracks, audio.track)
		}
	}
	for _, bucket := range buckets {
		if err := writeM3U(bucket.path, bucket.tracks); err != nil {
			return err
		}
	}
	return nil
}

// RetargetPlaylists 在文件被移动后，把歌单里的旧路径改成新路径。
func RetargetPlaylists(root string, moves map[string]string) error {
	root = cleanRoot(root)
	if root == "" || len(moves) == 0 {
		return nil
	}
	byKey := map[string]string{}
	for src, dest := range moves {
		if strings.TrimSpace(src) == "" || strings.TrimSpace(dest) == "" {
			continue
		}
		byKey[pathKey(src)] = dest
	}
	if len(byKey) == 0 {
		return nil
	}
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		ext := filepath.Ext(info.Name())
		if !strings.EqualFold(ext, ".m3u") && !strings.EqualFold(ext, ".m3u8") {
			return nil
		}
		list := readM3U(path, displayPlaylistName(info.Name()))
		changed := false
		for i, track := range list.Tracks {
			if dest, ok := byKey[pathKey(track.Path)]; ok {
				list.Tracks[i].Path = dest
				list.Tracks[i].Missing = false
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return writeM3U(path, list.Tracks)
	})
}

// ExportTree 把歌单目录复制成文件夹树。copyAudio 为真时一并复制音频并改用相对路径。
func ExportTree(root, dest string, copyAudio bool) error {
	root = cleanRoot(root)
	dest = cleanRoot(dest)
	if root == "" || dest == "" || pathWithin(root, dest) || pathKey(root) == pathKey(dest) {
		return os.ErrInvalid
	}
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		ext := filepath.Ext(info.Name())
		if !strings.EqualFold(ext, ".m3u") && !strings.EqualFold(ext, ".m3u8") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		list := readM3U(path, displayPlaylistName(info.Name()))
		if copyAudio {
			for i, track := range list.Tracks {
				if track.Missing {
					continue
				}
				base := filepath.Base(track.Path)
				copied := filepath.Join(filepath.Dir(target), base)
				if _, err := os.Stat(copied); err == nil {
					stem := strings.TrimSuffix(base, filepath.Ext(base))
					copied = filepath.Join(filepath.Dir(target), stem+"-"+pad2(i+1)+filepath.Ext(base))
				}
				if err := copyFile(track.Path, copied); err != nil {
					continue
				}
				relAudio, _ := filepath.Rel(filepath.Dir(target), copied)
				list.Tracks[i].Path = filepath.ToSlash(relAudio)
			}
		}
		return writeM3U(target, list.Tracks)
	})
}

// SaveTracksAsPlaylist 把一组路径写成新歌单。
func SaveTracksAsPlaylist(root, group, name string, paths []string) error {
	if err := CreatePlaylist(root, group, name); err != nil {
		return err
	}
	return AddPlaylistTracks(root, group, name, paths)
}
