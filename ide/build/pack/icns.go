package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

// icnsSizes are the icon's entries in an .icns file, largest first: the
// type macOS reads each by and its width in pixels. Each holds a PNG. The
// 2x types are the next size down at double density.
var icnsSizes = []struct {
	kind string
	size int
}{
	{"ic14", 512}, {"ic09", 512},
	{"ic13", 256}, {"ic08", 256},
	{"ic07", 128},
	{"ic12", 64},
	{"ic11", 32},
}

// icns is the macOS icon file made from a square PNG of 512 pixels, the
// size of ide/build/appicon.png. Smaller sizes are made by halving.
func icns(src []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("reading the icon: %w", err)
	}
	if b := img.Bounds(); b.Dx() != 512 || b.Dy() != 512 {
		return nil, fmt.Errorf("the icon is %dx%d, not 512x512", b.Dx(), b.Dy())
	}
	encoded := map[int][]byte{}
	for size := 512; size >= 32; size /= 2 {
		if size < 512 {
			img = halve(img)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return nil, err
		}
		encoded[size] = b.Bytes()
	}
	var body bytes.Buffer
	for _, s := range icnsSizes {
		data := encoded[s.size]
		body.WriteString(s.kind)
		_ = binary.Write(&body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// halve scales img to half its size, each pixel the mean of four. Colour is
// weighted by alpha so that transparent pixels do not darken the edges.
func halve(img image.Image) image.Image {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()/2))
	for y := 0; y < b.Dy()/2; y++ {
		for x := 0; x < b.Dx()/2; x++ {
			var r, g, bl, a uint32
			for _, p := range [4][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				c := color.NRGBA64Model.Convert(img.At(b.Min.X+2*x+p[0], b.Min.Y+2*y+p[1])).(color.NRGBA64)
				w := uint32(c.A)
				r += uint32(c.R) * w >> 16
				g += uint32(c.G) * w >> 16
				bl += uint32(c.B) * w >> 16
				a += w
			}
			px := color.NRGBA64{A: uint16(a / 4)}
			if a > 0 {
				px.R = uint16(uint64(r) << 16 / uint64(a))
				px.G = uint16(uint64(g) << 16 / uint64(a))
				px.B = uint16(uint64(bl) << 16 / uint64(a))
			}
			out.Set(x, y, px)
		}
	}
	return out
}
