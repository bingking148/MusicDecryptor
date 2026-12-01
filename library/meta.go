package library

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Meta 是从一个音频文件和它旁边的文件里读到的信息。
// From 字段只可能是 tag、filename、folder，不会编造内容。
type Meta struct {
	Title      string
	Artist     string
	Album      string
	TitleFrom  string
	ArtistFrom string
	AlbumFrom  string
	Duration   float64
	Quality    string
	SampleRate int
	Bits       int
	Cover      []byte
	CoverMIME  string
	CoverFrom  string
	Lyrics     Lyrics
	container  string
	coverFront bool
}

func (m Meta) formatLabel(ext string) string {
	if m.container != "" {
		return m.container
	}
	return strings.ToUpper(strings.TrimPrefix(strings.ToLower(ext), "."))
}

func setTag(field, from *string, value string) {
	value = cleanTag(value)
	if value == "" || *field != "" {
		return
	}
	*field = value
	*from = "tag"
}

func considerLyrics(meta *Meta, next Lyrics) {
	if betterLyrics(next, meta.Lyrics) {
		meta.Lyrics = next
	}
}

func betterLyrics(next, prev Lyrics) bool {
	if len(next.Lines) == 0 {
		return false
	}
	if len(prev.Lines) == 0 {
		return true
	}
	if next.Synced != prev.Synced {
		return next.Synced
	}
	return len(next.Lines) > len(prev.Lines)
}

func setCover(meta *Meta, data []byte, declared string, picType int, from string) {
	if len(data) < 16 || len(data) > 3<<20 {
		return
	}
	mime := detectImage(data, declared)
	if mime == "" {
		return
	}
	front := picType == 3 || picType == 0
	if len(meta.Cover) > 0 && meta.coverFront && !front {
		return
	}
	meta.Cover = append([]byte(nil), data...)
	meta.CoverMIME = mime
	meta.CoverFrom = from
	meta.coverFront = front
}

func detectImage(data []byte, declared string) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return "image/png"
	case len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))):
		return "image/gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	}
	declared = strings.ToLower(strings.TrimSpace(declared))
	if strings.HasPrefix(declared, "image/") {
		return declared
	}
	return ""
}

// ReadEmbedded 只读取文件内部的标签、封面和歌词。
func ReadEmbedded(path string) Meta {
	f, err := os.Open(path)
	if err != nil {
		return Meta{Lyrics: emptyLyrics()}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Meta{Lyrics: emptyLyrics()}
	}
	meta := readEmbedded(f, info.Size())
	if meta.Lyrics.Lines == nil {
		meta.Lyrics = emptyLyrics()
	}
	return meta
}

func readEmbedded(f *os.File, size int64) Meta {
	magic := make([]byte, 12)
	n, _ := io.ReadFull(f, magic)
	_, _ = f.Seek(0, io.SeekStart)
	switch {
	case bytes.HasPrefix(magic[:n], []byte("ID3")):
		meta, _ := readID3(f)
		return meta
	case bytes.HasPrefix(magic[:n], []byte("fLaC")):
		return readFLAC(f)
	case bytes.HasPrefix(magic[:n], []byte("OggS")):
		return readOgg(f)
	case n >= 8 && string(magic[4:8]) == "ftyp":
		return readMP4(f, size)
	case bytes.HasPrefix(magic[:n], []byte("RIFF")):
		return readWAV(f)
	default:
		var meta Meta
		fillID3v1(f, &meta)
		return meta
	}
}

// ResolveMeta 用内嵌标签、保守的文件名和同目录封面补全展示信息。
// 补上的内容会标出来源，不会把猜出来的文字写回调用方以外的地方。
func ResolveMeta(path string) Meta {
	meta := ReadEmbedded(path)
	stem := fileStem(path)
	if meta.Title == "" || meta.Artist == "" {
		if artist, title, ok := ParseLooseName(stem); ok {
			if meta.Artist == "" {
				meta.Artist = artist
				meta.ArtistFrom = "filename"
			}
			if meta.Title == "" {
				meta.Title = title
				meta.TitleFrom = "filename"
			}
		}
	}
	if meta.Title == "" {
		meta.Title = stem
		meta.TitleFrom = ""
	}
	if len(meta.Cover) == 0 {
		if data, mime := findFolderArt(filepath.Dir(path)); len(data) > 0 {
			setCover(&meta, data, mime, 3, "folder")
		}
	}
	sidecar := findSidecarLRC(path)
	chosen := ChooseLyrics(meta.Lyrics, sidecar)
	meta.Lyrics = chosen
	return meta
}

var folderArtStems = []string{"cover", "folder", "album", "front", "albumart"}

func findFolderArt(dir string) ([]byte, string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, ""
	}
	found := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" {
			continue
		}
		stem := strings.ToLower(strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())))
		found[stem] = filepath.Join(dir, entry.Name())
	}
	for _, stem := range folderArtStems {
		path, ok := found[stem]
		if !ok {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil || len(data) < 16 || len(data) > 8<<20 {
			continue
		}
		if detectImage(data, "") == "" {
			continue
		}
		return data, detectImage(data, "")
	}
	return nil, ""
}

func findSidecarLRC(audioPath string) Lyrics {
	dir := filepath.Dir(audioPath)
	stem := strings.ToLower(fileStem(audioPath) + ".lrc")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return emptyLyrics()
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.ToLower(entry.Name()) == stem {
			return InterpretLyrics(readTextFile(filepath.Join(dir, entry.Name())), "lrc")
		}
	}
	return emptyLyrics()
}
