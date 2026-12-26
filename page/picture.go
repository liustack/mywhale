package page

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // a picture may come as one
)

// MaxPicture is the most bytes of a picture for a whale. It goes over as base64,
// which makes a third more of it, and that stays under 1 MB.
const MaxPicture = 750_000

// Fit gives a picture that is no larger than MaxPicture, made smaller when it
// has to be, and nil when it is no picture.
func Fit(picture []byte) []byte {
	if len(picture) <= MaxPicture {
		return picture
	}
	im, _, err := image.Decode(bytes.NewReader(picture))
	if err != nil {
		return nil
	}
	for {
		for _, quality := range []int{70, 40} {
			var b bytes.Buffer
			if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: quality}); err != nil {
				return nil
			}
			if b.Len() <= MaxPicture {
				return b.Bytes()
			}
		}
		im = half(im)
	}
}

// half gives a picture half as wide and half as high.
func half(im image.Image) image.Image {
	r := im.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, max(r.Dx()/2, 1), max(r.Dy()/2, 1)))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			var sum [3]uint32
			for i := range 4 {
				r, g, b, _ := im.At(min(r.Min.X+2*x+i%2, r.Max.X-1), min(r.Min.Y+2*y+i/2, r.Max.Y-1)).RGBA()
				sum[0], sum[1], sum[2] = sum[0]+r>>8, sum[1]+g>>8, sum[2]+b>>8
			}
			out.SetRGBA(x, y, color.RGBA{uint8(sum[0] / 4), uint8(sum[1] / 4), uint8(sum[2] / 4), 255})
		}
	}
	return out
}

// Blank says whether there is next to nothing in a picture but one colour. A
// single word on an empty page is something.
func Blank(im image.Image) bool {
	r := im.Bounds()
	if r.Empty() {
		return true
	}
	at := func(x, y int) color.RGBA { return color.RGBAModel.Convert(im.At(x, y)).(color.RGBA) }
	count := map[color.RGBA]int{}
	for y := r.Min.Y; y < r.Max.Y; y += 8 {
		for x := r.Min.X; x < r.Max.X; x += 8 {
			count[at(x, y)]++
		}
	}
	var ground color.RGBA
	for c, n := range count {
		if n > count[ground] {
			ground = c
		}
	}
	other, all := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			all++
			if far(at(x, y), ground) {
				other++
			}
		}
	}
	return other*20_000 < all
}

func far(a, b color.RGBA) bool {
	off := func(a, b uint8) bool { return max(a, b)-min(a, b) > 24 }
	return off(a.R, b.R) || off(a.G, b.G) || off(a.B, b.B)
}
