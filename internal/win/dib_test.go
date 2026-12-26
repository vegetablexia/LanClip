package win

import (
	"bytes"
	"image/png"
	"testing"
)

func TestDIB(t *testing.T) {
	for _, depth := range []uint16{24, 32} {
		for _, h := range []int32{2, -2} {
			b := make([]byte, 48)
			le.PutUint32(b, 40)
			le.PutUint32(b[4:], 1)
			le.PutUint32(b[8:], uint32(h))
			le.PutUint16(b[12:], 1)
			le.PutUint16(b[14:], depth)
			b[42] = 255
			b[44] = 255
			p, e := DIBtoPNG(b)
			if e != nil {
				t.Fatal(e)
			}
			d, e := PNGtoDIB(p)
			if e != nil {
				t.Fatal(e)
			}
			round, e := DIBtoPNG(d)
			if e != nil {
				t.Fatal(e)
			}
			img, e := png.Decode(bytes.NewReader(round))
			if e != nil {
				t.Fatal(e)
			}
			r, _, blue, a := img.At(0, 0).RGBA()
			if a != 65535 || h < 0 && r != 65535 || h > 0 && blue != 65535 {
				t.Fatal("color, alpha or orientation", r, blue, a)
			}
			if _, e = DIBtoPNG(b[:47]); e == nil {
				t.Fatal("truncated")
			}
		}
	}
}
