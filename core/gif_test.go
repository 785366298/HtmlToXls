package core

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// A 2x2 red/black checker inside a 4x4 screen at (1,1).
const gifScreen = "GIF89a\x04\x00\x04\x00\x80\x00\x00\xff\x00\x00\x00\x00\x00"
const gifTile = "\x2c\x01\x00\x01\x00\x02\x00\x02\x00\x00\x02\x03\x44\x02\x05\x00"

func TestGIFBackground(t *testing.T) {
	const transparent = "\x21\xf9\x04\x01\x00\x00\x01\x00"
	const plainText = "\x21\x01\x0c\x00\x00\x00\x00\x02\x00\x02\x00\x01\x01\x00\x01\x00"
	local := gifTile[:9] + "\x80\x00\xff\x00\x00\x00\x00" + gifTile[10:]
	red, green := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 255, 0, 255}
	black, clear := color.NRGBA{0, 0, 0, 255}, color.NRGBA{}
	for _, tc := range []struct {
		name, body        string
		bg, first, second color.NRGBA
	}{
		{"opaque", gifScreen + gifTile, red, red, black},
		{"background 1", gifScreen[:11] + "\x01" + gifScreen[12:] + gifTile, black, red, black},
		{"transparent", gifScreen + transparent + gifTile, clear, red, clear},
		{"consumed control", gifScreen + transparent + plainText + gifTile, red, red, black},
		{"local palette", gifScreen + local, red, green, black},
		{"no global palette", gifScreen[:10] + "\x00\x00\x00" + local, clear, green, black},
	} {
		b := parsed(t, tableOf(tagged("gif", []byte(tc.body+";"))))
		if b.Report != (Report{Sheets: 1, Rows: 1, Embedded: 1, Media: 1}) {
			t.Fatalf("%s: %+v", tc.name, b.Report)
		}
		im, e := png.Decode(bytes.NewReader(b.media[0].data))
		if e != nil || im.Bounds() != image.Rect(0, 0, 4, 4) {
			t.Fatalf("%s: invalid PNG: %v", tc.name, e)
		}
		for y := range 4 {
			for x := range 4 {
				want := tc.bg
				if x >= 1 && x <= 2 && y >= 1 && y <= 2 {
					want = tc.first
					if x != y {
						want = tc.second
					}
				}
				if got := color.NRGBAModel.Convert(im.At(x, y)); got != want {
					t.Errorf("%s: (%d,%d) got %v, want %v", tc.name, x, y, got, want)
				}
			}
		}
	}
}

func TestGIFLaterFrames(t *testing.T) {
	extra := gifTile[:11] + "\x04\x44\x02\x05\x00\x00"
	empty := gifTile[:11] + "\x00"
	invalidIndex := gifTile[:12] + "\x54" + gifTile[13:]
	for _, frames := range []string{extra + gifTile, gifTile + extra, gifTile + empty, gifTile + gifTile + invalidIndex, gifTile + gifTile} {
		b := parsed(t, tableOf("A"+tagged("gif", []byte(gifScreen+frames+";"))+"B"))
		want := Report{Sheets: 1, Rows: 1, Broken: 1}
		if frames == gifTile+gifTile {
			want.Broken, want.Unsupported = 0, 1
		}
		if b.Report != want || b.Sheets[0].Rows[0][0].Text != "A[图片: FAKE…]B" || len(b.media) > 0 {
			t.Errorf("unexpected GIF report %+v, want %+v", b.Report, want)
		}
	}
	budget := imageBudget{pixels: bookPixels - 4}
	if _, status := checkGIF([]byte(gifScreen+gifTile+gifTile+gifTile+";"), &budget); status != gifLimit || budget.pixels != bookPixels {
		t.Fatal(status, budget)
	}
}

func TestGIFPlainText(t *testing.T) {
	const header = "\x21\x01\x0c\x00\x00\x00\x00\x04\x00\x04\x00\x01\x01\x00\x01"
	const drawing = header + "\x02FA\x02KE\x00"
	for _, tc := range []struct {
		name, body  string
		unsupported bool
	}{
		{"before frame", drawing + gifTile, true}, {"after frame", gifTile + drawing, true},
		{"text alone", drawing, true}, {"spaces", header + "\x01 \x00" + gifTile, true},
		{"truncated", gifTile + header + "\x07FA", false},
		{"bad palette", header[:14] + "\x02\x01X\x00" + gifTile, false},
		{"bad header", header[:2] + "\x0b" + drawing[3:] + gifTile, false},
		{"bad grid", header[:7] + "\x05" + drawing[8:] + gifTile, false},
		{"bad next frame", drawing + gifTile[:12], false},
		{"broken trailer", drawing + gifTile + ";", false},
	} {
		b := parsed(t, tableOf("A"+tagged("gif", []byte(gifScreen+tc.body+";"))+"B<td>NEXT"))
		want := Report{Sheets: 1, Rows: 1, Broken: 1}
		if tc.unsupported {
			want.Unsupported, want.Broken = 1, 0
		}
		row := b.Sheets[0].Rows[0]
		if b.Report != want || len(b.media) > 0 || len(row[0].images) > 0 || row[0].Text != "A[图片: FAKE…]B" || row[1].Text != "NEXT" {
			t.Errorf("%s: got %+v, %q", tc.name, b.Report, row[0].Text)
		}
	}
}
