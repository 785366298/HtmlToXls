package core

import (
	"bytes"
	"compress/lzw"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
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
	perFile    = 2 << 20
	perBook    = 32 << 20
	perPixels  = 4_000_000
	bookPixels = 40_000_000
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

func (b *imageBudget) reservePixels(n int) bool {
	if n > perPixels || b.pixels+n > bookPixels {
		return false
	}
	b.pixels += n
	return true
}

func jpegConfig(data []byte) image.Config {
	var head jpegState
	// Read only the frame header until the pixel limits are checked.
	if head.check(data, true) == nil {
		return image.Config{}
	}
	return image.Config{Width: head.width, Height: head.height}
}

// Call only after reserving the dimensions from the JPEG frame header.
// The scan decoder also checks the exact EOI boundary and entropy padding.
func validJPEG(data []byte) bool {
	var info jpegState
	checked := info.check(data, false)
	if checked == nil {
		return false
	}
	_, err := jpeg.Decode(bytes.NewReader(checked))
	// Some valid component ratios cannot be rendered by the standard
	// library. The independent scan decoder has verified all their blocks.
	cause, unsupported := err.(jpeg.UnsupportedError)
	return err == nil || unsupported && (cause == "luma/chroma subsampling ratio" || cause == "number of components")
}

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
	isJPEG := kind == "image/jpeg" || kind == "image/jpg"
	var config image.Config
	rd := bytes.NewReader(data)
	switch kind {
	case "image/png":
		config, err = png.DecodeConfig(rd)
	case "image/gif":
		config, err = gif.DecodeConfig(rd)
	default:
		config = jpegConfig(data)
	}
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return skip(&r.Broken)
	}
	// Check limits before allocating decoder buffers. Hold the charges
	// locally until the entire image (including every thumbnail) is valid.
	budget := b.images
	budget.input += len(data)
	if !budget.reservePixels(config.Width * config.Height) {
		return skip(&r.Limit)
	}
	switch kind {
	case "image/png":
		var info pngInfo
		if !info.checkPNG(data) {
			return skip(&r.Broken)
		}
		for _, thumb := range info.thumbnails {
			cfg := jpegConfig(thumb)
			if cfg.Width == 0 {
				return skip(&r.Broken)
			}
			if !budget.reservePixels(cfg.Width * cfg.Height) {
				return skip(&r.Limit)
			}
			if !validJPEG(thumb) {
				return skip(&r.Broken)
			}
		}
		_, err = png.Decode(bytes.NewReader(data))
	case "image/gif":
		frame, status := checkGIF(data, &budget)
		switch status {
		case gifBroken:
			return skip(&r.Broken)
		case gifLimit:
			return skip(&r.Limit)
		case gifUnsupported:
			// A valid multi-frame GIF has already been decoded and checked.
			b.images = budget
			return skip(&r.Unsupported)
		}
		var im image.Image
		im, err = gif.Decode(bytes.NewReader(frame.data))
		if err == nil {
			var out bytes.Buffer
			bounds := image.Rect(0, 0, config.Width, config.Height)
			if im.Bounds() != bounds {
				canvas := image.NewNRGBA(bounds)
				if frame.background >= 0 {
					// The background always indexes the logical screen's palette,
					// even if the frame supplies its own local color table.
					bg := config.ColorModel.(color.Palette)[frame.background]
					draw.Draw(canvas, bounds, image.NewUniform(bg), image.Point{}, draw.Src)
				}
				draw.Draw(canvas, im.Bounds(), im, im.Bounds().Min, draw.Src)
				im = canvas
			}
			err = png.Encode(&out, im)
			data = out.Bytes()
		}
	default:
		if !validJPEG(data) {
			return skip(&r.Broken)
		}
	}
	if err != nil {
		return skip(&r.Broken)
	}
	b.images = budget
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

type gifFrame struct {
	data       []byte
	background int // -1 for transparency or no global color table
}

type gifStatus int

const (
	gifBroken gifStatus = iota
	gifSingle
	gifUnsupported
	gifLimit
)

// Validate every frame without retaining the decompressed animation.
// Reading through EOF checks for the end code and any trailing whole bytes.
func gifPixels(z *lzw.Reader, compressed []byte, size, colors, pixels int) bool {
	src := bytes.NewReader(compressed)
	z.Reset(src, lzw.LSB, size)
	defer z.Close()
	var buf [4096]byte
	for {
		n, err := z.Read(buf[:])
		pixels -= n
		if pixels < 0 {
			return false
		}
		for _, v := range buf[:n] {
			if int(v) >= colors {
				return false
			}
		}
		if err != nil {
			return err == io.EOF && pixels == 0 && src.Len() == 0
		}
	}
}

// A plain-text extension consumes its control block. Strip both before
// decoding the bitmap, so that control state cannot leak into the next image.
func checkGIF(d []byte, budget *imageBudget) (*gifFrame, gifStatus) {
	if len(d) < 14 {
		return nil, gifBroken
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
		return nil, gifBroken
	}
	out := bytes.Clone(d[:pos])
	background := -1
	var decoder lzw.Reader
	frames := 0
	hasText := false
	u := func(i int) int { return int(le.Uint16(d[i:])) }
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
			if pending >= 0 || pos != len(d) || frames == 0 && !hasText {
				return nil, gifBroken
			}
			if frames > 1 || hasText {
				return nil, gifUnsupported
			}
			return &gifFrame{append(out, 0x3b), background}, gifSingle
		case 0x21:
			if pos+2 > len(d) {
				return nil, gifBroken
			}
			label := d[pos]
			pos++
			switch label {
			case 0xf9:
				if pending >= 0 || pos+6 > len(d) || d[pos] != 4 || d[pos+5] != 0 || d[pos+1]&0xe0 != 0 || d[pos+1]>>2&7 > 3 {
					return nil, gifBroken
				}
				pending = start
				if d[pos+1]&1 != 0 {
					transparent = int(d[pos+4])
				}
				pos += 6
				continue
			case 0x01:
				if pos+13 > len(d) || d[pos] != 12 || int(d[pos+11]) >= global || int(d[pos+12]) >= global || transparent >= global {
					return nil, gifBroken
				}
				pending = -1
				transparent = -1
				if u(pos+5) == 0 || u(pos+7) == 0 || u(pos+1)+u(pos+5) > u(6) || u(pos+3)+u(pos+7) > u(8) || d[pos+9] == 0 || d[pos+10] == 0 {
					return nil, gifBroken
				}
				// Plain text paints glyphs that gif.Decode cannot preserve.
				// Keep validating all sub-blocks and later frames, so a
				// damaged GIF is still reported as broken.
				pos += 13
				hasText = hasText || pos < len(d) && d[pos] != 0
			case 0xff:
				if d[pos] != 11 {
					return nil, gifBroken
				}
			case 0xfe:
			default:
				return nil, gifBroken
			}
			if _, ok := subBlocks(false); !ok {
				return nil, gifBroken
			}
		case 0x2c:
			if pos+9 > len(d) {
				return nil, gifBroken
			}
			w, h := u(pos+4), u(pos+6)
			if w == 0 || h == 0 || w+u(pos) > u(6) || h+u(pos+2) > u(8) {
				return nil, gifBroken
			}
			colors := palette(d[pos+8])
			pos += 9 + colors*3
			if colors == 0 {
				colors = global
			}
			if colors == 0 || transparent >= colors || pos >= len(d) || d[pos] < 2 || d[pos] > 8 {
				return nil, gifBroken
			}
			size := int(d[pos])
			pos++
			compressed, ok := subBlocks(true)
			if !ok {
				return nil, gifBroken
			}
			frames++
			// The logical screen was charged before parsing the first frame.
			if frames > 1 {
				if budget.pixels+w*h > bookPixels {
					return nil, gifLimit
				}
				budget.pixels += w * h
			}
			if !gifPixels(&decoder, compressed, size, colors, w*h) {
				return nil, gifBroken
			}
			if frames == 1 {
				if global > 0 && transparent < 0 {
					background = int(d[11])
				}
				if pending >= 0 {
					out = append(out, d[pending:pending+8]...)
				}
				out = append(out, d[start:pos]...)
			}
			pending = -1
			transparent = -1
		default:
			return nil, gifBroken
		}
	}
	return nil, gifBroken
}
