package core

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"testing"
)

func pngCompressed(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zlib.NewWriter(&buf)
	if _, err := z.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Encode each IHDR model explicitly, including grayscale with alpha.
func singlePixelPNG(t *testing.T, model byte) []byte {
	header := []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, model, 0, 0, 0}
	p := append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", header)...)
	if model == 3 {
		p = append(p, chunk("PLTE", []byte{0, 0, 0})...)
	}
	channels := [...]int{1, 0, 3, 1, 2, 0, 4}
	scan := make([]byte, 1+channels[model])
	p = append(p, chunk("IDAT", pngCompressed(t, scan))...)
	return append(p, chunk("IEND", nil)...)
}

func checkICC(t *testing.T, name string, p, profile []byte, good bool) {
	t.Helper()
	be.PutUint32(profile, uint32(len(profile)))
	payload := append([]byte("FAKE\x00\x00"), pngCompressed(t, profile)...)
	checkPNGChunks(t, name, p, chunk("iCCP", payload), good)
}

func TestPNGICCDirectoryAndCurves(t *testing.T) {
	rgb := singlePixelPNG(t, 2)
	// All variants have a matching profile length, a complete zlib stream
	// and a correct PNG CRC. Only the ICC tag table or its payload changes.
	profile := make([]byte, 284)
	copy(profile[16:], "RGB ")
	copy(profile[36:], "acsp")
	be.PutUint32(profile[128:], 11)
	for i := 0; i < 11; i++ {
		pos := 132 + 12*i
		copy(profile[pos:], fmt.Sprintf("fi%02d", i))
		be.PutUint32(profile[pos+4:], 264)
		be.PutUint32(profile[pos+8:], 20)
	}
	copy(profile[264:], "XYZ ")
	icc := func(name string, data []byte, good bool) {
		t.Helper()
		checkICC(t, name, rgb, data, good)
	}
	icc("shared ICC values", profile, true)
	copy(profile[252:], "fi00")
	icc("duplicate signature with shared data", profile, false)
	copy(profile[252:], "fi10")
	for i, name := range []string{"rXYZ", "gXYZ", "bXYZ", "wtpt", "bkpt", "lumi"} {
		pos := 132 + i*12
		copy(profile[pos:], name)
		for _, size := range []uint32{4, 8, 12, 16, 19, 20} {
			// The complete shared payload is still there. Each label's
			// own declared size must include all three coordinates.
			be.PutUint32(profile[pos+8:], size)
			icc(fmt.Sprintf("%s size %d", name, size), profile, size == 20)
		}
	}
	copy(profile[264:], "FAKE")
	icc("wrong colorant payload type", profile, false)
	copy(profile[264:], "XYZ ")
	for _, n := range []int{128, 132, 263, 264, 283} {
		icc(fmt.Sprintf("ICC cut at %d", n), profile[:n], false)
	}
	for _, bad := range []struct {
		pos   int
		value uint32
	}{
		{128, 0}, {128, 0xffffffff}, {256, 260}, {256, 265}, {256, 0xfffffffc}, {260, 7}, {260, 0xffffffff},
	} {
		saved := be.Uint32(profile[bad.pos:])
		be.PutUint32(profile[bad.pos:], bad.value)
		icc(fmt.Sprintf("invalid ICC field at %d", bad.pos), profile, false)
		be.PutUint32(profile[bad.pos:], saved)
	}
	// Three directory entries share a complete curve. A shortened
	// declaration must not borrow bytes from the other two entries.
	curve := make([]byte, 168+40)
	copy(curve[16:], "RGB ")
	copy(curve[36:], "acsp")
	be.PutUint32(curve[128:], 3)
	for i, name := range []string{"rTRC", "gTRC", "bTRC"} {
		pos := 132 + 12*i
		copy(curve[pos:], name)
		be.PutUint32(curve[pos+4:], 168)
	}
	testCurve := func(kind string, param uint32, size int) {
		copy(curve[168:], kind)
		be.PutUint32(curve[176:], param)
		for pos := 140; pos < 168; pos += 12 {
			be.PutUint32(curve[pos:], uint32(size))
		}
		for pos := 140; pos < 168; pos += 12 {
			for n := 8; n <= size; n += 2 {
				be.PutUint32(curve[pos:], uint32(n))
				icc(fmt.Sprintf("%s %s %d size %d", curve[pos-8:pos-4], kind, param, n),
					curve[:168+size], n == size)
			}
		}
	}
	for fn, size := range []int{16, 24, 28, 32, 40} {
		testCurve("para", uint32(fn)<<16, size)
	}
	for _, n := range []int{0, 1, 3, 4} {
		testCurve("curv", uint32(n), 12+2*n)
	}
	curve[175] = 1
	icc("curve reserved byte", curve[:188], false)
	curve[175] = 0
	// A valid shared curve cannot also be a black point or luminance.
	for _, name := range []string{"bkpt", "lumi"} {
		copy(curve[156:], name)
		icc(name+" aliases a curve", curve[:188], false)
	}
	copy(curve[156:], "bTRC")
	copy(curve[132:], "kTRC")
	copy(curve[16:], "GRAY")
	gray := singlePixelPNG(t, 0)
	checkICC(t, "shared gray curve", gray, curve[:188], true)
	be.PutUint32(curve[140:], 18)
	checkICC(t, "short gray curve", gray, curve[:188], false)
	copy(curve[16:], "RGB ")
	be.PutUint32(curve[140:], 20)
	copy(curve[132:], "rTRC")
	for _, bad := range []struct {
		kind  string
		param uint32
	}{{"curv", 0xffffffff}, {"para", 5 << 16}, {"para", 1}, {"FAKE", 0}} {
		copy(curve[168:], bad.kind)
		be.PutUint32(curve[176:], bad.param)
		icc(fmt.Sprintf("invalid curve %s %d", bad.kind, bad.param), curve[:188], false)
	}
}

// Directory and payload lengths are independent. Even a shortened tag
// still has the complete bytes following it in the profile.
func testICCProfile(tag string, value []byte) []byte {
	d := make([]byte, 144)
	copy(d[16:], "RGB ")
	copy(d[36:], "acsp")
	be.PutUint32(d[128:], 1)
	copy(d[132:], tag)
	be.PutUint32(d[136:], 144)
	be.PutUint32(d[140:], uint32(len(value)))
	return append(d, value...)
}

func TestPNGICCColor(t *testing.T) {
	d := testICCProfile("wtpt", append([]byte("XYZ "), make([]byte, 16)...))
	for _, model := range []byte{0, 2, 3, 4, 6} {
		p := singlePixelPNG(t, model)
		space := "RGB "
		if model == 0 || model == 4 {
			space = "GRAY"
		}
		for _, sig := range []string{"RGB ", "GRAY", "CMYK", "    "} {
			copy(d[16:], sig)
			checkICC(t, fmt.Sprintf("IHDR %d / %q", model, sig), p, d, sig == space)
		}
	}
}

func TestPNGICCPayloads(t *testing.T) {
	p := singlePixelPNG(t, 2)
	matrix := append([]byte("sf32"), make([]byte, 40)...)
	chroma := append([]byte("chrm"), make([]byte, 32)...)
	be.PutUint16(chroma[8:], 3)
	// Two records in reverse string order. Offsets are tag-relative.
	text := make([]byte, 50)
	copy(text, "mluc")
	be.PutUint32(text[8:], 2)
	be.PutUint32(text[12:], 12)
	copy(text[16:], "enUS")
	be.PutUint32(text[20:], 4)
	be.PutUint32(text[24:], 46)
	copy(text[28:], "frFR")
	be.PutUint32(text[32:], 6)
	be.PutUint32(text[36:], 40)
	copy(text[40:], "\x00F\x00R\x00!\x00O\x00K")
	for _, tc := range []struct {
		tag  string
		data []byte
	}{
		{"chad", matrix}, {"chrm", chroma}, {"desc", text}, {"cprt", text},
	} {
		d := testICCProfile(tc.tag, tc.data)
		for _, n := range []int{8, 12, len(tc.data) - 4, len(tc.data) - 1, len(tc.data)} {
			be.PutUint32(d[140:], uint32(n))
			checkICC(t, fmt.Sprintf("%s size %d", tc.tag, n), p, d, n == len(tc.data))
		}
	}
	// Sharing a complete mluc table must not consume the budget twice.
	shared := testICCProfile("desc", nil)
	shared[8] = 4
	be.PutUint32(shared[128:], 2)
	be.PutUint32(shared[136:], 156)
	be.PutUint32(shared[140:], uint32(len(text)))
	shared = append(shared, shared[132:144]...)
	copy(shared[144:], "cprt")
	shared = append(shared, text...)
	checkICC(t, "shared mluc", p, shared, true)
	// A private alias first in the directory cannot authorize the
	// same payload for a standard v2 copyright tag.
	alias := bytes.Clone(shared)
	alias[8] = 2
	copy(alias[132:], "priv")
	checkICC(t, "v2 copyright shares private mluc", p, alias, false)
	be.PutUint32(shared[152:], uint32(len(text)-2))
	checkICC(t, "short shared mluc", p, shared, false)

	for _, tc := range []struct {
		pos   int
		value uint32
		good  bool
	}{
		{4, 1, false}, {8, 0xffffffff, false}, {12, 8, false}, {12, 0xffffffff, false},
		{20, 3, false}, {20, 0xfffffffe, false}, {24, 36, false}, {24, 0xfffffffe, false},
		{32, 12, false}, {36, 46, false}, {36, 40, true}, {24, 40, true},
	} {
		data := bytes.Clone(text)
		be.PutUint32(data[tc.pos:], tc.value)
		checkICC(t, fmt.Sprintf("mluc %d=%d", tc.pos, tc.value), p, testICCProfile("desc", data), tc.good)
	}
	for _, n := range []uint16{0, 2, 4, 65535} {
		be.PutUint16(chroma[8:], n)
		checkICC(t, fmt.Sprintf("chrm channels %d", n), p, testICCProfile("chrm", chroma), false)
	}
	// The tag signature alone identifies duplicates, including when
	// each entry has its own complete value.
	independent := append(shared, 0, 0)
	be.PutUint32(independent[148:], uint32(len(independent)))
	be.PutUint32(independent[152:], uint32(len(text)))
	independent = append(independent, text...)
	checkICC(t, "separate mluc values", p, independent, true)
	copy(independent[144:], "desc")
	checkICC(t, "duplicate signature with separate data", p, independent, false)
	copy(matrix, "FAKE")
	checkICC(t, "wrong matrix type", p, testICCProfile("chad", matrix), false)
	// ICC v2 text types do not have an mluc record table.
	checkICC(t, "legacy copyright", p, testICCProfile("cprt", []byte("text\x00\x00\x00\x00FAKE\x00")), true)
	desc := make([]byte, 12+5+8+70)
	copy(desc, "desc")
	be.PutUint32(desc[8:], 5)
	copy(desc[12:], "FAKE")
	checkICC(t, "legacy description", p, testICCProfile("desc", desc), true)
}

func TestICCLocalizedUTF16(t *testing.T) {
	p := singlePixelPNG(t, 2)
	// Two language records sharing one string, including boundary slices.
	const pair = "\xd8\x00\xdc\x00"
	for _, tag := range []string{"desc", "cprt"} {
		for _, tc := range []struct {
			text          string
			start, length int
			good          bool
		}{
			{pair, 0, 4, true}, {"\x00X" + pair, 2, 4, true}, {pair + "\x00Y", 4, 2, true},
			{"\xd8\x00", 0, 2, false}, {"\xdc\x00", 0, 2, false}, {"\xd8\x00\x00X", 0, 4, false},
			{"\x00X\xd8\x00\x00Y", 0, 6, false}, {pair, 0, 2, false}, {pair, 2, 2, false},
		} {
			d := make([]byte, 40)
			copy(d, "mluc")
			be.PutUint32(d[8:], 2)
			be.PutUint32(d[12:], 12)
			copy(d[16:], "enUS")
			be.PutUint32(d[20:], uint32(len(tc.text)))
			be.PutUint32(d[24:], 40)
			copy(d[28:], "frFR")
			be.PutUint32(d[32:], uint32(tc.length))
			be.PutUint32(d[36:], uint32(40+tc.start))
			checkICC(t, fmt.Sprintf("%s mluc %+v", tag, tc), p, testICCProfile(tag, append(d, tc.text...)), tc.good)
		}
	}
	// Many records pointing at the same large string must share the scan.
	const count = 8192
	const end = 16 + 12*count
	d := make([]byte, end+65536)
	copy(d, "mluc")
	be.PutUint32(d[8:], count)
	be.PutUint32(d[12:], 12)
	for i := 16; i < end; i += 12 {
		be.PutUint32(d[i+4:], 65536)
		be.PutUint32(d[i+8:], end)
	}
	if !iccLocalizedOK(d) {
		t.Fatal("shared strings rejected")
	}
}

func TestICCLegacyText(t *testing.T) {
	p := singlePixelPNG(t, 2)
	check := func(tag, name string, value []byte, good bool) {
		t.Helper()
		profile := testICCProfile(tag, value)
		profile[8], profile[9] = 2, 0x10
		checkICC(t, name, p, profile, good)
	}
	text := []byte("text\x00\x00\x00\x00")
	for _, s := range []string{"", "FAKE", "FAKE\xff\x00", "FAKE\x00X\x00", "FAKE\x00"} {
		check("cprt", fmt.Sprintf("text %q", s), append(text, s...), s == "FAKE\x00")
	}
	desc := make([]byte, 95)
	copy(desc, "desc")
	be.PutUint32(desc[8:], 5)
	copy(desc[12:], "FAKE")
	for _, size := range []int{8, 12, 16, 17, 24, 25, 94, 95} {
		check("desc", fmt.Sprintf("description size %d", size), desc[:size], size == 95)
	}
	for _, pos := range []int{4, 8, 12, 16, 21, 27} {
		bad := bytes.Clone(desc)
		bad[pos] = 0xff
		check("desc", fmt.Sprintf("bad field at %d", pos), bad, false)
	}
	// The optional Unicode and ScriptCode counts include their terminators.
	full := append(bytes.Clone(desc[:25]), 0x54, 0x08, 0, 0)
	be.PutUint32(full[21:], 2)
	full = append(full, desc[25:]...)
	full[31], full[32] = 2, 0x80
	check("desc", "non-ASCII ScriptCode", full, true)
	for _, pos := range []int{28, 33} {
		bad := bytes.Clone(full)
		bad[pos] = 1
		check("desc", "missing optional terminator", bad, false)
	}
}

func TestICCTextAndXYZTypes(t *testing.T) {
	p := singlePixelPNG(t, 2)
	desc := make([]byte, 95)
	copy(desc, "desc")
	be.PutUint32(desc[8:], 5)
	copy(desc[12:], "FAKE")
	mluc := make([]byte, 30)
	copy(mluc, "mluc")
	be.PutUint32(mluc[8:], 1)
	be.PutUint32(mluc[12:], 12)
	copy(mluc[16:], "enUS")
	be.PutUint32(mluc[20:], 2)
	be.PutUint32(mluc[24:], 28)
	mluc[29] = 'X'
	for _, version := range []byte{2, 4} {
		for _, tag := range []string{"desc", "dmnd", "dmdd", "vued", "cprt", "priv", "wtpt", "bkpt", "lumi"} {
			for _, data := range [][]byte{
				[]byte("FAKE\x00\x00\x00\x00"), append([]byte("sf32"), make([]byte, 8)...), append([]byte("curv"), make([]byte, 8)...),
				append([]byte("XYZ "), make([]byte, 16)...), append([]byte("XYZ "), make([]byte, 28)...), desc, []byte("text\x00\x00\x00\x00FAKE\x00"), mluc,
			} {
				kind := string(data[:4])
				profile := testICCProfile(tag, data)
				profile[8] = version
				description := tag == "desc" || tag == "dmnd" || tag == "dmdd" || tag == "vued"
				good := tag == "priv" || (tag == "wtpt" || tag == "bkpt" || tag == "lumi") && kind == "XYZ " && len(data) == 20 ||
					version == 4 && (description || tag == "cprt") && kind == "mluc" ||
					version == 2 && (description && kind == "desc" || tag == "cprt" && kind == "text")
				checkICC(t, fmt.Sprintf("v%d %s %s", version, tag, kind), p, profile, good)
			}
		}
	}
}

func TestICCFixedConditionsAndTechnology(t *testing.T) {
	p := singlePixelPNG(t, 2)
	for _, version := range []byte{2, 4} {
		for _, tc := range []struct {
			tag, kind string
			size      int
		}{{"view", "view", 36}, {"meas", "meas", 36}, {"tech", "sig ", 12}} {
			check := func(name string, data []byte, good bool) {
				t.Helper()
				profile := testICCProfile(tc.tag, data)
				profile[8] = version
				checkICC(t, fmt.Sprintf("v%d %s %s", version, tc.tag, name), p, profile, good)
			}
			value := make([]byte, tc.size)
			copy(value, tc.kind)
			if tc.tag == "tech" {
				copy(value[8:], "dcam")
			} else {
				be.PutUint32(value[32:], 1)
			}
			check("complete", value, true)
			check("truncated", value[:len(value)-4], false)
			check("extra", append(bytes.Clone(value), 0, 0, 0, 0), false)
			check("wrong type", append([]byte("XYZ "), make([]byte, 16)...), false)
			wrong := bytes.Clone(value)
			copy(wrong, "priv")
			check("same length", wrong, false)
			value[7] = 1
			check("reserved", value, false)
		}
	}
}
