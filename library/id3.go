package library

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type id3Frame struct {
	id   string
	data []byte
	raw  []byte
}

func readID3(r io.ReadSeeker) (Meta, bool) {
	var meta Meta
	header := make([]byte, 10)
	if _, err := io.ReadFull(r, header); err != nil || string(header[:3]) != "ID3" {
		fillID3v1(r, &meta)
		return meta, false
	}
	ver := header[3]
	if ver < 2 || ver > 4 {
		fillID3v1(r, &meta)
		return meta, false
	}
	size := syncsafe(header[6:10])
	if size <= 0 || size > 32<<20 {
		fillID3v1(r, &meta)
		return meta, true
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		fillID3v1(r, &meta)
		return meta, true
	}
	if header[5]&0x80 != 0 {
		buf = deunsync(buf)
	}
	offset := 0
	if header[5]&0x40 != 0 && len(buf) >= 4 {
		ext := int(binary.BigEndian.Uint32(buf[:4]))
		if ver >= 4 {
			ext = syncsafe(buf[:4])
		}
		if ext < 4 || ext > len(buf) {
			ext = len(buf)
		}
		offset = ext
	}
	if ver == 2 {
		parseID3v22(buf[offset:], &meta)
	} else {
		parseID3Frames(buf[offset:], ver, &meta)
	}
	fillID3v1(r, &meta)
	meta.container = "MP3"
	return meta, true
}

func parseID3Frames(buf []byte, ver byte, meta *Meta) {
	i := 0
	frames := 0
	for i+10 <= len(buf) && frames < 4000 {
		id := string(buf[i : i+4])
		if id == "\x00\x00\x00\x00" || !validFrameID(id) {
			return
		}
		size := int(binary.BigEndian.Uint32(buf[i+4 : i+8]))
		if ver >= 4 {
			size = syncsafe(buf[i+4 : i+8])
		}
		flags2 := buf[i+9]
		i += 10
		if size < 0 || i+size > len(buf) {
			return
		}
		data := buf[i : i+size]
		i += size
		frames++
		if ver >= 4 {
			if flags2&0x08 != 0 || flags2&0x04 != 0 {
				continue
			}
			if flags2&0x40 != 0 && len(data) > 0 {
				data = data[1:]
			}
			if flags2&0x01 != 0 && len(data) >= 4 {
				data = data[4:]
			}
			if flags2&0x02 != 0 {
				data = deunsync(data)
			}
		} else if flags2&0x80 != 0 || flags2&0x40 != 0 {
			continue
		} else if flags2&0x20 != 0 && len(data) > 0 {
			data = data[1:]
		}
		applyID3Frame(id, data, meta)
	}
}

func parseID3v22(buf []byte, meta *Meta) {
	i := 0
	for i+6 <= len(buf) {
		id := string(buf[i : i+3])
		if id == "\x00\x00\x00" || !validFrameID(id+"0") && !validShortID(id) {
			return
		}
		size := int(buf[i+3])<<16 | int(buf[i+4])<<8 | int(buf[i+5])
		i += 6
		if size < 0 || i+size > len(buf) {
			return
		}
		data := buf[i : i+size]
		i += size
		switch id {
		case "TT2":
			setTag(&meta.Title, &meta.TitleFrom, decodeFrameText(data))
		case "TP1":
			setTag(&meta.Artist, &meta.ArtistFrom, decodeFrameText(data))
		case "TAL":
			setTag(&meta.Album, &meta.AlbumFrom, decodeFrameText(data))
		case "PIC":
			applyV22Pic(data, meta)
		case "ULT":
			applyUSLT(data, meta)
		}
	}
}

func validShortID(id string) bool {
	if len(id) != 3 {
		return false
	}
	for _, c := range id {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func validFrameID(id string) bool {
	if len(id) != 4 {
		return false
	}
	for _, c := range id {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func applyID3Frame(id string, data []byte, meta *Meta) {
	switch id {
	case "TIT2":
		setTag(&meta.Title, &meta.TitleFrom, decodeFrameText(data))
	case "TPE1":
		setTag(&meta.Artist, &meta.ArtistFrom, decodeFrameText(data))
	case "TALB":
		setTag(&meta.Album, &meta.AlbumFrom, decodeFrameText(data))
	case "APIC":
		applyAPIC(data, meta)
	case "USLT":
		applyUSLT(data, meta)
	case "SYLT":
		applySYLT(data, meta)
	}
}

func decodeFrameText(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	value, _ := splitTerm(data[0], data[1:])
	return decodeID3(data[0], value)
}

func applyAPIC(data []byte, meta *Meta) {
	if len(data) < 4 {
		return
	}
	enc := data[0]
	mime, rest := splitTerm(0, data[1:])
	if len(rest) < 2 {
		return
	}
	picType := int(rest[0])
	_, img := splitTerm(enc, rest[1:])
	setCover(meta, img, string(mime), picType, "tag")
}

func applyV22Pic(data []byte, meta *Meta) {
	if len(data) < 6 {
		return
	}
	enc := data[0]
	format := string(data[1:4])
	picType := int(data[4])
	_, img := splitTerm(enc, data[5:])
	mime := "image/jpeg"
	if strings.EqualFold(format, "PNG") {
		mime = "image/png"
	}
	setCover(meta, img, mime, picType, "tag")
}

func applyUSLT(data []byte, meta *Meta) {
	if len(data) < 5 {
		return
	}
	_, textb := splitTerm(data[0], data[4:])
	text := decodeID3(data[0], textb)
	considerLyrics(meta, InterpretLyrics(text, "embedded"))
}

func applySYLT(data []byte, meta *Meta) {
	if len(data) < 6 {
		return
	}
	enc := data[0]
	format := data[4]
	_, rest := splitTerm(enc, data[6:])
	var lines []LyricLine
	for len(rest) > 0 {
		textb, next := splitTerm(enc, rest)
		if len(next) < 4 {
			break
		}
		ms := int(binary.BigEndian.Uint32(next[:4]))
		rest = next[4:]
		text := strings.TrimSpace(decodeID3(enc, textb))
		if text == "" {
			continue
		}
		if format == 2 {
			lines = append(lines, LyricLine{TimeMs: ms, Text: text})
		} else {
			lines = append(lines, LyricLine{TimeMs: -1, Text: text})
		}
	}
	if len(lines) == 0 {
		return
	}
	synced := format == 2
	if synced {
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].TimeMs < lines[j].TimeMs })
	}
	considerLyrics(meta, Lyrics{Synced: synced, Source: "embedded", Lines: lines})
}

func fillID3v1(r io.ReadSeeker, meta *Meta) {
	if meta.Title != "" && meta.Artist != "" && meta.Album != "" {
		return
	}
	end, err := r.Seek(0, io.SeekEnd)
	if err != nil || end < 128 {
		return
	}
	if _, err := r.Seek(-128, io.SeekEnd); err != nil {
		return
	}
	buf := make([]byte, 128)
	if _, err := io.ReadFull(r, buf); err != nil || string(buf[:3]) != "TAG" {
		return
	}
	if meta.Title == "" {
		setTag(&meta.Title, &meta.TitleFrom, decodeLegacy(buf[3:33]))
	}
	if meta.Artist == "" {
		setTag(&meta.Artist, &meta.ArtistFrom, decodeLegacy(buf[33:63]))
	}
	if meta.Album == "" {
		setTag(&meta.Album, &meta.AlbumFrom, decodeLegacy(buf[63:93]))
	}
}

func loadID3Frames(path string) (ver byte, frames []id3Frame, audioAt int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, nil, 0, err
	}
	defer f.Close()
	header := make([]byte, 10)
	if _, err := io.ReadFull(f, header); err != nil || string(header[:3]) != "ID3" || header[3] == 2 {
		return 4, nil, 0, nil
	}
	ver = header[3]
	if ver != 3 && ver != 4 {
		return 4, nil, 0, nil
	}
	size := syncsafe(header[6:10])
	buf := make([]byte, size)
	if _, err := io.ReadFull(f, buf); err != nil {
		return ver, nil, 10, err
	}
	if header[5]&0x80 != 0 {
		buf = deunsync(buf)
	}
	offset := 0
	if header[5]&0x40 != 0 && len(buf) >= 4 {
		ext := int(binary.BigEndian.Uint32(buf[:4]))
		if ver == 4 {
			ext = syncsafe(buf[:4])
		}
		if ext >= 4 && ext <= len(buf) {
			offset = ext
		}
	}
	i := offset
	for i+10 <= len(buf) {
		id := string(buf[i : i+4])
		if id == "\x00\x00\x00\x00" || !validFrameID(id) {
			break
		}
		n := int(binary.BigEndian.Uint32(buf[i+4 : i+8]))
		if ver == 4 {
			n = syncsafe(buf[i+4 : i+8])
		}
		flags2 := buf[i+9]
		start := i
		i += 10
		if n < 0 || i+n > len(buf) {
			break
		}
		raw := append([]byte(nil), buf[start:i+n]...)
		data := append([]byte(nil), buf[i:i+n]...)
		i += n
		compressed := false
		if ver >= 4 {
			compressed = flags2&0x08 != 0 || flags2&0x04 != 0
		} else {
			compressed = flags2&0x80 != 0 || flags2&0x40 != 0
		}
		if compressed {
			frames = append(frames, id3Frame{id: id, raw: raw})
			continue
		}
		if ver >= 4 {
			if flags2&0x40 != 0 && len(data) > 0 {
				data = data[1:]
			}
			if flags2&0x01 != 0 && len(data) >= 4 {
				data = data[4:]
			}
			if flags2&0x02 != 0 {
				data = deunsync(data)
			}
		} else if flags2&0x20 != 0 && len(data) > 0 {
			data = data[1:]
		}
		frames = append(frames, id3Frame{id: id, data: data})
	}
	return ver, frames, int64(10 + size), nil
}

func frameText(frame id3Frame) string {
	if len(frame.raw) > 0 || (frame.id != "TIT2" && frame.id != "TPE1" && frame.id != "TALB") {
		return ""
	}
	return decodeFrameText(frame.data)
}

func hasFrameText(frames []id3Frame, id string) bool {
	for _, frame := range frames {
		if frame.id == id && strings.TrimSpace(frameText(frame)) != "" {
			return true
		}
	}
	return false
}

func hasAPIC(frames []id3Frame) bool {
	for _, frame := range frames {
		if frame.id == "APIC" && len(frame.raw) == 0 && len(frame.data) > 32 {
			return true
		}
	}
	return false
}

func buildTextFrame(ver byte, id, text string) id3Frame {
	if ver >= 4 {
		return id3Frame{id: id, data: append([]byte{3}, text...)}
	}
	body := append([]byte{1, 0xFF, 0xFE}, encodeUTF16LE(text)...)
	body = append(body, 0, 0)
	return id3Frame{id: id, data: body}
}

func buildAPICFrame(data, mime string) id3Frame {
	body := []byte{0}
	body = append(body, mime...)
	body = append(body, 0, 3, 0)
	body = append(body, data...)
	return id3Frame{id: "APIC", data: body}
}

func encodeID3(ver byte, frames []id3Frame) []byte {
	if ver != 3 {
		ver = 4
	}
	var body []byte
	for _, frame := range frames {
		if len(frame.raw) > 0 {
			body = append(body, frame.raw...)
			continue
		}
		var size []byte
		if ver == 4 {
			size = putSyncsafe(len(frame.data))
		} else {
			size = []byte{byte(len(frame.data) >> 24), byte(len(frame.data) >> 16), byte(len(frame.data) >> 8), byte(len(frame.data))}
		}
		body = append(body, frame.id...)
		body = append(body, size...)
		body = append(body, 0, 0)
		body = append(body, frame.data...)
	}
	header := []byte{'I', 'D', '3', ver, 0, 0}
	header = append(header, putSyncsafe(len(body))...)
	return append(header, body...)
}

func putSyncsafe(n int) []byte {
	return []byte{byte(n>>21) & 0x7f, byte(n>>14) & 0x7f, byte(n>>7) & 0x7f, byte(n) & 0x7f}
}

func rewriteID3(path string, frames []id3Frame, ver byte, audioAt int64) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	if _, err := src.Seek(audioAt, io.SeekStart); err != nil {
		return err
	}
	tmp := path + ".tagtmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	tag := encodeID3(ver, frames)
	_, err = out.Write(tag)
	if err == nil {
		_, err = io.Copy(out, src)
	}
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	// Windows 不能改名一个仍被打开的文件。必须先关掉读句柄，再替换目标。
	if err := src.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := replaceFile(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func replaceFile(tmp, dest string) error {
	if err := destinationStillOpen(dest); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err == nil {
		return nil
	}
	bak := dest + ".bak"
	_ = os.Remove(bak)
	if err := os.Rename(dest, bak); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Rename(bak, dest)
		return err
	}
	return os.Remove(bak)
}

// destinationStillOpen 在 Linux 上挡住「文件还开着就替换」的写法。
// Windows 会直接拒绝改名；Linux 的 rename 会成功，所以这里单独检查本进程的文件描述符。
func destinationStillOpen(path string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return nil
	}
	for _, fd := range fds {
		link, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name()))
		if err != nil {
			continue
		}
		if link == path || link == abs {
			return fmt.Errorf("替换文件前目标仍被本进程打开: %s", path)
		}
	}
	return nil
}

func id3BytesHas(data []byte) bool {
	return bytes.HasPrefix(data, []byte("ID3"))
}
