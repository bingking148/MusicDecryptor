package library

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// TagFill 描述准备写回文件的缺失字段。已有的非空标签不会被覆盖。
type TagFill struct {
	Title  string
	Artist string
	Album  string
	Cover  []byte
	MIME   string
}

// TagWrite 是实际写回的结果。
type TagWrite struct {
	Wrote   []string `json:"wrote"`
	Skipped string   `json:"skipped,omitempty"`
}

// FillMissingTags 只补文件里还没有的标题、艺术家、专辑和封面。
func FillMissingTags(path string, fill TagFill) (TagWrite, error) {
	embedded := ReadEmbedded(path)
	wantTitle := fill.Title != "" && embedded.TitleFrom != "tag"
	wantArtist := fill.Artist != "" && embedded.ArtistFrom != "tag"
	wantAlbum := fill.Album != "" && embedded.AlbumFrom != "tag"
	wantCover := len(fill.Cover) > 0 && embedded.CoverFrom != "tag"
	if !wantTitle && !wantArtist && !wantAlbum && !wantCover {
		return TagWrite{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return TagWrite{}, err
	}
	magic := make([]byte, 12)
	n, _ := io.ReadFull(f, magic)
	_ = f.Close()
	switch {
	case bytesHas(magic[:n], "ID3") || looksLikeMP3(path, magic[:n]):
		wrote, err := fillID3(path, wantTitle, wantArtist, wantAlbum, wantCover, fill)
		return TagWrite{Wrote: wrote}, err
	case bytesHas(magic[:n], "fLaC"):
		wrote, err := fillFLAC(path, wantTitle, wantArtist, wantAlbum, wantCover, fill)
		return TagWrite{Wrote: wrote}, err
	default:
		return TagWrite{Skipped: "这个格式只整理位置，不改写标签"}, nil
	}
}

func bytesHas(data []byte, prefix string) bool {
	return len(data) >= len(prefix) && string(data[:len(prefix)]) == prefix
}

func looksLikeMP3(path string, magic []byte) bool {
	ext := strings.ToLower(path)
	if !strings.HasSuffix(ext, ".mp3") {
		return false
	}
	if bytesHas(magic, "ID3") || bytesHas(magic, "fLaC") || bytesHas(magic, "OggS") || bytesHas(magic, "RIFF") {
		return false
	}
	return true
}

func fillID3(path string, title, artist, album, cover bool, fill TagFill) ([]string, error) {
	ver, frames, audioAt, err := loadID3Frames(path)
	if err != nil {
		return nil, err
	}
	var wrote []string
	if title && !hasFrameText(frames, "TIT2") {
		frames = append(frames, buildTextFrame(ver, "TIT2", fill.Title))
		wrote = append(wrote, "title")
	}
	if artist && !hasFrameText(frames, "TPE1") {
		frames = append(frames, buildTextFrame(ver, "TPE1", fill.Artist))
		wrote = append(wrote, "artist")
	}
	if album && !hasFrameText(frames, "TALB") {
		frames = append(frames, buildTextFrame(ver, "TALB", fill.Album))
		wrote = append(wrote, "album")
	}
	if cover && !hasAPIC(frames) {
		mime := fill.MIME
		if mime == "" {
			mime = detectImage(fill.Cover, "")
		}
		if mime == "" {
			mime = "image/jpeg"
		}
		frames = append(frames, buildAPICFrame(string(fill.Cover), mime))
		wrote = append(wrote, "cover")
	}
	if len(wrote) == 0 {
		return nil, nil
	}
	if err := rewriteID3(path, frames, ver, audioAt); err != nil {
		return nil, err
	}
	return wrote, nil
}

func fillFLAC(path string, title, artist, album, cover bool, fill TagFill) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	blocks, audioAt, ok := readFLACBlocks(f)
	if !ok {
		f.Close()
		return nil, fmt.Errorf("无法读取 FLAC 标签")
	}
	var wrote []string
	idx := -1
	for i, block := range blocks {
		if block.kind == 4 {
			idx = i
			break
		}
	}
	vendor := "musicdecryptor"
	var comments []string
	if idx >= 0 {
		vendor, comments = readVorbisList(blocks[idx].data)
	}
	comments, added := upsertComments(comments, title, artist, album, fill)
	wrote = append(wrote, added...)
	if idx >= 0 {
		blocks[idx].data = buildVorbisComment(vendor, comments)
	} else if len(added) > 0 {
		blocks = append(blocks, flacBlock{kind: 4, data: buildVorbisComment(vendor, comments)})
	}
	if cover && !flacHasPicture(blocks) {
		mime := fill.MIME
		if mime == "" {
			mime = detectImage(fill.Cover, "")
		}
		if mime == "" {
			mime = "image/jpeg"
		}
		blocks = append(blocks, flacBlock{kind: 6, data: buildPictureBlock(mime, fill.Cover)})
		wrote = append(wrote, "cover")
	}
	if len(wrote) == 0 {
		f.Close()
		return nil, nil
	}
	header := writeFLACBlocks(blocks)
	if _, err := f.Seek(audioAt, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	tmp := path + ".tagtmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		f.Close()
		return nil, err
	}
	_, err = out.Write(header)
	if err == nil {
		_, err = io.Copy(out, f)
	}
	f.Close()
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp)
		return nil, err
	}
	if err := replaceFile(tmp, path); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return wrote, nil
}

func flacHasPicture(blocks []flacBlock) bool {
	for _, block := range blocks {
		if block.kind == 6 && len(block.data) > 32 {
			return true
		}
	}
	return false
}

func upsertComments(comments []string, title, artist, album bool, fill TagFill) ([]string, []string) {
	has := map[string]bool{}
	for _, comment := range comments {
		key, val, ok := strings.Cut(comment, "=")
		if !ok || cleanTag(val) == "" {
			continue
		}
		has[strings.ToUpper(strings.TrimSpace(key))] = true
	}
	var wrote []string
	if title && !has["TITLE"] {
		comments = append(comments, "TITLE="+fill.Title)
		wrote = append(wrote, "title")
	}
	if artist && !has["ARTIST"] {
		comments = append(comments, "ARTIST="+fill.Artist)
		wrote = append(wrote, "artist")
	}
	if album && !has["ALBUM"] {
		comments = append(comments, "ALBUM="+fill.Album)
		wrote = append(wrote, "album")
	}
	return comments, wrote
}
