package library

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxTracks = 8000

var errScanLimit = errors.New("scan limit")

// Track 是曲库里的一首可播放音频。
type Track struct {
	ID           string  `json:"id"`
	Path         string  `json:"path"`
	Name         string  `json:"name"`
	Title        string  `json:"title"`
	Artist       string  `json:"artist"`
	Album        string  `json:"album"`
	TitleFrom    string  `json:"titleFrom,omitempty"`
	ArtistFrom   string  `json:"artistFrom,omitempty"`
	AlbumFrom    string  `json:"albumFrom,omitempty"`
	Format       string  `json:"format"`
	Quality      string  `json:"quality,omitempty"`
	Duration     float64 `json:"duration"`
	Size         int64   `json:"size"`
	ModTime      int64   `json:"modTime"`
	HasCover     bool    `json:"hasCover"`
	CoverFrom    string  `json:"coverFrom,omitempty"`
	HasLyrics    bool    `json:"hasLyrics"`
	LyricsSynced bool    `json:"lyricsSynced"`
}

// Playback 是当前队列位置，以及这首歌的歌词。
type Playback struct {
	Track   *Track `json:"track"`
	Lyrics  Lyrics `json:"lyrics"`
	Index   int    `json:"index"`
	Count   int    `json:"count"`
	HasNext bool   `json:"hasNext"`
	HasPrev bool   `json:"hasPrev"`
	Changed bool   `json:"changed"`
}

// Snapshot 是一次扫描后的曲库。
type Snapshot struct {
	Tracks   []Track  `json:"tracks"`
	Roots    []string `json:"roots"`
	Notice   string   `json:"notice,omitempty"`
	Playback Playback `json:"playback"`
}

type entry struct {
	Track     Track
	cover     []byte
	coverMIME string
	lyrics    Lyrics
	palette   []string
}

type cacheEntry struct {
	size    int64
	modNano int64
	lrcSize int64
	lrcNano int64
	meta    Meta
}

// Library 保存扫描结果和播放队列。
type Library struct {
	mu      sync.Mutex
	scanGen int
	tracks  []Track
	byID    map[string]*entry
	cache   map[string]cacheEntry
	queue   Queue
	roots   []string
	notice  string
	pinned  map[string]string
}

func New() *Library {
	return &Library{
		byID:   map[string]*entry{},
		cache:  map[string]cacheEntry{},
		queue:  newQueue(),
		pinned: map[string]string{},
	}
}

func (l *Library) Refresh(roots []string) Snapshot {
	l.mu.Lock()
	l.scanGen++
	gen := l.scanGen
	oldCache := l.cache
	l.mu.Unlock()

	merged := MergeRoots(roots)
	tracks, entries, existing, notice, newCache := scanRoots(merged, oldCache)

	l.mu.Lock()
	defer l.mu.Unlock()
	if gen != l.scanGen {
		return l.snapshotLocked()
	}
	l.tracks = tracks
	l.byID = entries
	l.cache = newCache
	l.roots = existing
	l.notice = notice
	l.restorePinnedLocked()
	l.queue.Retain(func(id string) bool {
		_, ok := l.byID[id]
		return ok
	})
	return l.snapshotLocked()
}

func (l *Library) Snapshot() Snapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.snapshotLocked()
}

func (l *Library) Play(id string, order []string) (Playback, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.byID[id]; !ok {
		return l.playbackLocked(), false
	}
	order = l.knownIDsLocked(order, id)
	if !l.queue.Play(order, id) {
		return l.playbackLocked(), false
	}
	pb := l.playbackLocked()
	pb.Changed = true
	return pb, true
}

func (l *Library) Next() Playback {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stepLocked(true)
}

func (l *Library) Prev() Playback {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stepLocked(false)
}

func (l *Library) stepLocked(forward bool) Playback {
	for {
		var ok bool
		if forward {
			_, ok = l.queue.Next()
		} else {
			_, ok = l.queue.Prev()
		}
		if !ok {
			return l.playbackLocked()
		}
		if id, has := l.queue.Current(); has && l.byID[id] != nil {
			pb := l.playbackLocked()
			pb.Changed = true
			return pb
		}
	}
}

func (l *Library) knownIDsLocked(order []string, must string) []string {
	out := make([]string, 0, len(order)+1)
	seen := map[string]bool{}
	for _, id := range order {
		if id == "" || seen[id] || l.byID[id] == nil {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if !seen[must] && l.byID[must] != nil {
		out = append(out, must)
	}
	return out
}

// Attach 让歌单里、但不在曲库目录中的文件也能播放。
func (l *Library) Attach(path string) (Track, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return Track{}, false
	}
	if _, ok := audioKind(info.Name()); !ok {
		return Track{}, false
	}
	key := pathKey(path)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byID == nil {
		l.byID = map[string]*entry{}
	}
	if l.pinned == nil {
		l.pinned = map[string]string{}
	}
	l.pinned[key] = path
	id := trackID(key)
	if existing := l.byID[id]; existing != nil {
		return existing.Track, true
	}
	ent := buildEntry(path, info, l.cache)
	l.byID[id] = ent
	return ent.Track, true
}

func (l *Library) restorePinnedLocked() {
	if len(l.pinned) == 0 {
		return
	}
	if l.byID == nil {
		l.byID = map[string]*entry{}
	}
	for key, path := range l.pinned {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			delete(l.pinned, key)
			continue
		}
		if _, ok := audioKind(info.Name()); !ok {
			delete(l.pinned, key)
			continue
		}
		id := trackID(key)
		if l.byID[id] != nil {
			continue
		}
		l.byID[id] = buildEntry(path, info, l.cache)
	}
}

func (l *Library) TrackByPath(path string) (Track, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	id := trackID(pathKey(path))
	ent := l.byID[id]
	if ent == nil {
		return Track{}, false
	}
	return ent.Track, true
}

func (l *Library) Audio(id string) (string, string, time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ent := l.byID[id]
	if ent == nil {
		return "", "", time.Time{}, false
	}
	return ent.Track.Path, mimeFor(ent.Track.Path), time.Unix(ent.Track.ModTime, 0), true
}

func (l *Library) Cover(id string) ([]byte, string, time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ent := l.byID[id]
	if ent == nil || len(ent.cover) == 0 {
		return nil, "", time.Time{}, false
	}
	return ent.cover, ent.coverMIME, time.Unix(ent.Track.ModTime, 0), true
}

func (l *Library) Palette(id string) []string {
	l.mu.Lock()
	ent := l.byID[id]
	if ent == nil || len(ent.cover) == 0 {
		l.mu.Unlock()
		return nil
	}
	if len(ent.palette) > 0 {
		out := append([]string(nil), ent.palette...)
		l.mu.Unlock()
		return out
	}
	cover := ent.cover
	l.mu.Unlock()
	colors := PaletteFromBytes(cover, 3)
	l.mu.Lock()
	if current := l.byID[id]; current != nil {
		current.palette = colors
	}
	l.mu.Unlock()
	return colors
}

func (l *Library) snapshotLocked() Snapshot {
	return Snapshot{
		Tracks:   append([]Track(nil), l.tracks...),
		Roots:    append([]string(nil), l.roots...),
		Notice:   l.notice,
		Playback: l.playbackLocked(),
	}
}

func (l *Library) playbackLocked() Playback {
	pb := Playback{Lyrics: emptyLyrics(), Index: -1, Count: len(l.queue.IDs)}
	id, ok := l.queue.Current()
	if !ok {
		return pb
	}
	ent := l.byID[id]
	if ent == nil {
		return pb
	}
	track := ent.Track
	pb.Track = &track
	pb.Lyrics = cloneLyrics(ent.lyrics)
	pb.Index = l.queue.Index
	pb.Count = len(l.queue.IDs)
	pb.HasNext = l.queue.hasNext()
	pb.HasPrev = l.queue.hasPrev()
	return pb
}

type audioFormat struct {
	label string
	mime  string
}

var audioExt = map[string]audioFormat{
	".flac": {label: "FLAC", mime: "audio/flac"},
	".ogg":  {label: "OGG", mime: "audio/ogg"},
	".oga":  {label: "OGG", mime: "audio/ogg"},
	".opus": {label: "OPUS", mime: "audio/ogg"},
	".mp3":  {label: "MP3", mime: "audio/mpeg"},
	".wav":  {label: "WAV", mime: "audio/wav"},
	".wave": {label: "WAV", mime: "audio/wav"},
	".m4a":  {label: "M4A", mime: "audio/mp4"},
	".aac":  {label: "AAC", mime: "audio/aac"},
	".mp4":  {label: "MP4", mime: "audio/mp4"},
}

func audioKind(name string) (audioFormat, bool) {
	if name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") {
		return audioFormat{}, false
	}
	kind, ok := audioExt[strings.ToLower(filepath.Ext(name))]
	return kind, ok
}

func mimeFor(path string) string {
	if kind, ok := audioKind(filepath.Base(path)); ok {
		return kind.mime
	}
	return "application/octet-stream"
}

func trackID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

func scanRoots(roots []string, old map[string]cacheEntry) ([]Track, map[string]*entry, []string, string, map[string]cacheEntry) {
	var existing []string
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		existing = append(existing, root)
	}
	newCache := map[string]cacheEntry{}
	byID := map[string]*entry{}
	var tracks []Track
	limited := false
	for _, root := range existing {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != root && skipDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if len(tracks) >= maxTracks {
				limited = true
				return errScanLimit
			}
			kind, ok := audioKind(d.Name())
			if !ok {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.Size() <= 0 {
				return nil
			}
			ent := buildEntryCached(path, info, kind, old, newCache)
			if _, dup := byID[ent.Track.ID]; dup {
				return nil
			}
			byID[ent.Track.ID] = ent
			tracks = append(tracks, ent.Track)
			return nil
		})
	}
	sort.Slice(tracks, func(i, j int) bool {
		ti := strings.ToLower(tracks[i].Title)
		tj := strings.ToLower(tracks[j].Title)
		if ti == tj {
			return tracks[i].Path < tracks[j].Path
		}
		return ti < tj
	})
	notice := ""
	if len(roots) > 0 && len(existing) == 0 {
		notice = "曲库目录不存在或无法读取"
	} else if limited {
		notice = "曲目较多，只读取了前一部分"
	}
	if tracks == nil {
		tracks = []Track{}
	}
	return tracks, byID, existing, notice, newCache
}

func skipDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "$recycle.bin", "system volume information":
		return true
	default:
		return false
	}
}

func buildEntry(path string, info os.FileInfo, cache map[string]cacheEntry) *entry {
	kind, _ := audioKind(info.Name())
	return buildEntryCached(path, info, kind, cache, cache)
}

func buildEntryCached(path string, info os.FileInfo, kind audioFormat, old, next map[string]cacheEntry) *entry {
	key := pathKey(path)
	lrcPath, lrcInfo := sidecarStat(path)
	cached, ok := old[key]
	var meta Meta
	if ok && cached.size == info.Size() && cached.modNano == info.ModTime().UnixNano() && sameSidecar(cached, lrcInfo) {
		meta = cached.meta
		if next != nil {
			next[key] = cached
		}
	} else {
		meta = ResolveMeta(path)
		if next != nil {
			entry := cacheEntry{size: info.Size(), modNano: info.ModTime().UnixNano(), meta: meta}
			if lrcInfo != nil {
				entry.lrcSize = lrcInfo.Size()
				entry.lrcNano = lrcInfo.ModTime().UnixNano()
			}
			next[key] = entry
		}
	}
	_ = lrcPath
	label := meta.formatLabel("." + strings.ToLower(kind.label))
	if meta.container != "" {
		label = meta.container
	} else if kind.label != "" {
		label = kind.label
	}
	track := Track{
		ID:           trackID(key),
		Path:         path,
		Name:         info.Name(),
		Title:        meta.Title,
		Artist:       meta.Artist,
		Album:        meta.Album,
		TitleFrom:    meta.TitleFrom,
		ArtistFrom:   meta.ArtistFrom,
		AlbumFrom:    meta.AlbumFrom,
		Format:       label,
		Quality:      meta.Quality,
		Duration:     meta.Duration,
		Size:         info.Size(),
		ModTime:      info.ModTime().Unix(),
		HasCover:     len(meta.Cover) > 0,
		CoverFrom:    meta.CoverFrom,
		HasLyrics:    len(meta.Lyrics.Lines) > 0,
		LyricsSynced: meta.Lyrics.Synced,
	}
	return &entry{Track: track, cover: meta.Cover, coverMIME: meta.CoverMIME, lyrics: meta.Lyrics}
}

func sidecarStat(audioPath string) (string, os.FileInfo) {
	dir := filepath.Dir(audioPath)
	stem := strings.ToLower(fileStem(audioPath) + ".lrc")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.ToLower(entry.Name()) != stem {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return "", nil
		}
		return filepath.Join(dir, entry.Name()), info
	}
	return "", nil
}

func sameSidecar(cached cacheEntry, info os.FileInfo) bool {
	if info == nil {
		return cached.lrcNano == 0 && cached.lrcSize == 0
	}
	return cached.lrcSize == info.Size() && cached.lrcNano == info.ModTime().UnixNano()
}
