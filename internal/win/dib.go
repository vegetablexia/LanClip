package win

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"math/bits"
)

const pixelLimit = 32 << 20

var le = binary.LittleEndian
var invalid = errors.New("DIB 格式不受支持或数据损坏")

// DIB has no BITMAPFILEHEADER. A 40-byte header can be followed by external masks.
// V4 and V5 instead carry the masks inline. BI_RGB often uses zero for every alpha.
func DIBtoPNG(b []byte) ([]byte, error) {
	if len(b) < 40 {
		return nil, invalid
	}
	head := int(le.Uint32(b))
	w := int(int32(le.Uint32(b[4:])))
	h := int(int32(le.Uint32(b[8:])))
	depth := int(le.Uint16(b[14:]))
	compression := le.Uint32(b[16:])
	top := h < 0
	if top {
		h = -h
	}
	if (head != 40 && head != 52 && head != 56 && head != 108 && head != 124) || head > len(b) || w <= 0 || h <= 0 || w > pixelLimit || h > pixelLimit/w || le.Uint16(b[12:]) != 1 || (depth != 24 && depth != 32) || (compression != 0 && compression != 3 && compression != 6) {
		return nil, invalid
	}
	offset := head + int(le.Uint32(b[32:]))*4
	masks := [4]uint32{0xff0000, 0xff00, 0xff, 0xff000000}
	if compression != 0 {
		count := 3
		if compression == 6 || head >= 56 {
			count = 4
		}
		if len(b) < 40+count*4 {
			return nil, invalid
		}
		for i := 0; i < count; i++ {
			masks[i] = le.Uint32(b[40+i*4:])
		}
		if head == 40 {
			offset += count * 4
		}
		if count == 3 {
			masks[3] = 0
		}
	}
	stride := (w*depth + 31) / 32 * 4
	if offset < 0 || offset+stride*h > len(b) {
		return nil, invalid
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	alpha := false
	for y := 0; y < h; y++ {
		row := y
		if !top {
			row = h - y - 1
		}
		src := b[offset+row*stride:]
		for x := 0; x < w; x++ {
			p := img.Pix[y*img.Stride+x*4:]
			if depth == 24 {
				p[0], p[1], p[2], p[3] = src[2], src[1], src[0], 255
			} else {
				v := le.Uint32(src)
				for i, m := range masks {
					if m == 0 {
						if i == 3 {
							p[i] = 255
						}
						continue
					}
					shift := bits.TrailingZeros32(m)
					p[i] = byte((uint64((v&m)>>shift) * 255) / uint64(m>>shift))
				}
			}
			alpha = alpha || p[3] != 0
			src = src[depth/8:]
		}
	}
	if !alpha {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	var out bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, img)
	return out.Bytes(), err
}
func PNGtoDIB(p []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(p))
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > pixelLimit {
		return nil, invalid
	}
	img, err := png.Decode(bytes.NewReader(p))
	if err != nil {
		return nil, err
	}
	w, h := cfg.Width, cfg.Height
	raw := make([]byte, 124+w*h*4)
	le.PutUint32(raw, 124)
	le.PutUint32(raw[4:], uint32(w))
	le.PutUint32(raw[8:], uint32(-h))
	le.PutUint16(raw[12:], 1)
	le.PutUint16(raw[14:], 32)
	le.PutUint32(raw[16:], 3)
	le.PutUint32(raw[20:], uint32(w*h*4))
	for i, v := range []uint32{0xff0000, 0xff00, 0xff, 0xff000000, 0x73524742} {
		le.PutUint32(raw[40+4*i:], v)
	}
	le.PutUint32(raw[108:], 4)
	n := &image.NRGBA{Pix: raw[124:], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	draw.Draw(n, n.Rect, img, img.Bounds().Min, draw.Src)
	for i := 124; i < len(raw); i += 4 {
		raw[i], raw[i+2] = raw[i+2], raw[i]
	}
	return raw, nil
}
