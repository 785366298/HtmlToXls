package core

import (
	"bytes"
	"compress/lzw"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
)

var le = binary.LittleEndian
var be = binary.BigEndian

const (
	perFile   = 2 << 20
	perBook   = 32 << 20
	perPixels = 4_000_000
)

type media struct {
	data           []byte
	uid            [16]byte
	id, w, h, refs int
	jpeg           bool
}
type picture struct {
	*media
	alt string
}
type imageBudget struct{ input, stored, pixels int }

func (b *Book) image(s *Sheet, c *Cell, src, alt string) string {
	r := &b.Report
	skip := func(reason *int) string {
		(*reason)++
		if alt == "" {
			return "[图片]"
		}
		return "[图片: " + alt + "]"
	}
	src = strings.TrimSpace(src)
	if src == "" {
		return skip(&r.Missing)
	}
	if !prefix(src, "data:") {
		return skip(&r.External)
	}
	hdr, body, ok := strings.Cut(src[5:], ",")
	if !ok {
		return skip(&r.Broken)
	}
	kind, params, _ := strings.Cut(strings.ToLower(hdr), ";")
	if !(params == "base64" || strings.HasSuffix(params, ";base64")) {
		return skip(&r.Unsupported)
	}
	switch kind {
	case "image/png", "image/gif", "image/jpeg", "image/jpg":
	default:
		return skip(&r.Unsupported)
	}
	if len(c.images) >= 8 || s.count >= 500 || r.Embedded >= 1000 {
		return skip(&r.Limit)
	}
	if strings.ContainsAny(body, spaces) {
		body = strings.Join(strings.Fields(body), "")
	}
	if len(body) > base64.StdEncoding.EncodedLen(perFile) {
		return skip(&r.Limit)
	}
	data, err := base64.StdEncoding.DecodeString(body)
	if err != nil || len(data) == 0 {
		return skip(&r.Broken)
	}
	if len(data) > perFile || b.images.input+len(data) > perBook {
		return skip(&r.Limit)
	}
	b.images.input += len(data)
	isJPEG := kind == "image/jpeg" || kind == "image/jpg"
	var config image.Config
	rd := bytes.NewReader(data)
	switch kind {
	case "image/png":
		config, err = png.DecodeConfig(rd)
	case "image/gif":
		config, err = gif.DecodeConfig(rd)
	default:
		var head jpegState
		if head.check(data, true) == nil {
			return skip(&r.Broken)
		}
		config.Width, config.Height = head.width, head.height
	}
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return skip(&r.Broken)
	}
	pixels := config.Width * config.Height
	if pixels > perPixels || b.images.pixels+pixels > 40_000_000 {
		return skip(&r.Limit)
	}
	b.images.pixels += pixels
	switch kind {
	case "image/png":
		if !checkPNG(data) {
			return skip(&r.Broken)
		}
		_, err = png.Decode(bytes.NewReader(data))
	case "image/gif":
		filtered, frames := checkGIF(data)
		if frames < 1 {
			return skip(&r.Broken)
		}
		if frames > 1 {
			return skip(&r.Unsupported)
		}
		var im image.Image
		im, err = gif.Decode(bytes.NewReader(filtered))
		if err == nil {
			var out bytes.Buffer
			bounds := image.Rect(0, 0, config.Width, config.Height)
			if im.Bounds() != bounds {
				canvas := image.NewNRGBA(bounds)
				draw.Draw(canvas, im.Bounds(), im, im.Bounds().Min, draw.Src)
				im = canvas
			}
			err = png.Encode(&out, im)
			data = out.Bytes()
		}
	default:
		var info jpegState
		checked := info.check(data, false)
		if checked == nil {
			return skip(&r.Broken)
		}
		_, err = jpeg.Decode(bytes.NewReader(checked))
		// Some valid component ratios cannot be rendered by the standard
		// library. The independent scan decoder has verified all their blocks.
		if cause, ok := err.(jpeg.UnsupportedError); ok && (cause == "luma/chroma subsampling ratio" || cause == "number of components") {
			err = nil
		}
	}
	if err != nil {
		return skip(&r.Broken)
	}
	if len(data) > perFile {
		return skip(&r.Limit)
	}
	uid := md5.Sum(data) // OfficeArt BLIP identifier; confirm exact byte equality below.
	var item *media
	for _, m := range b.media {
		if uid == m.uid && bytes.Equal(data, m.data) {
			item = m
			break
		}
	}
	if item == nil {
		if b.images.stored+len(data) > perBook {
			return skip(&r.Limit)
		}
		b.images.stored += len(data)
		item = &media{data: data, uid: uid, id: len(b.media) + 1, w: config.Width, h: config.Height, jpeg: isJPEG}
		b.media = append(b.media, item)
	}
	item.refs++
	s.count++
	r.Embedded++
	c.images = append(c.images, picture{item, alt})
	return ""
}

// A plain-text extension consumes its control block. Strip both before
// decoding the bitmap, so that control state cannot leak into the next image.
func checkGIF(d []byte) ([]byte, int) {
	if len(d) < 14 {
		return nil, 0
	}
	palette := func(flag byte) int {
		if flag&128 == 0 {
			return 0
		}
		return 2 << int(flag&7)
	}
	global := palette(d[10])
	pos := 13 + global*3
	if pos >= len(d) || global != 0 && int(d[11]) >= global {
		return nil, 0
	}
	out := bytes.Clone(d[:pos])
	frames := 0
	pending := -1
	transparent := -1
	subBlocks := func(collect bool) ([]byte, bool) {
		var b []byte
		for pos < len(d) {
			n := int(d[pos])
			pos++
			if n == 0 {
				return b, true
			}
			if n > len(d)-pos {
				return nil, false
			}
			if collect {
				b = append(b, d[pos:pos+n]...)
			}
			pos += n
		}
		return nil, false
	}
	for pos < len(d) {
		start := pos
		pos++
		switch d[start] {
		case 0x3b:
			if pending >= 0 || pos != len(d) {
				return nil, 0
			}
			return append(out, 0x3b), frames
		case 0x21:
			if pos+2 > len(d) {
				return nil, 0
			}
			label := d[pos]
			pos++
			switch label {
			case 0xf9:
				if pending >= 0 || pos+6 > len(d) || d[pos] != 4 || d[pos+5] != 0 || d[pos+1]&0xe0 != 0 || d[pos+1]>>2&7 > 3 {
					return nil, 0
				}
				pending = start
				if d[pos+1]&1 != 0 {
					transparent = int(d[pos+4])
				}
				pos += 6
				continue
			case 0x01:
				if pos+13 > len(d) || d[pos] != 12 || int(d[pos+11]) >= global || int(d[pos+12]) >= global || transparent >= global {
					return nil, 0
				}
				pending = -1
				transparent = -1
			case 0xff:
				if d[pos] != 11 {
					return nil, 0
				}
			case 0xfe:
			default:
				return nil, 0
			}
			if _, ok := subBlocks(false); !ok {
				return nil, 0
			}
		case 0x2c:
			if pos+9 > len(d) {
				return nil, 0
			}
			u := func(i int) int { return int(le.Uint16(d[i:])) }
			w, h := u(pos+4), u(pos+6)
			if w == 0 || h == 0 || w+u(pos) > u(6) || h+u(pos+2) > u(8) {
				return nil, 0
			}
			colors := palette(d[pos+8])
			pos += 9 + colors*3
			if colors == 0 {
				colors = global
			}
			if colors == 0 || transparent >= colors || pos >= len(d) || d[pos] < 2 || d[pos] > 8 {
				return nil, 0
			}
			size := int(d[pos])
			pos++
			compressed, ok := subBlocks(true)
			if !ok {
				return nil, 0
			}
			frames++
			if frames == 1 {
				rd := bytes.NewReader(compressed)
				zr := lzw.NewReader(rd, lzw.LSB, size)
				count, e := io.Copy(io.Discard, io.LimitReader(zr, int64(w*h)+1))
				zr.Close()
				if e != nil || count != int64(w*h) || rd.Len() != 0 {
					return nil, 0
				}
				if pending >= 0 {
					out = append(out, d[pending:pending+8]...)
				}
				out = append(out, d[start:pos]...)
			}
			pending = -1
			transparent = -1
		default:
			return nil, 0
		}
	}
	return nil, 0
}
