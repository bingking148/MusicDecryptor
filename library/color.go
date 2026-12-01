package library

import (
	"bytes"
	"image"
	"image/jpeg"
	_ "image/png"
	"sort"
)

// PaletteFromBytes 从封面里取少量主要颜色，供播放器轻微染色。
func PaletteFromBytes(data []byte, n int) []string {
	if n <= 0 {
		n = 3
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return paletteOf(img, n)
}

func paletteOf(img image.Image, n int) []string {
	bounds := img.Bounds()
	if bounds.Empty() {
		return nil
	}
	const step = 16
	counts := map[[3]int]int{}
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 2 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 2 {
			r, g, b, a := img.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			key := [3]int{int(r>>8) / step * step, int(g>>8) / step * step, int(b>>8) / step * step}
			if key[0] > 245 && key[1] > 245 && key[2] > 245 {
				continue
			}
			if key[0] < 8 && key[1] < 8 && key[2] < 8 {
				continue
			}
			counts[key]++
		}
	}
	type pair struct {
		key   [3]int
		count int
	}
	list := make([]pair, 0, len(counts))
	for key, count := range counts {
		list = append(list, pair{key, count})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].count > list[j].count })
	var out []string
	for _, item := range list {
		hex := rgbHex(item.key[0], item.key[1], item.key[2])
		if tooClose(hex, out) {
			continue
		}
		out = append(out, hex)
		if len(out) >= n {
			break
		}
	}
	return out
}

func rgbHex(r, g, b int) string {
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return v
	}
	return "#" + hexByte(clamp(r)) + hexByte(clamp(g)) + hexByte(clamp(b))
}

func hexByte(v int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>4], digits[v&0x0f]})
}

func tooClose(hex string, existing []string) bool {
	r, g, b, ok := parseHex(hex)
	if !ok {
		return true
	}
	for _, other := range existing {
		or, og, ob, ok := parseHex(other)
		if !ok {
			continue
		}
		dr, dg, db := r-or, g-og, b-ob
		if dr*dr+dg*dg+db*db < 40*40 {
			return true
		}
	}
	return false
}

func parseHex(hex string) (int, int, int, bool) {
	if len(hex) != 7 || hex[0] != '#' {
		return 0, 0, 0, false
	}
	val := 0
	for _, c := range hex[1:] {
		val <<= 4
		switch {
		case c >= '0' && c <= '9':
			val += int(c - '0')
		case c >= 'a' && c <= 'f':
			val += int(c-'a') + 10
		default:
			return 0, 0, 0, false
		}
	}
	return val >> 16, (val >> 8) & 0xff, val & 0xff, true
}

func thumbJPEG(data []byte) []byte {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w < 1 || h < 1 {
		return nil
	}
	const maxEdge = 96
	if w > maxEdge || h > maxEdge {
		if w >= h {
			h = max(1, h*maxEdge/w)
			w = maxEdge
		} else {
			w = max(1, w*maxEdge/h)
			h = maxEdge
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := bounds.Min.Y + y*bounds.Dy()/h
		for x := 0; x < w; x++ {
			sx := bounds.Min.X + x*bounds.Dx()/w
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 70}); err != nil {
		return nil
	}
	return buf.Bytes()
}
