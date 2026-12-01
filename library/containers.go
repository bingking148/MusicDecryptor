package library

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io"
	"strings"
)

func readFLAC(r io.Reader) Meta {
	var meta Meta
	magic := make([]byte, 4)
	if _, err := io.ReadFull(r, magic); err != nil || string(magic) != "fLaC" {
		return meta
	}
	meta.container = "FLAC"
	for i := 0; i < 64; i++ {
		var hdr [4]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return meta
		}
		last := hdr[0]&0x80 != 0
		kind := hdr[0] & 0x7f
		size := int(hdr[1])<<16 | int(hdr[2])<<8 | int(hdr[3])
		if size < 0 || size > 16<<20 {
			return meta
		}
		payload := make([]byte, size)
		if size > 0 {
			if _, err := io.ReadFull(r, payload); err != nil {
				return meta
			}
		}
		switch kind {
		case 0:
			applyStreamInfo(&meta, payload)
		case 4:
			applyVorbisComments(&meta, payload)
		case 6:
			applyPictureBlock(&meta, payload, "tag")
		}
		if last {
			break
		}
	}
	return meta
}

func applyStreamInfo(meta *Meta, payload []byte) {
	if len(payload) < 18 {
		return
	}
	bits := binary.BigEndian.Uint64(payload[10:18])
	rate := int((bits >> 44) & 0xFFFFF)
	bps := int((bits>>36)&0x1F) + 1
	samples := bits & 0xFFFFFFFFF
	if rate > 0 && samples > 0 {
		meta.Duration = float64(samples) / float64(rate)
		meta.SampleRate = rate
		meta.Bits = bps
		meta.Quality = qualityLabel(bps, rate)
	}
}

func qualityLabel(bits, rate int) string {
	if bits <= 0 || rate <= 0 {
		return ""
	}
	khz := float64(rate) / 1000
	text := strconvFormat(khz)
	if bits > 0 {
		return itoa(bits) + "-bit · " + text + " kHz"
	}
	return text + " kHz"
}

func strconvFormat(khz float64) string {
	if khz == float64(int(khz)) {
		return itoa(int(khz))
	}
	whole := int(khz)
	frac := int((khz-float64(whole))*10 + 0.5)
	if frac == 10 {
		whole++
		frac = 0
	}
	if frac == 0 {
		return itoa(whole)
	}
	return itoa(whole) + "." + itoa(frac)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

type flacBlock struct {
	kind byte
	data []byte
}

func readFLACBlocks(r io.ReadSeeker) (blocks []flacBlock, audioAt int64, ok bool) {
	magic := make([]byte, 4)
	if _, err := io.ReadFull(r, magic); err != nil || string(magic) != "fLaC" {
		return nil, 0, false
	}
	audioAt = 4
	for i := 0; i < 64; i++ {
		var hdr [4]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, 0, false
		}
		last := hdr[0]&0x80 != 0
		kind := hdr[0] & 0x7f
		size := int(hdr[1])<<16 | int(hdr[2])<<8 | int(hdr[3])
		if size < 0 || size > 16<<20 {
			return nil, 0, false
		}
		payload := make([]byte, size)
		if size > 0 {
			if _, err := io.ReadFull(r, payload); err != nil {
				return nil, 0, false
			}
		}
		blocks = append(blocks, flacBlock{kind: kind, data: payload})
		audioAt += 4 + int64(size)
		if last {
			return blocks, audioAt, true
		}
	}
	return blocks, audioAt, true
}

func writeFLACBlocks(blocks []flacBlock) []byte {
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	for i, block := range blocks {
		var hdr [4]byte
		hdr[0] = block.kind & 0x7f
		if i == len(blocks)-1 {
			hdr[0] |= 0x80
		}
		n := len(block.data)
		hdr[1] = byte(n >> 16)
		hdr[2] = byte(n >> 8)
		hdr[3] = byte(n)
		buf.Write(hdr[:])
		buf.Write(block.data)
	}
	return buf.Bytes()
}

func readVorbisList(b []byte) (vendor string, comments []string) {
	if len(b) < 8 {
		return "", nil
	}
	vlen := int(binary.LittleEndian.Uint32(b[:4]))
	if vlen < 0 || 4+vlen+4 > len(b) {
		return "", nil
	}
	vendor = string(b[4 : 4+vlen])
	rest := b[4+vlen:]
	count := int(binary.LittleEndian.Uint32(rest[:4]))
	rest = rest[4:]
	if count < 0 {
		return vendor, nil
	}
	if count > 512 {
		count = 512
	}
	for i := 0; i < count && len(rest) >= 4; i++ {
		n := int(binary.LittleEndian.Uint32(rest[:4]))
		rest = rest[4:]
		if n < 0 || n > len(rest) {
			break
		}
		comments = append(comments, string(rest[:n]))
		rest = rest[n:]
	}
	return vendor, comments
}

func buildVorbisComment(vendor string, comments []string) []byte {
	if vendor == "" {
		vendor = "musicdecryptor"
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(vendor)))
	buf.WriteString(vendor)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(comments)))
	for _, comment := range comments {
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(comment)))
		buf.WriteString(comment)
	}
	return buf.Bytes()
}

func applyVorbisComments(meta *Meta, payload []byte) {
	_, comments := readVorbisList(payload)
	applyCommentList(meta, comments)
}

func applyCommentList(meta *Meta, comments []string) {
	var artists []string
	var albumArtist string
	var lyricParts []string
	for _, comment := range comments {
		key, val, ok := strings.Cut(comment, "=")
		if !ok {
			continue
		}
		key = strings.ToUpper(strings.TrimSpace(key))
		val = cleanTag(val)
		switch key {
		case "TITLE":
			setTag(&meta.Title, &meta.TitleFrom, val)
		case "ARTIST":
			if val != "" {
				artists = append(artists, val)
			}
		case "ALBUMARTIST", "ALBUM ARTIST":
			if albumArtist == "" {
				albumArtist = val
			}
		case "ALBUM":
			setTag(&meta.Album, &meta.AlbumFrom, val)
		case "LYRICS", "UNSYNCEDLYRICS", "UNSYNCED LYRICS", "SYNCEDLYRICS", "SYNCED LYRICS":
			if val != "" {
				lyricParts = append(lyricParts, val)
			}
		case "METADATA_BLOCK_PICTURE":
			if raw := decodeBase64(val); len(raw) > 0 {
				applyPictureBlock(meta, raw, "tag")
			}
		case "COVERART":
			if raw := decodeBase64(val); len(raw) > 0 {
				setCover(meta, raw, "", 3, "tag")
			}
		}
	}
	if len(artists) > 0 && meta.Artist == "" {
		meta.Artist = strings.Join(artists, "、")
		meta.ArtistFrom = "tag"
	} else if meta.Artist == "" && albumArtist != "" {
		meta.Artist = albumArtist
		meta.ArtistFrom = "tag"
	}
	if ly := bestEmbedded(lyricParts); len(ly.Lines) > 0 {
		considerLyrics(meta, ly)
	}
}

func bestEmbedded(parts []string) Lyrics {
	var best Lyrics
	for _, part := range parts {
		ly := InterpretLyrics(part, "embedded")
		if betterLyrics(ly, best) {
			best = ly
		}
	}
	return best
}

func decodeBase64(value string) []byte {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if raw, err := base64.StdEncoding.DecodeString(value); err == nil {
		return raw
	}
	raw, err := base64.RawStdEncoding.DecodeString(value)
	if err != nil {
		return nil
	}
	return raw
}

func applyPictureBlock(meta *Meta, payload []byte, from string) {
	if len(payload) < 32 {
		return
	}
	typ := int(binary.BigEndian.Uint32(payload[:4]))
	mimeLen := int(binary.BigEndian.Uint32(payload[4:8]))
	if mimeLen < 0 || 8+mimeLen+4 > len(payload) {
		return
	}
	mime := string(payload[8 : 8+mimeLen])
	rest := payload[8+mimeLen:]
	descLen := int(binary.BigEndian.Uint32(rest[:4]))
	if descLen < 0 || 4+descLen+16 > len(rest) {
		return
	}
	rest = rest[4+descLen:]
	if len(rest) < 20 {
		return
	}
	dataLen := int(binary.BigEndian.Uint32(rest[16:20]))
	rest = rest[20:]
	if dataLen < 0 || dataLen > len(rest) {
		return
	}
	setCover(meta, rest[:dataLen], mime, typ, from)
}

func buildPictureBlock(mime string, data []byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(3))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(mime)))
	buf.WriteString(mime)
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.Write(data)
	return buf.Bytes()
}

func readOgg(r io.Reader) Meta {
	var meta Meta
	var pending []byte
	continued := false
	seen := 0
	for pages := 0; pages < 48 && seen < 4<<20; pages++ {
		page, err := readOggPage(r)
		if err != nil {
			break
		}
		seen += len(page.payload) + 27
		packets, rest, cont := splitOggPackets(page, pending, continued)
		pending = rest
		continued = cont
		for _, packet := range packets {
			if comments, ok := commentsFromPacket(packet); ok {
				meta.container = "OGG"
				applyCommentList(&meta, comments)
				return meta
			}
		}
	}
	meta.container = "OGG"
	return meta
}

type oggPage struct {
	continued bool
	segs      []byte
	payload   []byte
}

func readOggPage(r io.Reader) (oggPage, error) {
	hdr := make([]byte, 27)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return oggPage{}, err
	}
	if string(hdr[:4]) != "OggS" {
		return oggPage{}, io.ErrUnexpectedEOF
	}
	nseg := int(hdr[26])
	segs := make([]byte, nseg)
	if nseg > 0 {
		if _, err := io.ReadFull(r, segs); err != nil {
			return oggPage{}, err
		}
	}
	total := 0
	for _, seg := range segs {
		total += int(seg)
	}
	payload := make([]byte, total)
	if total > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return oggPage{}, err
		}
	}
	return oggPage{continued: hdr[5]&0x01 != 0, segs: segs, payload: payload}, nil
}

func splitOggPackets(page oggPage, pending []byte, continued bool) (packets [][]byte, rest []byte, cont bool) {
	offset := 0
	var current []byte
	if page.continued && continued {
		current = pending
	}
	for _, seg := range page.segs {
		n := int(seg)
		if offset+n > len(page.payload) {
			break
		}
		current = append(current, page.payload[offset:offset+n]...)
		offset += n
		if seg < 255 {
			packets = append(packets, current)
			current = nil
		}
	}
	return packets, current, current != nil
}

func commentsFromPacket(packet []byte) ([]string, bool) {
	switch {
	case len(packet) >= 7 && packet[0] == 3 && string(packet[1:7]) == "vorbis":
		_, comments := readVorbisList(packet[7:])
		return comments, true
	case len(packet) >= 8 && string(packet[:8]) == "OpusTags":
		_, comments := readVorbisList(packet[8:])
		return comments, true
	default:
		return nil, false
	}
}

func readWAV(r io.ReadSeeker) Meta {
	var meta Meta
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(r, hdr); err != nil || string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return meta
	}
	meta.container = "WAV"
	var rate, byteRate uint32
	var dataSize uint32
	for {
		var ch [8]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			break
		}
		id := string(ch[0:4])
		size := binary.LittleEndian.Uint32(ch[4:8])
		switch {
		case id == "fmt " && size >= 16 && size < 4096:
			buf := make([]byte, size)
			if _, err := io.ReadFull(r, buf); err != nil {
				return meta
			}
			rate = binary.LittleEndian.Uint32(buf[4:8])
			byteRate = binary.LittleEndian.Uint32(buf[8:12])
			if len(buf) >= 16 && binary.LittleEndian.Uint16(buf[0:2]) == 1 {
				meta.Bits = int(binary.LittleEndian.Uint16(buf[14:16]))
				meta.SampleRate = int(rate)
				meta.Quality = qualityLabel(meta.Bits, meta.SampleRate)
			}
		case id == "data":
			dataSize = size
			if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
				return meta
			}
		case id == "LIST" && size > 4 && size < 1<<20:
			buf := make([]byte, size)
			if _, err := io.ReadFull(r, buf); err != nil {
				return meta
			}
			if string(buf[:4]) == "INFO" {
				applyINFO(&meta, buf[4:])
			}
		default:
			if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
				return meta
			}
		}
		if size%2 == 1 {
			_, _ = r.Seek(1, io.SeekCurrent)
		}
	}
	if rate > 0 && byteRate > 0 && dataSize > 0 {
		meta.Duration = float64(dataSize) / float64(byteRate)
	}
	return meta
}

func applyINFO(meta *Meta, buf []byte) {
	for len(buf) >= 8 {
		id := string(buf[:4])
		size := int(binary.LittleEndian.Uint32(buf[4:8]))
		buf = buf[8:]
		if size < 0 || size > len(buf) {
			return
		}
		val := decodeLegacy(buf[:size])
		buf = buf[size:]
		if size%2 == 1 && len(buf) > 0 {
			buf = buf[1:]
		}
		switch id {
		case "INAM":
			setTag(&meta.Title, &meta.TitleFrom, val)
		case "IART":
			setTag(&meta.Artist, &meta.ArtistFrom, val)
		case "IPRD":
			setTag(&meta.Album, &meta.AlbumFrom, val)
		}
	}
}

func readMP4(r io.ReadSeeker, size int64) Meta {
	var meta Meta
	meta.container = "M4A"
	walkMP4(r, 0, size, 0, &meta)
	return meta
}

func walkMP4(r io.ReadSeeker, start, end int64, depth int, meta *Meta) {
	if depth > 8 || start < 0 || end-start < 8 {
		return
	}
	pos := start
	for pos+8 <= end {
		kind, header, atomEnd, ok := readAtom(r, pos, end)
		if !ok {
			return
		}
		payload := pos + header
		switch kind {
		case "mdat", "free", "skip", "wide", "stbl", "senc":
		case "mvhd":
			applyMVHD(r, payload, atomEnd, meta)
		case "meta":
			walkMP4(r, payload+4, atomEnd, depth+1, meta)
		case "ilst":
			parseIlst(r, payload, atomEnd, meta)
		default:
			if isMP4Container(kind) {
				walkMP4(r, payload, atomEnd, depth+1, meta)
			}
		}
		if atomEnd <= pos {
			return
		}
		pos = atomEnd
	}
}

func isMP4Container(kind string) bool {
	switch kind {
	case "moov", "trak", "mdia", "minf", "udta", "edts", "moof":
		return true
	default:
		return false
	}
}

func readAtom(r io.ReadSeeker, pos, end int64) (kind string, header, atomEnd int64, ok bool) {
	if pos+8 > end {
		return "", 0, 0, false
	}
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return "", 0, 0, false
	}
	var hdr [16]byte
	if _, err := io.ReadFull(r, hdr[:8]); err != nil {
		return "", 0, 0, false
	}
	size := int64(binary.BigEndian.Uint32(hdr[:4]))
	kind = string(hdr[4:8])
	header = 8
	switch size {
	case 1:
		if _, err := io.ReadFull(r, hdr[8:16]); err != nil {
			return "", 0, 0, false
		}
		size = int64(binary.BigEndian.Uint64(hdr[8:16]))
		header = 16
	case 0:
		size = end - pos
	}
	if size < header || pos+size > end {
		return "", 0, 0, false
	}
	return kind, header, pos + size, true
}

func applyMVHD(r io.ReadSeeker, start, end int64, meta *Meta) {
	n := end - start
	if n < 20 || n > 256 {
		return
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return
	}
	var scale, dur uint64
	if buf[0] == 1 && len(buf) >= 32 {
		scale = uint64(binary.BigEndian.Uint32(buf[20:24]))
		dur = binary.BigEndian.Uint64(buf[24:32])
	} else if len(buf) >= 20 {
		scale = uint64(binary.BigEndian.Uint32(buf[12:16]))
		dur = uint64(binary.BigEndian.Uint32(buf[16:20]))
	}
	if scale > 0 && dur > 0 && meta.Duration == 0 {
		meta.Duration = float64(dur) / float64(scale)
		meta.SampleRate = int(scale)
	}
}

func parseIlst(r io.ReadSeeker, start, end int64, meta *Meta) {
	pos := start
	for pos+8 <= end {
		kind, header, atomEnd, ok := readAtom(r, pos, end)
		if !ok {
			return
		}
		child := pos + header
		for child+8 <= atomEnd {
			ckind, cheader, cend, ok := readAtom(r, child, atomEnd)
			if !ok {
				break
			}
			if ckind == "data" {
				applyMP4Data(r, kind, child+cheader, cend, meta)
			}
			if cend <= child {
				break
			}
			child = cend
		}
		if atomEnd <= pos {
			return
		}
		pos = atomEnd
	}
}

func applyMP4Data(r io.ReadSeeker, parent string, start, end int64, meta *Meta) {
	n := end - start
	if n < 8 || n > 8<<20 {
		return
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil || len(buf) < 8 {
		return
	}
	value := buf[8:]
	switch parent {
	case "\xa9nam":
		setTag(&meta.Title, &meta.TitleFrom, cleanTag(string(value)))
	case "\xa9ART":
		setTag(&meta.Artist, &meta.ArtistFrom, cleanTag(string(value)))
	case "\xa9alb":
		setTag(&meta.Album, &meta.AlbumFrom, cleanTag(string(value)))
	case "\xa9lyr":
		considerLyrics(meta, InterpretLyrics(cleanTag(string(value)), "embedded"))
	case "covr":
		setCover(meta, value, "", 3, "tag")
	}
}
