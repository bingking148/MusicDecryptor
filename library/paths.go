package library

import (
	"path/filepath"
	"runtime"
	"strings"
)

func pathKey(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	abs = filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return abs
}

func pathWithin(parent, child string) bool {
	parent = pathKey(parent)
	child = pathKey(child)
	if parent == "" || child == "" {
		return false
	}
	if parent == child {
		return true
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." {
		return rel == "."
	}
	sep := string(filepath.Separator)
	return rel != ".." && !strings.HasPrefix(rel, ".."+sep)
}

// MergeRoots 合并曲库目录、输出目录和本次解密目录。子目录已包含时不再重复扫描。
func MergeRoots(groups ...[]string) []string {
	var keys []string
	for _, group := range groups {
		for _, raw := range group {
			key := pathKey(raw)
			if key == "" || key == "." {
				continue
			}
			keys = append(keys, key)
		}
	}
	var out []string
	for _, key := range keys {
		covered := false
		for _, other := range keys {
			if other == key {
				continue
			}
			if pathWithin(other, key) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		dup := false
		for _, existing := range out {
			if existing == key {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, key)
		}
	}
	return out
}

func safeComponent(name, fallback string) string {
	name = strings.TrimSpace(name)
	name = strings.NewReplacer(
		`\`, "", `/`, "", `:`, "：", `*`, "", `?`, "",
		`"`, "", `<`, "", `>`, "", `|`, "",
	).Replace(name)
	name = strings.Trim(name, " .")
	if name == "" || name == "." || name == ".." {
		return fallback
	}
	runes := []rune(name)
	if len(runes) > 80 {
		name = strings.TrimRight(string(runes[:80]), " .")
	}
	if name == "" {
		return fallback
	}
	return name
}
