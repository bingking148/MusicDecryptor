package library

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var trackIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Handler 只提供已经进入曲库的音频和封面，不接受任意路径。
type Handler struct {
	lib *Library
}

func NewHandler(lib *Library) http.Handler {
	return &Handler{lib: lib}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	parts := strings.Split(strings.Trim(path.Clean(r.URL.Path), "/"), "/")
	if len(parts) != 3 || parts[0] != "media" || !trackIDPattern.MatchString(parts[2]) {
		http.NotFound(w, r)
		return
	}
	switch parts[1] {
	case "audio":
		h.serveAudio(w, r, parts[2])
	case "cover":
		h.serveCover(w, r, parts[2])
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) serveAudio(w http.ResponseWriter, r *http.Request, id string) {
	filePath, mime, mod, ok := h.lib.Audio(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(filePath), mod, f)
}

func (h *Handler) serveCover(w http.ResponseWriter, r *http.Request, id string) {
	data, mime, mod, ok := h.lib.Cover(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ext := ".img"
	switch mime {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		ext = ".webp"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "cover"+ext, mod, bytes.NewReader(data))
}

// Digest 汇总刚解密出来的文件，供完成卡片使用。
type Digest struct {
	Files         int           `json:"files"`
	Duration      float64       `json:"duration"`
	KnownDuration int           `json:"knownDuration"`
	Formats       []FormatCount `json:"formats"`
	Covers        []string      `json:"covers"`
}

type FormatCount struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Quality string `json:"quality,omitempty"`
}

func DigestFiles(paths []string) Digest {
	type bucket struct {
		count   int
		quality string
	}
	formats := map[string]*bucket{}
	var order []string
	digest := Digest{Formats: []FormatCount{}, Covers: []string{}}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		digest.Files++
		meta := ReadEmbedded(path)
		name := meta.formatLabel(filepath.Ext(path))
		if meta.container != "" {
			name = meta.container
		}
		if name == "" {
			name = strings.ToUpper(strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
		}
		slot := formats[name]
		if slot == nil {
			slot = &bucket{}
			formats[name] = slot
			order = append(order, name)
		}
		slot.count++
		if slot.quality == "" && meta.Quality != "" {
			slot.quality = meta.Quality
		}
		if meta.Duration > 0 {
			digest.Duration += meta.Duration
			digest.KnownDuration++
		}
		if len(digest.Covers) < 4 && len(meta.Cover) > 0 {
			if thumb := thumbDataURL(meta.Cover); thumb != "" {
				digest.Covers = append(digest.Covers, thumb)
			}
		}
	}
	for _, name := range order {
		slot := formats[name]
		digest.Formats = append(digest.Formats, FormatCount{Name: name, Count: slot.count, Quality: slot.quality})
	}
	return digest
}

func thumbDataURL(data []byte) string {
	jpg := thumbJPEG(data)
	if len(jpg) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)
}
