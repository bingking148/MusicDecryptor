package library

import (
	"bytes"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// LyricLine 是一行歌词。无时间轴时 TimeMs 为 -1。
type LyricLine struct {
	TimeMs int    `json:"timeMs"`
	Text   string `json:"text"`
}

// Lyrics 是一首歌最终采用的歌词。Source 为 lrc（同名文件）或 embedded（内嵌）。
type Lyrics struct {
	Synced bool        `json:"synced"`
	Source string      `json:"source"`
	Lines  []LyricLine `json:"lines"`
}

func emptyLyrics() Lyrics {
	return Lyrics{Lines: []LyricLine{}}
}

func cloneLyrics(in Lyrics) Lyrics {
	out := in
	if len(in.Lines) == 0 {
		out.Lines = []LyricLine{}
		return out
	}
	out.Lines = append([]LyricLine(nil), in.Lines...)
	return out
}

var (
	lrcStamp  = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?]`)
	lrcWord   = regexp.MustCompile(`<\d{1,3}:\d{2}(?:[.:]\d{1,3})?>`)
	lrcOffset = regexp.MustCompile(`(?i)^\[offset:\s*([+-]?\d+)\s*]`)
	lrcMeta   = regexp.MustCompile(`(?i)^\[[a-z][a-z0-9_-]*:.*\]$`)
)

// ParseLRC 解析 LRC 文本。存在任一时间标签时返回同步歌词。
func ParseLRC(text string) Lyrics {
	ly, ok := parseLRC(text)
	if !ok || len(ly.Lines) == 0 {
		return emptyLyrics()
	}
	return ly
}

// InterpretLyrics 识别内嵌或外部文本：能解析出时间轴就当作同步歌词，否则按行保留。
func InterpretLyrics(text, source string) Lyrics {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\uFEFF"))
	if text == "" {
		return emptyLyrics()
	}
	if ly, ok := parseLRC(text); ok && len(ly.Lines) > 0 {
		ly.Source = source
		return ly
	}
	var lines []LyricLine
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" || lrcMeta.MatchString(line) {
			continue
		}
		lines = append(lines, LyricLine{TimeMs: -1, Text: line})
		if len(lines) >= 5000 {
			break
		}
	}
	if len(lines) == 0 {
		return emptyLyrics()
	}
	return Lyrics{Synced: false, Source: source, Lines: lines}
}

// ChooseLyrics 在内嵌歌词和同名 .lrc 之间选择。
// 有时间轴的优先；都没有时间轴时采用同名文件。
func ChooseLyrics(embedded, sidecar Lyrics) Lyrics {
	if sidecar.Synced {
		return cloneLyrics(sidecar)
	}
	if embedded.Synced {
		return cloneLyrics(embedded)
	}
	if len(sidecar.Lines) > 0 {
		return cloneLyrics(sidecar)
	}
	if len(embedded.Lines) > 0 {
		return cloneLyrics(embedded)
	}
	return emptyLyrics()
}

// ActiveLyricIndex 返回当前时间应高亮的行。无时间轴或还没到第一行时返回 -1。
func ActiveLyricIndex(lines []LyricLine, positionMs int) int {
	active := -1
	for i, line := range lines {
		if line.TimeMs < 0 {
			continue
		}
		if line.TimeMs <= positionMs {
			active = i
			continue
		}
		break
	}
	return active
}

func parseLRC(text string) (Lyrics, bool) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\uFEFF"))
	offset := 0
	saw := false
	var lines []LyricLine
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		if m := lrcOffset.FindStringSubmatch(line); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				offset = n
			}
			continue
		}
		matches := lrcStamp.FindAllStringSubmatch(line, -1)
		if len(matches) == 0 {
			continue
		}
		saw = true
		body := strings.TrimSpace(lrcWord.ReplaceAllString(lrcStamp.ReplaceAllString(line, ""), ""))
		if body == "" {
			continue
		}
		for _, match := range matches {
			lines = append(lines, LyricLine{TimeMs: stampMS(match[1], match[2], match[3]), Text: body})
			if len(lines) >= 5000 {
				break
			}
		}
	}
	if !saw {
		return emptyLyrics(), false
	}
	for i := range lines {
		ms := lines[i].TimeMs + offset
		if ms < 0 {
			ms = 0
		}
		lines[i].TimeMs = ms
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].TimeMs < lines[j].TimeMs })
	return Lyrics{Synced: true, Lines: lines}, true
}

func stampMS(min, sec, frac string) int {
	m, _ := strconv.Atoi(min)
	s, _ := strconv.Atoi(sec)
	return m*60_000 + s*1_000 + fracMS(frac)
}

func fracMS(frac string) int {
	if frac == "" {
		return 0
	}
	for len(frac) < 3 {
		frac += "0"
	}
	if len(frac) > 3 {
		frac = frac[:3]
	}
	n, _ := strconv.Atoi(frac)
	return n
}

func readTextFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return ""
	}
	if len(data) > 1<<20 {
		data = data[:1<<20]
	}
	return decodeText(data)
}

func decodeText(data []byte) string {
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		data = data[3:]
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) {
		return strings.TrimSpace(utf16LE(data[2:]))
	}
	if bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		return strings.TrimSpace(utf16BE(data[2:]))
	}
	if utf8.Valid(data) {
		return string(data)
	}
	decoded, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), data)
	if err == nil && utf8.Valid(decoded) {
		return string(decoded)
	}
	return string(data)
}
