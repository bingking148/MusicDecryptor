package library

import (
	"path/filepath"
	"strings"
)

// ParseLooseName 只接受「艺术家 - 标题」这一种文件名。
// 序号、多个分隔符或其他写法都不猜测。
func ParseLooseName(base string) (artist, title string, ok bool) {
	base = strings.TrimSpace(base)
	parts := strings.Split(base, " - ")
	if len(parts) != 2 {
		return "", "", false
	}
	artist = strings.TrimSpace(parts[0])
	title = strings.TrimSpace(parts[1])
	if artist == "" || title == "" || digitsOnly(artist) || digitsOnly(title) {
		return "", "", false
	}
	if strings.ContainsAny(artist, `\/`) || strings.ContainsAny(title, `\/`) {
		return "", "", false
	}
	return artist, title, true
}

func digitsOnly(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func fileStem(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext)
}
