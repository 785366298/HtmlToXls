package core

// Validate scan boundaries, EOB runs, restart intervals and coefficient
// refinement even for sampling layouts image/jpeg cannot rasterize. We only
// need to retain a bit per nonzero AC coefficient, never reconstructed pixels.
type entropy struct {
	data   []byte
	bits   byte
	left   int
	eob    int
	failed bool
}

func (e *entropy) read(n int) int {
	v := 0
	for ; n > 0; n-- {
		if e.left == 0 {
			if len(e.data) == 0 {
				e.failed = true
				return 0
			}
			e.bits = e.data[0]
			e.data = e.data[1:]
			e.left = 8
			if e.bits == 255 {
				if len(e.data) == 0 || e.data[0] != 0 {
					e.failed = true
					return 0
				}
				e.data = e.data[1:]
			}
		}
		e.left--
		v = v<<1 | int(e.bits>>e.left&1)
	}
	return v
}
func (e *entropy) align() bool {
	if e.failed || e.eob != 0 {
		return false
	}
	padding := byte(1<<e.left - 1)
	e.left = 0
	return e.bits&padding == padding
}
func (e *entropy) symbol(table []byte) int {
	code, pos := 0, 16
	for _, count := range table[:16] {
		code = code*2 + e.read(1)
		if code < int(count) {
			return int(table[pos+code])
		}
		code -= int(count)
		pos += int(count)
	}
	e.failed = true
	return 0
}
func (e *entropy) block(dc, ac []byte, ss, se int, refine bool, mask *uint64) bool {
	if ss == 0 {
		if refine {
			e.read(1)
		} else {
			e.read(e.symbol(dc))
		}
		ss++
	}
	if ss > se {
		return !e.failed
	}
	k := ss
	for k <= se && e.eob == 0 {
		rs := e.symbol(ac)
		run, size := rs>>4, rs&15
		if e.failed || refine && size > 1 {
			return false
		}
		if size == 0 {
			if run < 15 {
				e.eob = 1<<run + e.read(run)
				break
			}
			run = 16
		} else {
			e.read(size)
		}
		// In refinement scans only previously zero coefficients count as skips.
		for k <= se {
			if *mask&(1<<k) != 0 {
				e.read(1)
			} else if run > 0 {
				run--
				if run == 0 && size == 0 {
					k++
					break
				}
			} else {
				break
			}
			k++
		}
		if run != 0 {
			return false
		}
		if size != 0 {
			if k > se {
				return false
			}
			*mask |= 1 << k
			k++
		}
	}
	if e.eob > 0 {
		if refine {
			for ; k <= se; k++ {
				if *mask&(1<<k) != 0 {
					e.read(1)
				}
			}
		}
		e.eob--
	}
	return !e.failed
}

// Consume exactly the expected MCUs, leaving the next marker (and its
// optional fill) to the segment parser. Return -1 for an invalid scan.
func (j *jpegState) entropy(scan, raw []byte) int {
	n := int(scan[0])
	sx, sy := 1, 1
	if n == 1 {
		sx, sy = j.horiz[scan[1]], j.vert[scan[1]]
	}
	mx := (j.width*sx + 8*j.maxH - 1) / (8 * j.maxH)
	my := (j.height*sy + 8*j.maxV - 1) / (8 * j.maxV)
	e := entropy{data: raw}
	tail := scan[len(scan)-3:]
	ss, se, refine := int(tail[0]), int(tail[1]), tail[2] > 15
	restart := byte(0xd0)
	for m := 0; m < mx*my; m++ {
		if m > 0 && j.interval != 0 && m%j.interval == 0 {
			k := markerCode(e.data)
			if !e.align() || k < 0 || e.data[k] != restart {
				return -1
			}
			e.data = e.data[k+1:]
			restart = 0xd0 | (restart+1)&7
		}
		for i := 0; i < n; i++ {
			id, sel := scan[2*i+1], scan[2*i+2]
			cnt := j.blocks[id]
			if n == 1 {
				cnt = 1
			}
			for k := 0; k < cnt; k++ {
				var tmp uint64
				mask := &tmp
				if j.mode == 0xc2 && ss > 0 {
					if j.masks[id] == nil {
						j.masks[id] = make([]uint64, mx*my)
					}
					mask = &j.masks[id][m]
				}
				if !e.block(j.codes[0][sel>>4], j.codes[1][sel&15], ss, se, refine, mask) {
					return -1
				}
			}
		}
	}
	if !e.align() {
		return -1
	}
	return len(raw) - len(e.data)
}
