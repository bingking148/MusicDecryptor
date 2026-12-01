package library

import (
	"bytes"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func cleanTag(value string) string {
	value = strings.ReplaceAll(value, "\x00", "")
	return strings.TrimSpace(value)
}

func decodeLegacy(data []byte) string {
	data = bytes.Trim(data, "\x00")
	data = bytes.TrimRight(data, " ")
	if len(data) == 0 {
		return ""
	}
	if utf8.Valid(data) {
		return cleanTag(string(data))
	}
	decoded, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), data)
	if err == nil && utf8.Valid(decoded) && !bytes.Contains(decoded, []byte{0xEF, 0xBF, 0xBD}) {
		return cleanTag(string(decoded))
	}
	runes := make([]rune, len(data))
	for i, b := range data {
		runes[i] = rune(b)
	}
	return cleanTag(string(runes))
}

func decodeID3(enc byte, data []byte) string {
	switch enc {
	case 0:
		return decodeLegacy(data)
	case 1:
		return cleanTag(decodeUTF16BOM(data))
	case 2:
		return cleanTag(utf16BE(data))
	case 3:
		if utf8.Valid(data) {
			return cleanTag(string(data))
		}
		return decodeLegacy(data)
	default:
		return decodeLegacy(data)
	}
}

func splitTerm(enc byte, data []byte) (value, rest []byte) {
	switch enc {
	case 1, 2:
		for i := 0; i+1 < len(data); i += 2 {
			if data[i] == 0 && data[i+1] == 0 {
				return data[:i], data[i+2:]
			}
		}
		return data, nil
	default:
		if i := bytes.IndexByte(data, 0); i >= 0 {
			return data[:i], data[i+1:]
		}
		return data, nil
	}
}

func decodeUTF16BOM(data []byte) string {
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		return utf16BE(data[2:])
	}
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		return utf16LE(data[2:])
	}
	return utf16LE(data)
}

func encodeUTF16LE(text string) []byte {
	units := utf16.Encode([]rune(text))
	out := make([]byte, len(units)*2)
	for i, unit := range units {
		out[i*2] = byte(unit)
		out[i*2+1] = byte(unit >> 8)
	}
	return out
}

func utf16LE(data []byte) string {
	if len(data)%2 == 1 {
		data = data[:len(data)-1]
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = uint16(data[i*2]) | uint16(data[i*2+1])<<8
	}
	return string(utf16.Decode(units))
}

func utf16BE(data []byte) string {
	if len(data)%2 == 1 {
		data = data[:len(data)-1]
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = uint16(data[i*2])<<8 | uint16(data[i*2+1])
	}
	return string(utf16.Decode(units))
}

func syncsafe(b []byte) int {
	if len(b) < 4 {
		return 0
	}
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

func deunsync(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		out = append(out, data[i])
		if data[i] == 0xFF && i+1 < len(data) && data[i+1] == 0x00 {
			i++
		}
	}
	return out
}
