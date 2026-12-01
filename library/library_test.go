package library

import (
	"bytes"
	"encoding/binary"
	"image"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var pngPixel = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 180, G: 40, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}()

func TestParseLRCAndActiveLine(t *testing.T) {
	ly := ParseLRC("[offset:500]\n[00:01.00]第一行\n[00:01.00][00:02.50]重复\n[ti:忽略]\n")
	if !ly.Synced || len(ly.Lines) != 3 {
		t.Fatalf("同步歌词 = %+v", ly)
	}
	if ly.Lines[0].TimeMs != 1500 || ly.Lines[1].Text != "重复" || ly.Lines[2].TimeMs != 3000 {
		t.Fatalf("时间轴不对: %+v", ly.Lines)
	}
	if got := ActiveLyricIndex(ly.Lines, 2000); got != 1 {
		t.Fatalf("高亮行 = %d", got)
	}
	if got := ActiveLyricIndex(ly.Lines, 0); got != -1 {
		t.Fatalf("开头不应高亮: %d", got)
	}
	plain := InterpretLyrics("只是一行\n\n第二行", "embedded")
	if plain.Synced || len(plain.Lines) != 2 || plain.Lines[0].TimeMs != -1 {
		t.Fatalf("无时间轴 = %+v", plain)
	}
	chosen := ChooseLyrics(plain, ly)
	if chosen.Source != "" && chosen.Source != ly.Source || !chosen.Synced {
		t.Fatalf("应优先同步歌词: %+v", chosen)
	}
	unsyncedFile := InterpretLyrics("旁边的歌词", "lrc")
	if got := ChooseLyrics(plain, unsyncedFile); got.Source != "lrc" {
		t.Fatalf("都没有时间轴时应使用同名文件: %+v", got)
	}
}

func TestFilenamePatterns(t *testing.T) {
	artist, title, ok := ParseLooseName("陈粒 - 小半")
	if !ok || artist != "陈粒" || title != "小半" {
		t.Fatalf("解析失败 %q %q %v", artist, title, ok)
	}
	for _, name := range []string{"01 - 小半", "陈粒 - 专辑 - 小半", "小半", "01 小半"} {
		if _, _, ok := ParseLooseName(name); ok {
			t.Fatalf("不应猜测 %q", name)
		}
	}
}

func TestQueue(t *testing.T) {
	q := newQueue()
	if q.Play([]string{"a", "a", "b", ""}, "b") != true || q.Index != 1 || len(q.IDs) != 2 {
		t.Fatalf("去重后的队列 = %+v", q)
	}
	if q.Play([]string{"a"}, "missing") {
		t.Fatal("未知曲目不应替换队列")
	}
	if _, ok := q.Next(); ok {
		t.Fatal("最后一首不能再向后")
	}
	if id, ok := q.Prev(); !ok || id != "a" || q.Index != 0 {
		t.Fatalf("上一首 = %s %v %+v", id, ok, q)
	}
	if _, ok := q.Prev(); ok {
		t.Fatal("第一首不能再向前")
	}
	q.Play([]string{"a", "b", "c"}, "b")
	q.Retain(func(id string) bool { return id != "a" })
	if cur, _ := q.Current(); cur != "b" || q.Index != 0 || q.hasPrev() || !q.hasNext() {
		t.Fatalf("删除后应停在原来的那首: %+v", q)
	}
	q.Retain(func(string) bool { return false })
	if _, ok := q.Current(); ok || q.Index != -1 {
		t.Fatalf("全部消失后应清空: %+v", q)
	}
}

func TestMergeRoots(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "out")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	got := MergeRoots([]string{child, root, root}, []string{other, "  "})
	if len(got) != 2 || got[0] != pathKey(root) || got[1] != pathKey(other) {
		t.Fatalf("合并结果 = %#v", got)
	}
}

func TestID3TagsCoverLyrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.mp3")
	tag := encodeID3(4, []id3Frame{
		buildTextFrame(4, "TIT2", "晴天"),
		buildTextFrame(4, "TPE1", "周杰伦"),
		buildTextFrame(4, "TALB", "叶惠美"),
		buildAPICFrame(string(pngPixel), "image/png"),
		{id: "USLT", data: append([]byte{3, 'z', 'h', 'o', 0}, "内嵌歌词"...)},
		buildSYLT(),
	})
	if err := os.WriteFile(path, append(tag, []byte("audio")...), 0o644); err != nil {
		t.Fatal(err)
	}
	meta := ReadEmbedded(path)
	if meta.Title != "晴天" || meta.Artist != "周杰伦" || meta.Album != "叶惠美" || meta.TitleFrom != "tag" {
		t.Fatalf("标签 = %+v", meta)
	}
	if meta.CoverMIME != "image/png" || !bytes.Equal(meta.Cover, pngPixel) {
		t.Fatalf("封面 %s %d", meta.CoverMIME, len(meta.Cover))
	}
	if !meta.Lyrics.Synced || meta.Lyrics.Lines[0].Text != "第一句" || meta.Lyrics.Lines[0].TimeMs != 1500 {
		t.Fatalf("同步歌词 = %+v", meta.Lyrics)
	}
	bare := filepath.Join(t.TempDir(), "周杰伦 - 晴天.mp3")
	if err := os.WriteFile(bare, []byte("audio-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrote, err := FillMissingTags(bare, TagFill{Title: "晴天", Artist: "周杰伦", Cover: pngPixel, MIME: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(wrote.Wrote, ",") != "title,artist,cover" {
		t.Fatalf("写入 = %+v", wrote)
	}
	again := ReadEmbedded(bare)
	if again.Title != "晴天" || again.Artist != "周杰伦" || again.CoverMIME != "image/png" {
		t.Fatalf("写回后 = %+v", again)
	}
	wrote, err = FillMissingTags(bare, TagFill{Title: "别的歌", Artist: "别人"})
	if err != nil || len(wrote.Wrote) != 0 {
		t.Fatalf("不应覆盖已有标签: %+v %v", wrote, err)
	}
}

func buildSYLT() id3Frame {
	body := []byte{3, 'z', 'h', 'o', 2, 1, 0}
	body = append(body, "第一句"...)
	body = append(body, 0)
	var ts [4]byte
	binary.BigEndian.PutUint32(ts[:], 1500)
	body = append(body, ts[:]...)
	return id3Frame{id: "SYLT", data: body}
}

func TestFLACAndFolderArtAndLRC(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.flac")
	comment := buildVorbisComment("test", []string{"TITLE=夜曲", "ARTIST=周杰伦", "LYRICS=[00:01.25]副歌"})
	stream := make([]byte, 34)
	var bits uint64
	bits |= uint64(44100) << 44
	bits |= 88200
	binary.BigEndian.PutUint64(stream[10:], bits)
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	writeBlock(&buf, 0, false, stream)
	writeBlock(&buf, 4, false, comment)
	writeBlock(&buf, 6, true, buildPictureBlock("image/png", pngPixel))
	buf.WriteString("frames")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	meta := ResolveMeta(path)
	if meta.Title != "夜曲" || meta.container != "FLAC" || meta.Duration < 1.9 || meta.Duration > 2.1 {
		t.Fatalf("flac = %+v", meta)
	}
	if meta.Quality == "" || !meta.Lyrics.Synced || meta.Lyrics.Lines[0].TimeMs != 1250 {
		t.Fatalf("音质或歌词 = %s %+v", meta.Quality, meta.Lyrics)
	}
	if !bytes.Equal(meta.Cover, pngPixel) {
		t.Fatal("flac 封面丢失")
	}

	bareDir := t.TempDir()
	bare := filepath.Join(bareDir, "陈粒 - 小半.mp3")
	if err := os.WriteFile(bare, []byte("mp3"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bareDir, "cover.jpg"), pngPixel, 0o644); err != nil {
		t.Fatal(err)
	}
	lrc := "[00:03.00]同名歌词\n"
	if err := os.WriteFile(filepath.Join(bareDir, "陈粒 - 小半.lrc"), []byte(lrc), 0o644); err != nil {
		t.Fatal(err)
	}
	resolved := ResolveMeta(bare)
	if resolved.Artist != "陈粒" || resolved.ArtistFrom != "filename" || resolved.Title != "小半" {
		t.Fatalf("文件名 = %+v", resolved)
	}
	if resolved.CoverFrom != "folder" || !resolved.Lyrics.Synced || resolved.Lyrics.Source != "lrc" {
		t.Fatalf("封面或歌词来源 = %+v", resolved)
	}
}

func writeBlock(buf *bytes.Buffer, kind byte, last bool, data []byte) {
	var hdr [4]byte
	hdr[0] = kind
	if last {
		hdr[0] |= 0x80
	}
	hdr[1] = byte(len(data) >> 16)
	hdr[2] = byte(len(data) >> 8)
	hdr[3] = byte(len(data))
	buf.Write(hdr[:])
	buf.Write(data)
}

func TestOggComments(t *testing.T) {
	comment := append([]byte{3}, []byte("vorbis")...)
	comment = append(comment, buildVorbisComment("test", []string{"TITLE=鼓楼", "ARTIST=赵雷"})...)
	comment = append(comment, 1)
	ident := append([]byte{1}, []byte("vorbis")...)
	page := buildOggPage([][]byte{ident, comment})
	path := filepath.Join(t.TempDir(), "a.ogg")
	if err := os.WriteFile(path, page, 0o644); err != nil {
		t.Fatal(err)
	}
	meta := ReadEmbedded(path)
	if meta.Title != "鼓楼" || meta.Artist != "赵雷" || meta.container != "OGG" {
		t.Fatalf("ogg = %+v", meta)
	}
}

func buildOggPage(packets [][]byte) []byte {
	var segs []byte
	var payload []byte
	for _, packet := range packets {
		for len(packet) >= 255 {
			segs = append(segs, 255)
			payload = append(payload, packet[:255]...)
			packet = packet[255:]
		}
		segs = append(segs, byte(len(packet)))
		payload = append(payload, packet...)
	}
	page := make([]byte, 27+len(segs)+len(payload))
	copy(page, "OggS")
	page[26] = byte(len(segs))
	copy(page[27:], segs)
	copy(page[27+len(segs):], payload)
	return page
}

func TestScanLibraryAndPlayback(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "sub")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, "周杰伦 - 晴天.mp3"), []byte("one"))
	mustWrite(t, filepath.Join(nested, "b.flac"), []byte("fLaC-not-really"))
	mustWrite(t, filepath.Join(root, "skip.mflac"), []byte("secret"))
	mustWrite(t, filepath.Join(root, "note.txt"), []byte("nope"))
	mustWrite(t, filepath.Join(root, "周杰伦 - 晴天.lrc"), []byte("[00:01.00]歌词"))
	lib := New()
	snap := lib.Refresh([]string{root})
	if len(snap.Tracks) != 2 {
		t.Fatalf("应只有两首音频: %+v", snap.Tracks)
	}
	var song Track
	for _, track := range snap.Tracks {
		if track.Artist == "周杰伦" {
			song = track
		}
	}
	if song.Title != "晴天" || !song.HasLyrics || !song.LyricsSynced {
		t.Fatalf("扫描结果 = %+v", song)
	}
	order := []string{snap.Tracks[0].ID, snap.Tracks[1].ID}
	pb, ok := lib.Play(song.ID, order)
	if !ok || pb.Track.ID != song.ID || !pb.Lyrics.Synced {
		t.Fatalf("播放 = %+v %v", pb, ok)
	}
	os.Remove(song.Path)
	again := lib.Refresh([]string{root})
	if again.Playback.Track != nil && again.Playback.Track.Path == song.Path {
		t.Fatal("文件删除后不应继续指向它")
	}
}

func TestOrganizeCopyAndMove(t *testing.T) {
	srcDir := t.TempDir()
	root := t.TempDir()
	loose := filepath.Join(srcDir, "陈粒 - 小半.mp3")
	mustWrite(t, loose, []byte("song"))
	mustWrite(t, filepath.Join(srcDir, "folder.jpg"), pngPixel)
	tagged := filepath.Join(srcDir, "keep.flac")
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	writeBlock(&buf, 0, false, make([]byte, 34))
	writeBlock(&buf, 4, true, buildVorbisComment("t", []string{"TITLE=夜曲", "ARTIST=周杰伦", "ALBUM=十一月的萧邦"}))
	buf.WriteString("audio")
	mustWrite(t, tagged, buf.Bytes())

	plan := PlanOrganize([]string{loose, tagged}, root, "copy", true)
	if len(plan.Items) != 2 {
		t.Fatal(plan)
	}
	var looseItem, taggedItem OrganizeItem
	for _, item := range plan.Items {
		if strings.HasSuffix(item.Src, "小半.mp3") {
			looseItem = item
		} else {
			taggedItem = item
		}
	}
	if looseItem.Artist != "陈粒" || !strings.Contains(looseItem.Dest, filepath.Join("陈粒", "未分类专辑")) {
		t.Fatalf("文件名整理 = %+v", looseItem)
	}
	if !contains(looseItem.Fill, "title") || !contains(looseItem.Fill, "cover") {
		t.Fatalf("应补标题和封面: %+v", looseItem.Fill)
	}
	if !strings.Contains(taggedItem.Dest, filepath.Join("周杰伦", "十一月的萧邦", "夜曲.flac")) {
		t.Fatalf("标签整理 = %+v", taggedItem)
	}
	result := ApplyOrganize([]string{loose, tagged}, root, "copy", true)
	if result.Copied != 2 {
		t.Fatalf("复制结果 = %+v", result)
	}
	if _, err := os.Stat(loose); err != nil {
		t.Fatal("复制不应删除源文件")
	}
	copied := looseItem.Dest
	meta := ReadEmbedded(copied)
	if meta.Title != "小半" || meta.Artist != "陈粒" || len(meta.Cover) == 0 {
		t.Fatalf("复制后的标签 = %+v", meta)
	}
	moved := ApplyOrganize([]string{loose}, t.TempDir(), "move", false)
	if moved.Moved != 1 {
		t.Fatalf("移动 = %+v", moved)
	}
	if _, err := os.Stat(loose); !os.IsNotExist(err) {
		t.Fatal("移动后源文件应消失")
	}
}

func TestPlaylistsImportExportReorder(t *testing.T) {
	src := t.TempDir()
	rock := filepath.Join(src, "摇滚")
	jazz := filepath.Join(src, "爵士")
	mustDir(t, rock)
	mustDir(t, jazz)
	a := filepath.Join(rock, "a.mp3")
	b := filepath.Join(jazz, "b.flac")
	mustWrite(t, a, []byte("a"))
	mustWrite(t, b, []byte("b"))
	mustWrite(t, filepath.Join(rock, "精选.m3u"), []byte("#EXTM3U\n"+a+"\n"))
	dest := t.TempDir()
	if err := ImportFolder(src, dest); err != nil {
		t.Fatal(err)
	}
	tree := LoadPlaylistTree(dest)
	if len(tree.Groups) < 2 {
		t.Fatalf("分组 = %+v", tree)
	}
	foundBest, foundRock := false, false
	var rockGroup PlaylistGroup
	for _, group := range tree.Groups {
		if group.Name == "摇滚" {
			rockGroup = group
			for _, list := range group.Playlists {
				if list.Name == "精选" && len(list.Tracks) == 1 && list.Tracks[0].Path == a {
					foundBest = true
				}
				if list.Name == "摇滚" && len(list.Tracks) == 1 {
					foundRock = true
				}
			}
		}
	}
	if !foundBest || !foundRock {
		t.Fatalf("导入结果 = %+v", rockGroup)
	}
	if err := CreatePlaylist(dest, "摇滚", "夜跑"); err != nil {
		t.Fatal(err)
	}
	if err := AddPlaylistTracks(dest, "摇滚", "夜跑", []string{a, b}); err != nil {
		t.Fatal(err)
	}
	if err := ReorderPlaylistTracks(dest, "摇滚", "夜跑", 0, 1); err != nil {
		t.Fatal(err)
	}
	list := findList(t, LoadPlaylistTree(dest), "摇滚", "夜跑")
	if len(list.Tracks) != 2 || list.Tracks[0].Path != b {
		t.Fatalf("排序 = %+v", list.Tracks)
	}
	if err := RenamePlaylist(dest, "摇滚", "夜跑", "通勤"); err != nil {
		t.Fatal(err)
	}
	renamed := findList(t, LoadPlaylistTree(dest), "摇滚", "通勤")
	if len(renamed.Tracks) != 2 {
		t.Fatal("重命名后曲目丢失")
	}
	out := t.TempDir()
	if err := ExportTree(dest, out, true); err != nil {
		t.Fatal(err)
	}
	exported := findList(t, LoadPlaylistTree(out), "摇滚", "通勤")
	if len(exported.Tracks) != 2 || exported.Tracks[0].Missing || exported.Tracks[1].Missing {
		t.Fatalf("导出后的曲目 = %+v", exported.Tracks)
	}
	raw, err := os.ReadFile(exported.File)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, a) || strings.Contains(text, b) {
		t.Fatalf("导出应改成相对路径，实际文件是：\n%s", text)
	}
}

func TestDailyIsLocalAndStable(t *testing.T) {
	day := time.Date(2026, 5, 2, 8, 0, 0, 0, time.Local)
	tracks := []Track{
		{Path: "/m/a.mp3", Title: "A", Artist: "甲", Album: "一", ModTime: day.Add(-time.Hour).Unix()},
		{Path: "/m/b.mp3", Title: "B", Artist: "甲", Album: "一", ModTime: day.Add(-2 * time.Hour).Unix()},
		{Path: "/m/c.mp3", Title: "C", Artist: "乙", Album: "二", ModTime: day.Add(-48 * time.Hour).Unix()},
		{Path: "/m/d.mp3", Title: "D", Artist: "丙", Album: "三", ModTime: day.Add(-72 * time.Hour).Unix()},
	}
	history := []PlayEvent{{Path: "/m/a.mp3", At: day.Add(-time.Hour).Unix()}}
	first := Daily(tracks, history, day, 3)
	second := Daily(tracks, history, day, 3)
	if len(first) != 3 || pathsOf(first) != pathsOf(second) {
		t.Fatalf("同一天应稳定: %+v %+v", first, second)
	}
	if len(Daily(nil, nil, day, 5)) != 0 {
		t.Fatal("空曲库")
	}
}

func TestMediaRangeAndPalette(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.mp3")
	body := bytes.Repeat([]byte("A"), 1000)
	mustWrite(t, file, body)
	lib := New()
	snap := lib.Refresh([]string{dir})
	if len(snap.Tracks) != 1 {
		t.Fatal(snap)
	}
	handler := NewHandler(lib)
	req := httptest.NewRequest(http.MethodGet, "/media/audio/"+snap.Tracks[0].ID, nil)
	req.Header.Set("Range", "bytes=0-9")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusPartialContent || rr.Body.String() != "AAAAAAAAAA" {
		t.Fatalf("range %d %q", rr.Code, rr.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, "/media/audio/../secret", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, bad)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("越权 %d", rr.Code)
	}
	colors := PaletteFromBytes(pngPixel, 2)
	if len(colors) == 0 || colors[0][0] != '#' {
		t.Fatalf("调色板 = %#v", colors)
	}
	digest := DigestFiles([]string{file})
	if digest.Files != 1 || len(digest.Formats) != 1 || digest.Formats[0].Name == "" {
		t.Fatalf("摘要 = %+v", digest)
	}
}

func TestGBKLyricFile(t *testing.T) {
	dir := t.TempDir()
	audio := filepath.Join(dir, "song.mp3")
	mustWrite(t, audio, []byte("mp3"))
	encoded, _, err := gbEncode("[00:01.00]你好\n")
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, "song.lrc"), encoded)
	ly := findSidecarLRC(audio)
	if !ly.Synced || len(ly.Lines) != 1 || ly.Lines[0].Text != "你好" {
		t.Fatalf("GBK 歌词 = %+v", ly)
	}
}

func TestReplaceFileWhileDestinationOpenFails(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "song.mp3")
	mustWrite(t, dest, []byte("old"))
	tmp := dest + ".tagtmp"
	mustWrite(t, tmp, []byte("new"))
	held, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := replaceFile(tmp, dest); err == nil {
		t.Fatal("目标文件仍打开时不应替换成功")
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "old" {
		t.Fatalf("打开期间不应改写目标，实际 %q", data)
	}
}

func TestOrganizeCannotEscapeRootOrUseReservedName(t *testing.T) {
	root := filepath.Join(t.TempDir(), "lib")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "escape.mp3")
	tag := encodeID3(4, []id3Frame{
		buildTextFrame(4, "TIT2", "歌"),
		buildTextFrame(4, "TPE1", `..\..\outside`),
	})
	mustWrite(t, outside, append(tag, []byte("audio")...))
	reserved := filepath.Join(t.TempDir(), "con.mp3")
	tag = encodeID3(4, []id3Frame{buildTextFrame(4, "TPE1", "CON"), buildTextFrame(4, "TIT2", "设备名")})
	mustWrite(t, reserved, append(tag, []byte("audio")...))

	plan := PlanOrganize([]string{outside, reserved}, root, "move", false)
	for _, item := range plan.Items {
		rel, err := filepath.Rel(root, item.Dest)
		if err != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("目标跑出曲库: %s rel=%s", item.Dest, rel)
		}
		if strings.EqualFold(filepath.Base(filepath.Dir(filepath.Dir(item.Dest))), "CON") {
			t.Fatalf("保留了 Windows 设备名: %s", item.Dest)
		}
	}
}

func TestM3UQuotesFullwidthAndCommas(t *testing.T) {
	dir := t.TempDir()
	body := "#EXTM3U\r\n#EXTINF:12,周杰伦 - 晴天,现场\r\n\"E：\\音乐\\晴天.mp3\"\r\n"
	mustWrite(t, filepath.Join(dir, "list.m3u"), []byte(body))
	list := readM3U(filepath.Join(dir, "list.m3u"), "list")
	if len(list.Tracks) != 1 {
		t.Fatal(list.Tracks)
	}
	if list.Tracks[0].Title != "晴天,现场" || list.Tracks[0].Artist != "周杰伦" {
		t.Fatalf("标题被最后一个逗号截断: %+v", list.Tracks[0])
	}
	if list.Tracks[0].Path != `E:\音乐\晴天.mp3` {
		t.Fatalf("路径没有规范化: %s", list.Tracks[0].Path)
	}
}

func TestImportDoesNotReplaceExistingM3U(t *testing.T) {
	src := t.TempDir()
	rock := filepath.Join(src, "摇滚")
	mustDir(t, rock)
	audio := filepath.Join(rock, "a.mp3")
	mustWrite(t, audio, []byte("a"))
	mustWrite(t, filepath.Join(rock, "摇滚.m3u"), []byte("#EXTM3U\n"+`E:\keep-me.mp3`+"\n"))
	dest := t.TempDir()
	if err := ImportFolder(src, dest); err != nil {
		t.Fatal(err)
	}
	kept := readM3U(filepath.Join(dest, "摇滚", "摇滚.m3u"), "摇滚")
	if len(kept.Tracks) != 1 || kept.Tracks[0].Path != `E:\keep-me.mp3` {
		t.Fatalf("原有歌单被覆盖: %+v", kept.Tracks)
	}
	loose := readM3U(filepath.Join(dest, "摇滚", "摇滚 曲目.m3u"), "曲目")
	if len(loose.Tracks) != 1 || loose.Tracks[0].Path != audio {
		t.Fatalf("散落音频没有单独成单: %+v", loose.Tracks)
	}
}

func TestPlaylistNamesStayUniqueAndEmptyRootDoesNothing(t *testing.T) {
	root := t.TempDir()
	if err := CreatePlaylist(root, "", "夜跑"); err != nil {
		t.Fatal(err)
	}
	if err := CreatePlaylist(root, "", "夜跑"); err == nil {
		t.Fatal("同名歌单不应再建一份")
	}
	work := t.TempDir()
	t.Chdir(work)
	if err := CreatePlaylist("", "", "x"); err == nil {
		t.Fatal("没有歌单目录时不应创建文件")
	}
	entries, _ := os.ReadDir(work)
	if len(entries) != 0 {
		t.Fatalf("工作目录被写入: %v", entries)
	}
}

func TestRetargetPlaylistAfterMove(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "a.mp3")
	dest := filepath.Join(t.TempDir(), "b.mp3")
	mustWrite(t, src, []byte("a"))
	if err := CreatePlaylist(root, "", "稍后"); err != nil {
		t.Fatal(err)
	}
	if err := AddPlaylistTracks(root, "", "稍后", []string{src}); err != nil {
		t.Fatal(err)
	}
	if err := RetargetPlaylists(root, map[string]string{src: dest}); err != nil {
		t.Fatal(err)
	}
	list := findList(t, LoadPlaylistTree(root), "未分组", "稍后")
	if len(list.Tracks) != 1 || list.Tracks[0].Path != dest {
		t.Fatalf("歌单仍指向旧路径: %+v", list.Tracks)
	}
}

func TestAttachedTrackSurvivesRescanAndQueueSkipsUnknown(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "inside.mp3"), []byte("in"))
	outside := filepath.Join(t.TempDir(), "outside.mp3")
	mustWrite(t, outside, []byte("out"))
	lib := New()
	snap := lib.Refresh([]string{root})
	if len(snap.Tracks) != 1 {
		t.Fatal(snap.Tracks)
	}
	extra, ok := lib.Attach(outside)
	if !ok {
		t.Fatal("外部文件应能加入播放")
	}
	again := lib.Refresh([]string{root})
	if len(again.Tracks) != 1 {
		t.Fatalf("外部文件不应出现在曲库列表: %+v", again.Tracks)
	}
	pb, ok := lib.Play(extra.ID, []string{extra.ID, "missing", snap.Tracks[0].ID})
	if !ok || pb.Track.ID != extra.ID || pb.Count != 2 {
		t.Fatalf("未知曲目不应留在队列: %+v %v", pb, ok)
	}
	next := lib.Next()
	if !next.Changed || next.Track.ID != snap.Tracks[0].ID {
		t.Fatalf("下一首应是曲库里的那首: %+v", next)
	}
}

func TestUnsortedSyncedLyricsAndCompressedID3(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sylt.mp3")
	body := []byte{3, 'z', 'h', 'o', 2, 1, 0}
	body = append(body, "后一句"...)
	body = append(body, 0)
	var late [4]byte
	binary.BigEndian.PutUint32(late[:], 4000)
	body = append(body, late[:]...)
	body = append(body, "先一句"...)
	body = append(body, 0)
	var early [4]byte
	binary.BigEndian.PutUint32(early[:], 1000)
	body = append(body, early[:]...)
	tag := encodeID3(4, []id3Frame{{id: "SYLT", data: body}})
	mustWrite(t, path, append(tag, []byte("audio")...))
	meta := ReadEmbedded(path)
	if !meta.Lyrics.Synced || meta.Lyrics.Lines[0].Text != "先一句" || meta.Lyrics.Lines[0].TimeMs != 1000 {
		t.Fatalf("同步歌词应按时间排序: %+v", meta.Lyrics.Lines)
	}

	compressed := filepath.Join(t.TempDir(), "keep.mp3")
	payload := []byte("KEEPME")
	frame := make([]byte, 10+len(payload))
	copy(frame, "TXXX")
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(payload)))
	frame[9] = 0x80
	copy(frame[10:], payload)
	header := make([]byte, 10)
	copy(header, "ID3")
	header[3] = 3
	n := len(frame)
	header[6] = byte(n >> 21)
	header[7] = byte(n >> 14)
	header[8] = byte(n >> 7)
	header[9] = byte(n)
	mustWrite(t, compressed, append(append(header, frame...), []byte("AUDIO")...))
	if _, err := FillMissingTags(compressed, TagFill{Title: "晴天"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(compressed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("KEEPME")) || !bytes.Contains(data, []byte("AUDIO")) {
		t.Fatal("补标签时损坏了压缩帧或音频")
	}
	if got := ReadEmbedded(compressed); got.Title != "晴天" {
		t.Fatalf("标题 = %s", got.Title)
	}
}

func gbEncode(text string) ([]byte, int, error) {
	out, n, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(text))
	if err == nil && utf8.Valid(out) {
		return nil, 0, os.ErrInvalid
	}
	return out, n, err
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func findList(t *testing.T, tree PlaylistTree, group, name string) Playlist {
	t.Helper()
	var walk func(PlaylistGroup) (Playlist, bool)
	walk = func(g PlaylistGroup) (Playlist, bool) {
		if g.Name == group || g.Path == group {
			for _, list := range g.Playlists {
				if list.Name == name {
					return list, true
				}
			}
		}
		for _, child := range g.Children {
			if list, ok := walk(child); ok {
				return list, true
			}
		}
		return Playlist{}, false
	}
	for _, groupNode := range tree.Groups {
		if list, ok := walk(groupNode); ok {
			return list
		}
	}
	t.Fatalf("没有找到歌单 %s/%s：%+v", group, name, tree)
	return Playlist{}
}

func pathsOf(tracks []Track) string {
	parts := make([]string, len(tracks))
	for i, track := range tracks {
		parts[i] = track.Path
	}
	return strings.Join(parts, "|")
}
