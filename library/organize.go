package library

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	fallbackArtist = "未分类"
	fallbackAlbum  = "未分类专辑"
)

// OrganizeItem 是整理预览里的一行。
type OrganizeItem struct {
	Src        string   `json:"src"`
	Dest       string   `json:"dest"`
	Artist     string   `json:"artist"`
	Album      string   `json:"album"`
	Title      string   `json:"title"`
	ArtistFrom string   `json:"artistFrom,omitempty"`
	AlbumFrom  string   `json:"albumFrom,omitempty"`
	TitleFrom  string   `json:"titleFrom,omitempty"`
	Fill       []string `json:"fill"`
	Action     string   `json:"action"`
	Reason     string   `json:"reason,omitempty"`
}

// OrganizePlan 在真正复制或移动前给用户确认。
type OrganizePlan struct {
	Root     string         `json:"root"`
	Mode     string         `json:"mode"`
	FillTags bool           `json:"fillTags"`
	Items    []OrganizeItem `json:"items"`
}

// OrganizeResult 是执行后的计数。
type OrganizeResult struct {
	Copied  int            `json:"copied"`
	Moved   int            `json:"moved"`
	Filled  int            `json:"filled"`
	Skipped int            `json:"skipped"`
	Items   []OrganizeItem `json:"items"`
}

// PlanOrganize 计算目标路径。mode 只能是 copy 或 move。
func PlanOrganize(paths []string, root, mode string, fillTags bool) OrganizePlan {
	mode = normalizeMode(mode)
	root = cleanRoot(root)
	plan := OrganizePlan{Root: root, Mode: mode, FillTags: fillTags, Items: []OrganizeItem{}}
	used := map[string]string{}
	for _, src := range paths {
		item := planOne(src, root, mode, fillTags, used)
		plan.Items = append(plan.Items, item)
	}
	return plan
}

func normalizeMode(mode string) string {
	if mode == "move" {
		return "move"
	}
	return "copy"
}

func planOne(src, root, mode string, fillTags bool, used map[string]string) OrganizeItem {
	item := OrganizeItem{Src: src, Action: "skip", Fill: []string{}}
	if root == "" {
		item.Reason = "还没有曲库目录"
		return item
	}
	info, err := os.Stat(src)
	if err != nil || info.IsDir() {
		item.Reason = "找不到这个音频文件"
		return item
	}
	if _, ok := audioKind(info.Name()); !ok {
		item.Reason = "不是支持的音频文件"
		return item
	}
	meta := ResolveMeta(src)
	embedded := ReadEmbedded(src)
	item.Artist = meta.Artist
	item.Album = meta.Album
	item.Title = meta.Title
	item.ArtistFrom = meta.ArtistFrom
	item.AlbumFrom = meta.AlbumFrom
	item.TitleFrom = meta.TitleFrom
	if item.Title == "" {
		item.Title = fileStem(src)
	}
	artistDir := safeComponent(meta.Artist, fallbackArtist)
	albumDir := safeComponent(meta.Album, fallbackAlbum)
	if meta.Artist == "" {
		item.Reason = "艺术家未识别，将放入“未分类”"
	}
	fileName := safeComponent(item.Title, fileStem(src)) + strings.ToLower(filepath.Ext(src))
	dest := filepath.Join(root, artistDir, albumDir, fileName)
	dest = uniqueDest(dest, src, used)
	if !pathWithin(root, dest) {
		item.Reason = "目标路径超出曲库目录"
		return item
	}
	item.Dest = dest
	item.Action = mode
	if fillTags {
		if embedded.TitleFrom != "tag" && meta.TitleFrom == "filename" {
			item.Fill = append(item.Fill, "title")
		}
		if embedded.ArtistFrom != "tag" && meta.ArtistFrom == "filename" {
			item.Fill = append(item.Fill, "artist")
		}
		if embedded.AlbumFrom != "tag" && meta.Album != "" && meta.AlbumFrom == "tag" {
			item.Fill = append(item.Fill, "album")
		}
		if embedded.CoverFrom != "tag" && meta.CoverFrom == "folder" {
			item.Fill = append(item.Fill, "cover")
		}
	}
	if pathKey(src) == pathKey(dest) && len(item.Fill) == 0 {
		item.Action = "skip"
		item.Reason = "已经在目标位置"
	}
	return item
}

func cleanRoot(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return ""
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return filepath.Clean(root)
	}
	return filepath.Clean(abs)
}

func uniqueDest(dest, src string, used map[string]string) string {
	ext := filepath.Ext(dest)
	stem := strings.TrimSuffix(dest, ext)
	candidate := dest
	for n := 1; n < 1000; n++ {
		if n > 1 {
			candidate = stem + " (" + itoa(n) + ")" + ext
		}
		key := pathKey(candidate)
		if prev, ok := used[key]; ok && pathKey(prev) != pathKey(src) {
			continue
		}
		if _, err := os.Stat(candidate); err == nil && pathKey(candidate) != pathKey(src) {
			continue
		}
		used[key] = src
		return candidate
	}
	return dest
}

// ApplyOrganize 按同一套规则执行。复制不会删除原文件，移动才会。
func ApplyOrganize(paths []string, root, mode string, fillTags bool) OrganizeResult {
	plan := PlanOrganize(paths, root, mode, fillTags)
	result := OrganizeResult{Items: make([]OrganizeItem, 0, len(plan.Items))}
	for _, item := range plan.Items {
		if item.Action == "skip" || item.Dest == "" {
			result.Skipped++
			result.Items = append(result.Items, item)
			continue
		}
		meta := ResolveMeta(item.Src)
		if err := os.MkdirAll(filepath.Dir(item.Dest), 0o755); err != nil {
			item.Action = "skip"
			item.Reason = "无法创建目录"
			result.Skipped++
			result.Items = append(result.Items, item)
			continue
		}
		if pathKey(item.Src) == pathKey(item.Dest) {
			if fillTags && len(item.Fill) > 0 {
				var filled bool
				item, filled = writeFill(item.Src, item, meta)
				if filled {
					result.Filled++
				}
			}
			item.Action = "skip"
			if item.Reason == "" {
				item.Reason = "已在目标位置"
			}
			result.Skipped++
			result.Items = append(result.Items, item)
			continue
		}
		if _, err := os.Stat(item.Dest); err == nil {
			item.Action = "skip"
			item.Reason = "目标已存在同名文件，未覆盖"
			result.Skipped++
			result.Items = append(result.Items, item)
			continue
		}
		var err error
		if item.Action == "move" {
			err = moveFile(item.Src, item.Dest)
			if err == nil {
				result.Moved++
			}
		} else {
			err = copyFile(item.Src, item.Dest)
			if err == nil {
				result.Copied++
			}
		}
		if err != nil {
			item.Action = "skip"
			item.Reason = err.Error()
			result.Skipped++
			result.Items = append(result.Items, item)
			continue
		}
		if fillTags && len(item.Fill) > 0 {
			var filled bool
			item, filled = writeFill(item.Dest, item, meta)
			if filled {
				result.Filled++
			}
		}
		result.Items = append(result.Items, item)
	}
	return result
}

func writeFill(path string, item OrganizeItem, meta Meta) (OrganizeItem, bool) {
	write, err := FillMissingTags(path, TagFill{
		Title:  valueIf(contains(item.Fill, "title"), meta.Title),
		Artist: valueIf(contains(item.Fill, "artist"), meta.Artist),
		Album:  valueIf(contains(item.Fill, "album"), meta.Album),
		Cover:  coverIf(contains(item.Fill, "cover"), meta),
		MIME:   meta.CoverMIME,
	})
	if err != nil {
		item.Reason = "文件已就位，标签未写入：" + err.Error()
		return item, false
	}
	if write.Skipped != "" && item.Reason == "" {
		item.Reason = write.Skipped
	}
	return item, len(write.Wrote) > 0
}

func valueIf(ok bool, value string) string {
	if !ok {
		return ""
	}
	return value
}

func coverIf(ok bool, meta Meta) []byte {
	if !ok {
		return nil
	}
	return meta.Cover
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(dest)
	}
	return err
}

func moveFile(src, dest string) error {
	if err := os.Rename(src, dest); err == nil {
		return nil
	}
	if err := copyFile(src, dest); err != nil {
		return err
	}
	return os.Remove(src)
}
