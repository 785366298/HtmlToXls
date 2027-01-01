package core

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"io"
	"math/big"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

func inflate(d []byte, limit int) ([]byte, bool) {
	src := bytes.NewReader(d)
	z, e := zlib.NewReader(src)
	if e != nil {
		return nil, false
	}
	out, e := io.ReadAll(io.LimitReader(z, int64(limit)+1))
	z.Close()
	return out, e == nil && src.Len() == 0 && len(out) <= limit
}
func keyword(d []byte) (string, []byte, bool) {
	k, rest, ok := bytes.Cut(d, []byte{0})
	if !ok || len(k) == 0 || len(k) > 79 || k[0] == 32 || k[len(k)-1] == 32 || bytes.Contains(k, []byte("  ")) {
		return "", nil, false
	}
	for _, v := range k {
		if v < 32 || v >= 127 && v < 161 {
			return "", nil, false
		}
	}
	return string(k), rest, true
}

func exifDate(d []byte) bool {
	const layout = "2006:01:02 15:04:05"
	if len(d) != len(layout)+1 || d[len(layout)] != 0 {
		return false
	}
	// Exif permits blank dates with or without the colon separators.
	value := string(d[:len(layout)])
	if value == "    :  :     :  :  " || value == "                   " {
		return true
	}
	_, err := time.Parse(layout, value)
	return err == nil
}

// The directory reader checks the terminating NUL for every ASCII field.
func exifOffsetOK(s string) bool {
	if s == "   :  " || s == "      " {
		return true
	}
	if len(s) != 6 || (s[0] != '+' && s[0] != '-') || s[3] != ':' {
		return false
	}
	for _, i := range [...]int{1, 2, 4, 5} {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s[1:3] <= "23" && s[4:] <= "59"
}

func exifSubsecondOK(d []byte) bool {
	// Unused precision is padded with spaces, including all spaces
	// when the fraction is unknown.
	if len(d) == 0 {
		return false
	}
	for _, b := range bytes.TrimRight(d, " ") {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

func exifCommentOK(d []byte) bool {
	if len(d) < 8 {
		return false
	}
	switch string(d[:8]) {
	case "ASCII\x00\x00\x00", "JIS\x00\x00\x00\x00\x00", "UNICODE\x00", "\x00\x00\x00\x00\x00\x00\x00\x00":
		return true
	}
	return false
}

// StripOffsets and StripByteCounts can independently use SHORT or LONG.
// Keep the original slices so even shared TIFF arrays need no expansion.
type exifNumbers struct {
	data          []byte
	count, stride int
}

func (a exifNumbers) at(i int, order binary.ByteOrder) uint32 {
	b := a.data[i*a.stride:]
	if a.stride == 2 {
		return uint32(order.Uint16(b))
	}
	return order.Uint32(b)
}

// TIFF rows are byte-aligned independently. Separate sample planes have
// their own strip sequences, each with a possibly shorter final strip.
type stripLayout struct {
	width, height, rows uint32
	bits                exifNumbers
	compression         uint16
	planar, ycbcr       bool
	subX, subY          uint64
}

// Only infer sizes for uncompressed data with known dimensions. TIFF
// defaults to one strip per plane and one bit per sample.
func (s stripLayout) complete(lengths exifNumbers, samples int, order binary.ByteOrder) bool {
	if s.compression > 1 || s.height == 0 || s.width == 0 {
		return true
	}
	rows := uint64(s.rows)
	if rows == 0 {
		rows = uint64(s.height)
	}
	perPlane := (uint64(s.height) + rows - 1) / rows
	planes := 1
	if s.planar {
		planes = samples
	}
	if perPlane*uint64(planes) != uint64(lengths.count) {
		return false
	}
	depth := func(i int) uint64 {
		if s.bits.count == 0 {
			return 1
		}
		return uint64(s.bits.at(i, order))
	}
	// Uncompressed YCbCr defaults to a 2x2 group of luma samples
	// sharing one Cb and one Cr. Edge groups are padded to full size.
	x, y := uint64(1), uint64(1)
	if s.ycbcr && samples == 3 {
		x, y = s.subX, s.subY
		if x == 0 {
			x, y = 2, 2
		}
	}
	for plane := range planes {
		var bits uint64
		wide, high := x, y
		if s.planar {
			bits = depth(plane)
			if plane == 0 {
				wide, high = 1, 1 // Full-resolution luma.
			}
		} else if x*y > 1 {
			bits = x*y*depth(0) + depth(1) + depth(2)
		} else if s.bits.count == 0 {
			bits = uint64(samples)
		} else {
			for i := range samples {
				bits += depth(i)
			}
		}
		// Width is a LONG, samples and depths are SHORTs. Avoid a
		// second multiplication by a potentially full-width row count.
		groups := (uint64(s.width) + wide - 1) / wide
		rowBytes := (groups*bits + 7) / 8
		for k := range perPlane {
			n := min(rows, uint64(s.height)-k*rows)
			groupRows := (n + high - 1) / high
			index := int(uint64(plane)*perPlane + k)
			if uint64(lengths.at(index, order))/groupRows < rowBytes {
				return false
			}
		}
	}
	return true
}

// The field's own storage and the byte range it points to are distinct.
func exifThumbnailOK(offset, length uint32, total int) bool {
	return offset >= 8 && length != 0 && uint64(offset)+uint64(length) <= uint64(total)
}

// The three unsigned RATIONALs may include fractional degrees or minutes.
// Sum exactly so even a tiny fraction of a second past a pole is rejected.
func gpsCoordinateOK(value []byte, order binary.ByteOrder, limit int64) bool {
	var total, part big.Rat
	for i, scale := range [...]int64{1, 60, 3600} {
		num := int64(order.Uint32(value[i*8:]))
		den := int64(order.Uint32(value[i*8+4:]))
		if den == 0 || i > 0 && num >= 60*den {
			return false
		}
		total.Add(&total, part.SetFrac64(num, den*scale))
	}
	return total.Cmp(part.SetInt64(limit)) <= 0
}

// TIFF tag numbers are local to an IFD. The pointer tag identifies the
// subdirectory, with zero denoting the main image and its thumbnails.
func exifFieldOK(parent, tag uint16, typ, count int, value []byte, order binary.ByteOrder) bool {
	dimension := func() bool {
		return count == 1 && (typ == 3 && order.Uint16(value) != 0 || typ == 4 && order.Uint32(value) != 0)
	}
	rational := func() bool {
		return typ == 5 && count == 1 && order.Uint32(value[4:]) != 0
	}
	switch parent {
	case 0:
		switch tag {
		case 0x0100, 0x0101, 0x0116: // ImageWidth, ImageLength, RowsPerStrip
			return dimension()
		case 0x0102: // BitsPerSample, one positive SHORT per sample
			if typ != 3 || count > 65535 {
				return false
			}
			for i := range count {
				if order.Uint16(value[2*i:]) == 0 {
					return false
				}
			}
			return true
		case 0x0106: // PhotometricInterpretation (zero is WhiteIsZero)
			return typ == 3 && count == 1
		case 0x010e, 0x010f, 0x0110, 0x0131, 0x013b, 0x8298:
			// ImageDescription, Make, Model, Software, Artist, Copyright.
			// The directory reader checks ASCII bytes and the final NUL.
			return typ == 2
		case 0x0103, 0x0115: // Compression, SamplesPerPixel
			return typ == 3 && count == 1 && order.Uint16(value) != 0
		case 0x011a, 0x011b: // XResolution, YResolution
			return rational()
		case 0x011c: // PlanarConfiguration: chunky or planar
			return typ == 3 && count == 1 && (order.Uint16(value) == 1 || order.Uint16(value) == 2)
		case 0x0128: // ResolutionUnit: none, inch, centimeter
			return typ == 3 && count == 1 && order.Uint16(value) >= 1 && order.Uint16(value) <= 3
		}
	case 0x8769: // Exif
		switch tag {
		case 0x8827: // PhotographicSensitivity can contain multiple SHORTs.
			return typ == 3
		case 0x8828, 0x927c, 0xa20c, 0xa302, 0xa40b, 0xa462:
			// OECF, MakerNote, SpatialFrequencyResponse, CFAPattern,
			// DeviceSettingDescription and SourceExposureTimesOfCompositeImage
			// are variable-length UNDEFINED data.
			return typ == 7
		case 0x9010, 0x9011, 0x9012: // OffsetTime, Original, Digitized, including NUL.
			return typ == 2 && count == 7 && exifOffsetOK(string(value[:6]))
		case 0x9214: // SubjectArea: point, circle or rectangle.
			return typ == 3 && count >= 2 && count <= 4
		case 0x9286: // UserComment starts with an eight-byte character code.
			return typ == 7 && exifCommentOK(value)
		case 0xa214, 0xa461: // SubjectLocation, SourceImageNumberOfCompositeImage.
			return typ == 3 && count == 2
		case 0xa420: // ImageUniqueID, including NUL.
			if typ != 2 || count != 33 {
				return false
			}
			var id [16]byte
			_, err := hex.Decode(id[:], value[:32])
			return err == nil
		case 0x8830, 0xa217, 0xa401, 0xa460: // SensitivityType, SensingMethod, CustomRendered, CompositeImage.
			return typ == 3 && count == 1
		case 0x8831, 0x8832, 0x8833, 0x8834, 0x8835: // ISO speed and recommended exposure.
			return typ == 4 && count == 1
		case 0x9101: // ComponentsConfiguration.
			return typ == 7 && count == 4
		case 0xa300, 0xa301: // FileSource and SceneType.
			return typ == 7 && count == 1
		case 0xa430, 0xa431, 0xa433, 0xa434, 0xa435: // Camera owner and lens identification.
			return typ == 2
		case 0xa432: // LensSpecification: focal length range, then minimum F numbers.
			if typ != 5 || count != 4 {
				return false
			}
			for i := range 4 {
				v := value[i*8:]
				// Exif permits 0/0 for an unknown minimum F number.
				if order.Uint32(v[4:]) == 0 && (i < 2 || order.Uint32(v) != 0) {
					return false
				}
			}
			return true
		case 0x829a, 0x829d, 0x9102, 0x9202, 0x9205, 0x9206, 0x920a,
			0xa20b, 0xa20e, 0xa20f, 0xa215, 0xa404, 0xa500:
			// ExposureTime, FNumber, CompressedBitsPerPixel, ApertureValue,
			// MaxApertureValue, SubjectDistance, FocalLength, FlashEnergy,
			// FocalPlaneX/YResolution, ExposureIndex, DigitalZoomRatio and Gamma.
			return rational()
		case 0x9201, 0x9203, 0x9204:
			// ShutterSpeedValue, BrightnessValue and ExposureBiasValue
			// are SRATIONAL. Negative numerators are valid.
			return typ == 10 && count == 1 && order.Uint32(value[4:]) != 0
		case 0x8822, 0x9207, 0x9208, 0x9209, 0xa001, 0xa210, 0xa402, 0xa403,
			0xa405, 0xa406, 0xa408, 0xa409, 0xa40a, 0xa40c:
			// ExposureProgram, MeteringMode, LightSource, Flash, ColorSpace,
			// FocalPlaneResolutionUnit, ExposureMode, WhiteBalance, FocalLengthIn35mmFilm,
			// SceneCaptureType, Contrast, Saturation, Sharpness and SubjectDistanceRange.
			return typ == 3 && count == 1
		case 0xa002, 0xa003: // PixelXDimension, PixelYDimension
			return dimension()
		}
	case 0x8825: // GPS
		ref := func(allowed string) bool {
			return typ == 2 && count == 2 && value[1] == 0 && strings.IndexByte(allowed, value[0]) >= 0
		}
		switch tag {
		case 0: // GPSVersionID
			return typ == 1 && count == 4
		case 1, 19: // GPSLatitudeRef, GPSDestLatitudeRef
			return ref("NS")
		case 2, 20: // GPSLatitude, GPSDestLatitude
			return typ == 5 && count == 3 && gpsCoordinateOK(value, order, 90)
		case 3, 21: // GPSLongitudeRef, GPSDestLongitudeRef
			return ref("EW")
		case 4, 22: // GPSLongitude, GPSDestLongitude
			return typ == 5 && count == 3 && gpsCoordinateOK(value, order, 180)
		case 5: // GPSAltitudeRef
			return typ == 1 && count == 1 && value[0] <= 3
		case 6, 11, 13, 26, 31: // Altitude, DOP, Speed, DestDistance, HPositioningError
			return rational()
		case 7: // GPSTimeStamp: three unsigned rationals in UTC.
			if typ != 5 || count != 3 {
				return false
			}
			for i, limit := range [...]uint64{24, 60, 61} { // allow leap seconds
				num := uint64(order.Uint32(value[8*i:]))
				den := uint64(order.Uint32(value[8*i+4:]))
				if den == 0 || num >= limit*den {
					return false
				}
			}
			return true
		case 8, 18: // GPSSatellites, GPSMapDatum
			return typ == 2
		case 9: // GPSStatus
			return ref("AV")
		case 10: // GPSMeasureMode
			return ref("23")
		case 12, 25: // GPSSpeedRef, GPSDestDistanceRef
			return ref("KMN")
		case 14, 16, 23: // GPSTrackRef, GPSImgDirectionRef, GPSDestBearingRef
			return ref("TM")
		case 15, 17, 24: // GPSTrack, GPSImgDirection, GPSDestBearing
			return rational() && uint64(order.Uint32(value)) < 360*uint64(order.Uint32(value[4:]))
		case 27, 28: // GPSProcessingMethod, GPSAreaInformation, including character code
			return typ == 7 && count >= 8
		case 29: // GPSDateStamp, UTC date only
			if typ != 2 || count != 11 || value[10] != 0 {
				return false
			}
			_, err := time.Parse("2006:01:02", string(value[:10]))
			return err == nil
		case 30: // GPSDifferential
			return typ == 3 && count == 1 && order.Uint16(value) <= 1
		}
	}
	return true
}

// Defer JPEG decoding until the PNG structure and all TIFF directories
// have been checked. The caller charges pixels to the same book as the PNG.
type pngInfo struct {
	thumbnails []jpegThumbnail
}

type jpegThumbnail struct {
	data          []byte
	width, height int // From the JPEG frame, independent of TIFF defaults.
}

func (p *pngInfo) exifOK(d []byte) bool {
	if len(d) < 14 {
		return false
	}
	var order binary.ByteOrder
	switch string(d[:2]) {
	case "II":
		order = le
	case "MM":
		order = be
	default:
		return false
	}
	if order.Uint16(d[2:]) != 42 {
		return false
	}
	offset := func(at int) int { return int(order.Uint32(d[at:])) }
	type directory struct {
		pos       int
		parent    uint16
		thumbnail bool
	}
	queue := []directory{{offset(4), 0, false}}
	seen := map[int]bool{}
	type region struct {
		start, end                        int
		width, height                     uint32 // Optional dimensions of this JPEG reference.
		directory, ascii, subsecond, jpeg bool
	}
	var regions []region
	sizes := [...]int{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4}
	remaining := len(d) / 12
	// Bound the total work if many IFDs reuse the same strip arrays.
	remainingStrips := len(d) / 2
	for len(queue) > 0 {
		pos, parent, thumbnail := queue[0].pos, queue[0].parent, queue[0].thumbnail
		queue = queue[1:]
		if pos < 8 || pos%2 != 0 || pos+6 > len(d) || seen[pos] {
			return false
		}
		seen[pos] = true
		n := int(order.Uint16(d[pos:]))
		remaining -= n
		pos += 2
		if n < 1 || remaining < 0 || pos+n*12+4 > len(d) {
			return false
		}
		regions = append(regions, region{start: pos - 2, end: pos + n*12 + 4, directory: true})
		var previous uint16
		bitDepths, samples := 0, 0
		rgb := false
		var thumbnailOffset, thumbnailLength uint32
		hasJPEGField := false
		var stripOffsets, stripLengths exifNumbers
		var layout stripLayout
		for j := 0; j < n; j++ {
			tag, typ := order.Uint16(d[pos:]), int(order.Uint16(d[pos+2:]))
			if j > 0 && tag <= previous || typ == 0 || typ >= len(sizes) {
				return false
			}
			previous = tag
			count := offset(pos + 4)
			if count == 0 || count > len(d)/sizes[typ] {
				return false
			}
			size := count * sizes[typ]
			// Check SubSecTime, Original and Digitized with their ASCII
			// storage so shared fractions are scanned only once.
			subsecond := parent == 0x8769 && tag >= 0x9290 && tag <= 0x9292
			if subsecond && (typ != 2 || count < 2) {
				return false
			}
			// TIFF stores short values inline, longer ones at a word boundary.
			at := pos + 8
			if size > 4 {
				at = offset(at)
				if at < 8 || at%2 != 0 || at > len(d)-size {
					return false
				}
				regions = append(regions, region{start: at, end: at + size, ascii: typ == 2, subsecond: subsecond})
			} else if typ == 2 && (!asciiBytes(d[at:at+size]) || subsecond && !exifSubsecondOK(d[at:at+size-1])) {
				return false
			}
			if typ == 2 && d[at+size-1] != 0 || !exifFieldOK(parent, tag, typ, count, d[at:at+size], order) {
				return false
			}
			if thumbnail {
				values := exifNumbers{d[at : at+size], count, sizes[typ]}
				switch tag {
				case 0x0100:
					layout.width = values.at(0, order)
				case 0x0101:
					layout.height = values.at(0, order)
				case 0x0116:
					layout.rows = values.at(0, order)
				case 0x0102:
					layout.bits = values
				case 0x0103:
					layout.compression = order.Uint16(d[at:])
				case 0x0106:
					layout.ycbcr = order.Uint16(d[at:]) == 6
				case 0x0212: // YCbCrSubSampling
					if typ != 3 || count != 2 {
						return false
					}
					layout.subX, layout.subY = uint64(values.at(0, order)), uint64(values.at(1, order))
					for _, factor := range []uint64{layout.subX, layout.subY} {
						if factor != 1 && factor != 2 && factor != 4 {
							return false
						}
					}
				case 0x011c:
					layout.planar = order.Uint16(d[at:]) == 2
				case 0x0201, 0x0202: // JPEGInterchangeFormat, JPEGInterchangeFormatLength
					if typ != 4 || count != 1 {
						return false
					}
					hasJPEGField = true
					if tag == 0x0201 {
						thumbnailOffset = order.Uint32(d[at:])
					} else {
						thumbnailLength = order.Uint32(d[at:])
					}
				case 0x0111, 0x0117:
					if typ != 3 && typ != 4 {
						return false
					}
					if tag == 0x0111 {
						stripOffsets = values
					} else {
						stripLengths = values
					}
				}
			}
			if parent == 0 {
				switch tag {
				case 0x0102:
					bitDepths = count
				case 0x0106:
					rgb = order.Uint16(d[at:]) == 2
				case 0x0115:
					samples = int(order.Uint16(d[at:]))
				}
			}
			switch tag {
			case 0x0132, 0x9003, 0x9004: // DateTime, DateTimeOriginal, DateTimeDigitized
				if typ != 2 || !exifDate(d[at:at+size]) {
					return false
				}
			case 0x9000, 0xa000: // ExifVersion, FlashpixVersion
				if typ != 7 || count != 4 {
					return false
				}
				for _, v := range d[at : at+4] {
					if v < '0' || v > '9' {
						return false
					}
				}
			case 0x0112: // Orientation is a single SHORT in the range 1..8.
				if typ != 3 || count != 1 {
					return false
				}
				if v := order.Uint16(d[at:]); v < 1 || v > 8 {
					return false
				}
			case 0x8769, 0x8825, 0xa005:
				if count != 1 || typ != 4 {
					return false
				}
				queue = append(queue, directory{offset(pos + 8), tag, false})
			}
			pos += 12
		}
		// JPEG compression requires the pair even if both tags are absent.
		// Some writers supply a complete JPEG pair without Compression.
		if hasJPEGField || layout.compression == 6 {
			if !exifThumbnailOK(thumbnailOffset, thumbnailLength, len(d)) {
				return false
			}
			regions = append(regions, region{
				start: int(thumbnailOffset), end: int(thumbnailOffset) + int(thumbnailLength),
				jpeg: true, width: layout.width, height: layout.height,
			})
		}
		if stripOffsets.count != stripLengths.count || stripOffsets.count > remainingStrips {
			return false
		}
		// Either field can describe the channel count on its own. If
		// present, both must agree. RGB and YCbCr need three components
		// even when both fields default to one-bit samples.
		if bitDepths != 0 && samples != 0 && bitDepths != samples {
			return false
		}
		channels := max(bitDepths, samples)
		if rgb || layout.ycbcr && stripOffsets.count != 0 && layout.compression <= 1 {
			if channels != 0 && channels < 3 {
				return false
			}
			channels = max(3, channels)
		}
		// Equal counts alone also accept two missing arrays. In a thumbnail
		// IFD, dimensions without a JPEG source imply uncompressed strips
		// by default. The main IFD describes the PNG and needs no payload.
		if stripOffsets.count == 0 {
			if layout.compression == 1 || !hasJPEGField && (layout.width != 0 || layout.height != 0) {
				return false
			}
		} else if !layout.complete(stripLengths, max(1, channels), order) {
			return false
		}
		remainingStrips -= stripOffsets.count
		for i := range stripOffsets.count {
			start, length := stripOffsets.at(i, order), stripLengths.at(i, order)
			if !exifThumbnailOK(start, length, len(d)) {
				return false
			}
			regions = append(regions, region{start: int(start), end: int(start) + int(length)})
		}
		if next := offset(pos); next != 0 {
			queue = append(queue, directory{next, parent, parent == 0})
		}
	}
	// Out-of-line values may share storage, but cannot cover any part of
	// an IFD, including one discovered later through a subdirectory pointer.
	sort.Slice(regions, func(i, j int) bool {
		if regions[i].start == regions[j].start {
			return regions[i].end < regions[j].end
		}
		return regions[i].start < regions[j].start
	})
	dirEnd, valueEnd, asciiEnd, subsecondEnd := 0, 0, 0, 0
	jpegBudget, lastJPEG := len(d), region{}
	var thumb jpegThumbnail
	for _, r := range regions {
		if r.start < dirEnd || r.directory && r.start < valueEnd {
			return false
		}
		if r.directory {
			dirEnd = r.end
		} else {
			valueEnd = max(valueEnd, r.end)
			// Inspect a shared frame once, but check the dimensions in
			// every referring IFD. Bound work on overlapping JPEG ranges.
			if r.jpeg {
				if r.start != lastJPEG.start || r.end != lastJPEG.end {
					jpegBudget -= r.end - r.start
					if jpegBudget < 0 {
						return false
					}
					data := d[r.start:r.end]
					cfg := jpegConfig(data)
					if cfg.Width == 0 {
						return false
					}
					thumb = jpegThumbnail{data, cfg.Width, cfg.Height}
					p.thumbnails = append(p.thumbnails, thumb)
					lastJPEG = r
				}
				if r.width != 0 && int(r.width) != thumb.width || r.height != 0 && int(r.height) != thumb.height {
					return false
				}
			}
			// Scan shared ASCII storage only once, even if many fields
			// reference overlapping substrings of the same large value.
			if r.ascii && r.end > asciiEnd {
				if !asciiBytes(d[max(asciiEnd, r.start):r.end]) {
					return false
				}
				asciiEnd = r.end
			}
			if r.subsecond {
				// A valid fraction has no interior NUL. Overlapping
				// fractions must be suffixes with the same terminator.
				if r.start < subsecondEnd {
					if r.end != subsecondEnd {
						return false
					}
				} else if !exifSubsecondOK(d[r.start : r.end-1]) {
					return false
				}
				subsecondEnd = r.end
			}
		}
	}
	return true
}

// iTXt permits an empty tag. Otherwise its language subtags are ASCII,
// unlike the UTF-8 translated keyword and text that follow it.
func pngLanguageOK(tag []byte) bool {
	if len(tag) == 0 {
		return true
	}
	primary := true
	for part := range bytes.SplitSeq(tag, []byte{'-'}) {
		if len(part) == 0 || len(part) > 8 {
			return false
		}
		for _, c := range part {
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || !primary && c >= '0' && c <= '9' {
				continue
			}
			return false
		}
		primary = false
	}
	return true
}

func asciiBytes(value []byte) bool {
	for _, b := range value {
		if b > 0x7f {
			return false
		}
	}
	return true
}

// Check the extent declared by this tag, even for a shared curve.
func iccCurveOK(d []byte) bool {
	if len(d) < 12 || be.Uint32(d[4:]) != 0 {
		return false
	}
	switch string(d[:4]) {
	case "curv":
		// Count 0 denotes identity, count 1 a single gamma value.
		return uint64(len(d)) == 12+2*uint64(be.Uint32(d[8:]))
	case "para":
		// Each function takes a fixed number of signed 16.16 parameters.
		params := [...]int{1, 3, 4, 5, 7}
		fn := int(be.Uint16(d[8:]))
		return fn < len(params) && be.Uint16(d[10:]) == 0 && len(d) == 12+4*params[fn]
	}
	return false
}

// Each mluc record points to UTF-16BE bytes relative to the start of
// this tag. Strings can be shared and need not follow record order.
func iccLocalizedOK(d []byte) bool {
	if len(d) < 16 || be.Uint32(d[4:]) != 0 || be.Uint32(d[12:]) != 12 {
		return false
	}
	end := 16 + 12*uint64(be.Uint32(d[8:]))
	if end > uint64(len(d)) {
		return false
	}
	type span struct{ start, end int }
	var spans []span
	for pos := 16; pos < int(end); pos += 12 {
		length := uint64(be.Uint32(d[pos+4:]))
		offset := uint64(be.Uint32(d[pos+8:]))
		if length%2 != 0 || offset < end || offset+length > uint64(len(d)) {
			return false
		}
		if length == 0 {
			continue
		}
		// Even a substring of a valid string can split a surrogate pair.
		if d[offset]&0xfc == 0xdc || d[offset+length-2]&0xfc == 0xd8 {
			return false
		}
		spans = append(spans, span{int(offset), int(offset + length)})
	}
	// Scan overlapping strings once per byte alignment. A previously
	// checked range ends at a code point boundary.
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var scanned [2]int
	for _, r := range spans {
		parity := r.start & 1
		if r.end > scanned[parity] {
			if !utf16BEOK(d[max(r.start, scanned[parity]):r.end]) {
				return false
			}
			scanned[parity] = r.end
		}
	}
	return true
}

func utf16BEOK(d []byte) bool {
	if len(d)%2 != 0 {
		return false
	}
	for i := 0; i < len(d); i += 2 {
		v := be.Uint16(d[i:])
		switch {
		case v >= 0xd800 && v <= 0xdbff:
			if i+2 >= len(d) {
				return false
			}
			low := be.Uint16(d[i+2:])
			if low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 2
		case v >= 0xdc00 && v <= 0xdfff:
			return false
		}
	}
	return true
}

func iccASCIIStringOK(d []byte) bool {
	if len(d) == 0 || d[len(d)-1] != 0 {
		return false
	}
	return asciiBytes(d[:len(d)-1]) && bytes.IndexByte(d[:len(d)-1], 0) < 0
}

// ICC v2 descType has a counted ASCII string followed by the legacy Unicode
// and ScriptCode fields. textType stores an ASCII string directly after its
// eight-byte type header. Their declared payloads must include the complete
// structures rather than only the common type signature.
func iccTextOK(d []byte) bool {
	if len(d) < 8 || be.Uint32(d[4:]) != 0 {
		return false
	}
	switch string(d[:4]) {
	case "mluc":
		return iccLocalizedOK(d)
	case "text":
		return len(d) >= 9 && iccASCIIStringOK(d[8:])
	case "desc":
		if len(d) < 20 {
			return false
		}
		asciiLen := uint64(be.Uint32(d[8:]))
		if asciiLen == 0 || asciiLen > uint64(len(d)-12) {
			return false
		}
		asciiEnd := 12 + int(asciiLen)
		if !iccASCIIStringOK(d[12:asciiEnd]) {
			return false
		}
		if asciiEnd+8 > len(d) {
			return false
		}
		unicodeLen := uint64(be.Uint32(d[asciiEnd+4:]))
		if unicodeLen > uint64((len(d)-asciiEnd-8)/2) {
			return false
		}
		unicodeEnd := asciiEnd + 8 + int(unicodeLen)*2
		if unicodeEnd+70 > len(d) || unicodeLen != 0 && (be.Uint16(d[unicodeEnd-2:]) != 0 || !utf16BEOK(d[asciiEnd+8:unicodeEnd])) {
			return false
		}
		// ScriptCode uses its own encoding. Its optional count includes
		// the terminator within a fixed 67-byte field.
		n := int(d[unicodeEnd+2])
		return n == 0 || n <= 67 && d[unicodeEnd+2+n] == 0
	default:
		return false
	}
}

// An ICC header is followed by the tag count and 12-byte directory
// entries. Tags may share a payload, but each needs its own valid range
// including the type signature and reserved bytes.
func iccDirectoryOK(d []byte, color int) bool {
	if len(d) < 132 || int(be.Uint32(d)) != len(d) || string(d[36:40]) != "acsp" {
		return false
	}
	// PNG alpha is independent of the color profile. Palette entries are RGB.
	space := string(d[16:20])
	switch color {
	case 0, 4:
		if space != "GRAY" {
			return false
		}
	case 2, 3, 6:
		if space != "RGB " {
			return false
		}
	default:
		return false
	}
	count := int(be.Uint32(d[128:]))
	if count == 0 || count > (len(d)-132)/12 {
		return false
	}
	end := 132 + count*12
	seen := make(map[uint32]bool)
	textSizes := make(map[int]int)
	textBudget := len(d) - end
	for pos := 132; pos < end; pos += 12 {
		sig := be.Uint32(d[pos:])
		if seen[sig] {
			return false
		}
		seen[sig] = true
		offset, size := int(be.Uint32(d[pos+4:])), int(be.Uint32(d[pos+8:]))
		if offset < end || offset%4 != 0 || size < 8 || offset > len(d)-size {
			return false
		}
		// Use the declared extent, even when other tags share this offset.
		value := d[offset : offset+size]
		kind := string(value[:4])
		switch kind {
		case "XYZ ": // Complete triples of signed 16.16 coordinates.
			if size < 20 || (size-8)%12 != 0 || be.Uint32(value[4:]) != 0 {
				return false
			}
		case "mluc", "desc", "text":
			// Scan a shared record table once. Bound work on overlapping tags.
			if previous, ok := textSizes[offset]; ok {
				if previous != size {
					return false
				}
			} else {
				textBudget -= size
				if textBudget < 0 || !iccTextOK(value) {
					return false
				}
				textSizes[offset] = size
			}
		}
		tag := string(d[pos : pos+4])
		switch tag {
		case "desc", "dmnd", "dmdd", "vued", "cprt":
			// Validate the signature even when another tag already checked
			// the contents of this exact payload.
			legacy := "desc"
			if tag == "cprt" {
				legacy = "text"
			}
			if !(kind == legacy && d[8] != 4 || kind == "mluc" && d[8] != 2) {
				return false
			}
		case "rXYZ", "gXYZ", "bXYZ", "wtpt", "bkpt", "lumi":
			// Colorants, media white/black points and luminance each
			// require one XYZ triple, including when the data is shared.
			if kind != "XYZ " || size != 20 {
				return false
			}
		case "rTRC", "gTRC", "bTRC", "kTRC":
			if !iccCurveOK(value) {
				return false
			}
		case "view", "meas": // Viewing and measurement conditions.
			if kind != tag || size != 36 || be.Uint32(value[4:]) != 0 {
				return false
			}
		case "tech": // A single four-byte technology signature.
			if kind != "sig " || size != 12 || be.Uint32(value[4:]) != 0 {
				return false
			}
		case "chad": // 3 x 3 chromatic adaptation matrix.
			if kind != "sf32" || size != 8+9*4 || be.Uint32(value[4:]) != 0 {
				return false
			}
		case "chrm": // One pair of chromaticity coordinates per channel.
			if kind != "chrm" || size < 12 || be.Uint32(value[4:]) != 0 {
				return false
			}
			channels := int(be.Uint16(value[8:]))
			if channels == 0 || size != 12+channels*8 {
				return false
			}
		}
	}
	return true
}

func (p *pngInfo) checkPNG(d []byte) bool {
	if len(d) < 45 || string(d[:8]) != "\x89PNG\r\n\x1a\n" {
		return false
	}
	w, h := int(be.Uint32(d[16:])), int(be.Uint32(d[20:]))
	depth, color := int(d[24]), int(d[25])
	if w == 0 || h == 0 || w > perPixels/h || color > 6 || depth > 16 {
		return false
	}
	seen := map[string]bool{}
	palettes := map[string]bool{}
	pal := 0
	ended := false
	var stream []byte
	budget := perBook
	samples := func(b []byte, n int) bool {
		if len(b) != n*2 {
			return false
		}
		for i := 0; i < n; i++ {
			if int(be.Uint16(b[2*i:])) >= 1<<depth {
				return false
			}
		}
		return true
	}
	for pos := 8; pos+12 <= len(d); {
		size := int(be.Uint32(d[pos:]))
		end := pos + 8 + size
		if end+4 > len(d) || crc32.ChecksumIEEE(d[pos+4:end]) != be.Uint32(d[end:]) {
			return false
		}
		name := string(d[pos+4 : pos+8])
		b := d[pos+8 : end]
		for j := range 4 {
			if !letter(name[j]) {
				return false
			}
		}
		idat := seen["IDAT"]
		if name != "IDAT" && idat {
			ended = true
		}
		if pos == 8 && name != "IHDR" {
			return false
		}
		switch name {
		case "IHDR", "PLTE", "tRNS", "bKGD", "hIST", "pHYs", "gAMA", "sRGB", "cHRM", "sBIT", "tIME", "iCCP", "eXIf":
			if seen[name] || idat && name != "tIME" && name != "eXIf" {
				return false
			}
		}
		if pal > 0 && (name == "cHRM" || name == "sBIT" || name == "gAMA" || name == "sRGB" || name == "iCCP") {
			return false
		}
		seen[name] = true
		switch name {
		case "IHDR":
			if size != 13 {
				return false
			}
		case "PLTE":
			if color == 0 || color == 4 || size < 3 || size > 768 || size%3 != 0 || seen["tRNS"] || seen["bKGD"] {
				return false
			}
			pal = size / 3
			if color == 3 && pal > 1<<depth {
				return false
			}
		case "IDAT":
			if ended || color == 3 && pal == 0 {
				return false
			}
			if color == 3 {
				stream = append(stream, b...)
			}
		case "IEND":
			return size == 0 && idat && end+4 == len(d) && (color != 3 || indicesOK(stream, w, h, depth, pal, d[28] == 1))
		case "tRNS", "bKGD":
			if color >= 4 && name == "tRNS" {
				return false
			}
			switch color {
			case 0, 4:
				if !samples(b, 1) {
					return false
				}
			case 2, 6:
				if !samples(b, 3) {
					return false
				}
			case 3:
				if name == "tRNS" {
					if size == 0 || size > pal {
						return false
					}
				} else if size != 1 || int(b[0]) >= pal {
					return false
				}
			}
		case "hIST":
			if pal == 0 || size != pal*2 {
				return false
			}
		case "sBIT":
			if size != [...]int{1, 0, 3, 3, 2, 0, 4}[color] {
				return false
			}
			for _, v := range b {
				if v == 0 || color == 3 && v > 8 || color != 3 && int(v) > depth {
					return false
				}
			}
		case "pHYs":
			if size != 9 || b[8] > 1 {
				return false
			}
		case "gAMA":
			if size != 4 || be.Uint32(b) == 0 {
				return false
			}
		case "sRGB":
			if size != 1 || b[0] > 3 || seen["iCCP"] {
				return false
			}
		case "cHRM":
			if size != 32 {
				return false
			}
			for i := 0; i < 32; i += 8 {
				if int(be.Uint32(b[i:]))+int(be.Uint32(b[i+4:])) > 100000 {
					return false
				}
			}
		case "tIME":
			if size != 7 || b[2] < 1 || b[2] > 12 || b[3] < 1 || b[4] > 23 || b[5] > 59 || b[6] > 60 {
				return false
			}
			// Day zero of the following month includes the leap-year rules.
			last := time.Date(int(be.Uint16(b)), time.Month(b[2])+1, 0, 0, 0, 0, 0, time.UTC)
			if int(b[3]) > last.Day() {
				return false
			}
		case "eXIf":
			if !p.exifOK(b) {
				return false
			}
		case "sPLT":
			// Only the palette name is text. Each binary entry holds RGBA
			// samples followed by a two-byte frequency.
			key, rest, ok := keyword(b)
			if !ok || idat || palettes[key] || len(rest) < 2 || rest[0] != 8 && rest[0] != 16 {
				return false
			}
			palettes[key] = true
			stride := 4*int(rest[0])/8 + 2
			entries := rest[1:]
			if len(entries)%stride != 0 {
				return false
			}
			var previous uint16 = 65535
			for end := stride; end <= len(entries); end += stride {
				frequency := be.Uint16(entries[end-2 : end])
				if frequency > previous {
					return false
				}
				previous = frequency
			}
		case "iCCP", "tEXt", "zTXt", "iTXt":
			_, rest, ok := keyword(b)
			if !ok {
				return false
			}
			compressed := false
			switch name {
			case "zTXt", "iCCP":
				if len(rest) < 2 || rest[0] != 0 || name == "iCCP" && seen["sRGB"] {
					return false
				}
				compressed = true
				rest = rest[1:]
			case "iTXt":
				if len(rest) < 4 || rest[0] > 1 || rest[1] != 0 {
					return false
				}
				compressed = rest[0] == 1
				var language []byte
				language, rest, ok = bytes.Cut(rest[2:], []byte{0})
				if !ok || !pngLanguageOK(language) {
					return false
				}
				var title []byte
				title, rest, ok = bytes.Cut(rest, []byte{0})
				if !ok || !utf8.Valid(title) {
					return false
				}
			}
			if compressed {
				rest, ok = inflate(rest, budget)
				if !ok {
					return false
				}
				budget -= len(rest)
			}
			if name == "iCCP" {
				if !iccDirectoryOK(rest, color) {
					return false
				}
			} else if bytes.IndexByte(rest, 0) >= 0 || name == "iTXt" && !utf8.Valid(rest) {
				return false
			}
		default:
			if name[0] < 'a' {
				return false
			}
		}
		pos = end + 4
	}
	return false
}

func magnitude(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func paeth(a, b, c int) int {
	pa, pb, pc := magnitude(b-c), magnitude(a-c), magnitude(a+b-2*c)
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}
func indicesOK(stream []byte, w, h, depth, pal int, interlace bool) bool {
	passes := [][4]int{{0, 0, 1, 1}}
	if interlace {
		passes = [][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}}
	}
	raw, ok := inflate(stream, 3*w*h+32)
	if !ok {
		return false
	}
	for _, p := range passes {
		width := (w - p[0] + p[2] - 1) / p[2]
		if width <= 0 || p[1] >= h {
			continue
		}
		n := (width*depth + 7) / 8
		prev := make([]byte, n)
		for y := p[1]; y < h; y += p[3] {
			if len(raw) < n+1 {
				return false
			}
			filter, row := raw[0], raw[1:n+1]
			raw = raw[n+1:]
			for j := range row {
				a, b, c := 0, int(prev[j]), 0
				if j > 0 {
					a = int(row[j-1])
					c = int(prev[j-1])
				}
				switch filter {
				case 0:
				case 1:
					row[j] += byte(a)
				case 2:
					row[j] += byte(b)
				case 3:
					row[j] += byte((a + b) / 2)
				case 4:
					row[j] += byte(paeth(a, b, c))
				default:
					return false
				}
			}
			for x := 0; x < width; x++ {
				bit := x * depth
				if int(row[bit/8]>>(8-depth-bit%8))&((1<<depth)-1) >= pal {
					return false
				}
			}
			prev = row
		}
	}
	return len(raw) == 0
}
