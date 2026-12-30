package core

// Check segment structure and table references independently of the standard
// decoder, which tolerates several malformed segments in otherwise readable data.
type jpegState struct {
	width, height, maxH, maxV, interval int
	horiz, vert                         [256]int
	codes                               [2][4][]byte
	masks                               [256][]uint64
	mode                                byte
	ids, blocks, quant                  [256]int
	count                               int
	q                                   [4]byte
	h                                   [2][4]bool
	highTable, runOnly                  bool
	bands                               [4][64]byte // zero is unseen, otherwise Al+1
}

func (j *jpegState) frame(mode byte, b []byte) bool {
	if j.mode != 0 || len(b) < 6 || b[0] != 8 || b[5] < 1 || b[5] > 4 || len(b) != 6+3*int(b[5]) {
		return false
	}
	j.width, j.height = int(be.Uint16(b[3:])), int(be.Uint16(b[1:]))
	if j.width == 0 || j.height == 0 {
		return false
	}
	j.mode = mode
	j.count = int(b[5])
	if mode == 0xc0 && j.highTable || mode != 0xc2 && j.runOnly {
		return false
	}
	for k := 1; k <= j.count; k++ {
		p := b[6+3*(k-1):]
		id, h, v := p[0], p[1]>>4, p[1]&15
		if j.ids[id] != 0 || h == 0 || h > 4 || v == 0 || v > 4 || p[2] > 3 {
			return false
		}
		j.horiz[id], j.vert[id] = int(h), int(v)
		j.maxH = max(j.maxH, int(h))
		j.maxV = max(j.maxV, int(v))
		j.ids[id] = k
		j.blocks[id] = int(h * v)
		j.quant[id] = int(p[2])
	}
	return true
}
func (j *jpegState) dht(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for len(b) > 0 {
		if len(b) < 17 {
			return false
		}
		class, id := b[0]>>4, b[0]&15
		if class > 1 || id > 3 || j.mode == 0xc0 && id > 1 {
			return false
		}
		if id > 1 {
			j.highTable = true
		}
		n, free := 0, 1
		for _, count := range b[1:17] {
			free = free*2 - int(count)
			if free <= 0 {
				return false
			}
			n += int(count)
		}
		if n < 1 || n > 256 || n+17 > len(b) {
			return false
		}
		for _, s := range b[17 : 17+n] {
			if class == 0 && s > 11 || class == 1 && s&15 > 10 {
				return false
			}
			if class == 1 && s&15 == 0 && s != 0 && s != 240 {
				if j.mode != 0 && j.mode != 0xc2 {
					return false
				}
				j.runOnly = true
			}
		}
		j.codes[class][id] = b[1 : 17+n]
		j.h[class][id] = true
		b = b[17+n:]
	}
	return true
}
func (j *jpegState) scan(b []byte) bool {
	if j.mode == 0 || len(b) < 6 || int(b[0])*2+4 != len(b) {
		return false
	}
	last, blocks := 0, 0
	tail := b[len(b)-3:]
	ss, se, ah, al := tail[0], tail[1], tail[2]>>4, tail[2]&15
	if j.mode != 0xc2 {
		if ss != 0 || se != 63 || tail[2] != 0 {
			return false
		}
	} else if ss > se || se > 63 || ss == 0 && se != 0 || ss != 0 && b[0] != 1 || ah > 13 || al > 13 || ah != 0 && ah != al+1 {
		return false
	}
	for i := 0; i < int(b[0]); i++ {
		id, sel := b[1+i*2], b[2+i*2]
		dc, ac := sel>>4, sel&15
		k := j.ids[id]
		if k <= last || j.q[j.quant[id]] != 1 || dc > 3 || ac > 3 || j.mode == 0xc0 && (dc > 1 || ac > 1) {
			return false
		}
		if ss == 0 && ah == 0 && !j.h[0][dc] || se > 0 && !j.h[1][ac] || ss > 0 && dc != 0 || se == 0 && ac != 0 {
			return false
		}
		last = k
		blocks += j.blocks[id]
		if ss > 0 && j.bands[k-1][0] == 0 {
			return false
		}
		for z := ss; z <= se; z++ {
			prev := j.bands[k-1][z]
			if ah == 0 && prev != 0 || ah != 0 && prev != ah+1 {
				return false
			}
			j.bands[k-1][z] = al + 1
		}
	}
	return b[0] == 1 || blocks <= 10
}

// A marker may be prefixed by any number of FF fill bytes. FF 00 is
// stuffed entropy data and is only accepted by entropy.read.
func markerCode(d []byte) int {
	i := 0
	for i < len(d) && d[i] == 0xff {
		i++
	}
	if i == 0 || i == len(d) || d[i] == 0 {
		return -1
	}
	return i
}

func (j *jpegState) check(d []byte, headerOnly bool) []byte {
	if len(d) < 4 || d[0] != 255 || d[1] != 216 {
		return nil
	}

	var sanitized []byte
	copyFrom := 0
	for i := 2; i+1 < len(d); {
		start := i
		k := markerCode(d[i:])
		if k < 0 {
			return nil
		}
		i += k
		m := d[i]
		i++
		if m == 0xd9 {
			if j.mode == 0 || i != len(d) {
				return nil
			}
			for k := 0; k < j.count; k++ {
				if j.bands[k][0] == 0 {
					return nil
				}
			}
			if copyFrom != 0 {
				return append(sanitized, d[copyFrom:]...)
			}
			return d
		}
		if i+2 > len(d) {
			return nil
		}
		n := int(be.Uint16(d[i:]))
		if n < 2 || i+n > len(d) {
			return nil
		}
		b := d[i+2 : i+n]
		i += n
		switch {
		case m >= 0xe0 && m <= 0xef || m == 0xfe:
		case m >= 0xc0 && m <= 0xc2:
			if !j.frame(m, b) {
				return nil
			}
			if headerOnly {
				return d
			}
		case m == 0xc4:
			if !j.dht(b) {
				return nil
			}
		case m == 0xdd:
			if len(b) != 2 {
				return nil
			}
			j.interval = int(be.Uint16(b))
		case m == 0xdb:
			if len(b) == 0 {
				return nil
			}
			for len(b) > 0 {
				precision, id := b[0]>>4, b[0]&15
				if precision > 1 || id > 3 {
					return nil
				}
				size := 1 + 64*(int(precision)+1)
				if len(b) < size {
					return nil
				}
				for k := 1; k < size; k += int(precision) + 1 {
					if precision == 0 && b[k] == 0 || precision != 0 && be.Uint16(b[k:]) == 0 {
						return nil
					}
				}
				j.q[id] = precision + 1
				b = b[size:]
			}
		case m == 0xcc:
			if len(b) == 0 || len(b)%2 != 0 {
				return nil
			}
			for k := 0; k < len(b); k += 2 {
				class, id, val := b[k]>>4, b[k]&15, b[k+1]
				if class > 1 || id > 3 || class == 0 && val&15 > val>>4 || class == 1 && val > 63 {
					return nil
				}
			}
			// DAC is valid but unused by Huffman scans and not understood by image/jpeg.
			sanitized = append(sanitized, d[copyFrom:start]...)
			copyFrom = i
		case m == 0xda:
			if !j.scan(b) {
				return nil
			}
			consumed := j.entropy(b, d[i:])
			if consumed < 0 {
				return nil
			}
			i += consumed
		default:
			return nil
		}
	}
	return nil
}
