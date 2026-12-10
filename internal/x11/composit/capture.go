//go:build linux || openbsd || freebsd || netbsd
// +build linux openbsd freebsd netbsd

package composit

import (
	"encoding/binary"
	"image"
	"image/color"
	"math"

	image2 "fyne.io/fyne/v2/canvas/image"
	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
)

// capturePixmap reads the contents of an X pixmap into an image that holds
// its pixels in the order X does, so that an opaque window is captured without
// its pixels being converted. When argb is true the pixmap's alpha is kept,
// otherwise the image is opaque. buf is used for the
// image where it is the right size.
func capturePixmap(conn *xgb.Conn, drawable xproto.Drawable, width, height uint16, argb bool, buf *image2.BGRA) *image2.BGRA {
	w, h := int(width), int(height)
	if w == 0 || h == 0 {
		return nil
	}

	img := buf
	if img == nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
		img = newBGRA(image.Rect(0, 0, w, h))
	}
	img.Opaque = !argb
	if !captureRegion(conn, drawable, img.Rect, img) {
		return nil
	}
	return img
}

// newBGRA returns an image with the bounds r for captures of a window.
func newBGRA(r image.Rectangle) *image2.BGRA {
	return &image2.BGRA{Pix: make([]uint8, 4*r.Dx()*r.Dy()), Stride: 4 * r.Dx(), Rect: r}
}

// captureRegion reads the pixels in region r of an X pixmap into the same
// region of img, as capturePixmap does. The rest of img is left as it was. It
// returns false if the pixels could not be read.
func captureRegion(conn *xgb.Conn, drawable xproto.Drawable, r image.Rectangle, img *image2.BGRA) bool {
	data := shmCapture(conn, drawable, r)
	if data == nil {
		reply, err := xproto.GetImage(conn, xproto.ImageFormatZPixmap, drawable,
			int16(r.Min.X), int16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()), math.MaxUint32).Reply()
		if err != nil || reply == nil {
			return false
		}
		data = reply.Data
	}

	// X11 ZPixmap format: 4 bytes per pixel in BGRx or BGRA order
	if len(data) < r.Dx()*r.Dy()*4 {
		return false
	}
	storeZPixmapRegion(img, r, data)
	return true
}

// storeZPixmapRegion puts X11 ZPixmap data holding the rows of region r into
// that region of img. The pixels are stored as X has them: those of a window
// with alpha come with it already applied to the colour channels, which is how
// they are drawn, and the alpha bytes of an opaque image go unused.
func storeZPixmapRegion(img *image2.BGRA, r image.Rectangle, data []byte) {
	row := r.Dx() * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		off := pixOffset(img, r.Min.X, y)
		copy(img.Pix[off:off+row], data[:row])
		data = data[row:]
	}
}

// pixOffset returns the index in img.Pix of the pixel at (x, y).
func pixOffset(img *image2.BGRA, x, y int) int {
	return (y-img.Rect.Min.Y)*img.Stride + (x-img.Rect.Min.X)*4
}

// copyRegion copies the pixels in region r of src into the same region of dst,
// an image with the same bounds.
func copyRegion(dst, src *image2.BGRA, r image.Rectangle) {
	row := r.Dx() * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		off := pixOffset(dst, r.Min.X, y)
		copy(dst.Pix[off:off+row], src.Pix[off:off+row])
	}
}

// subtract returns the parts of a that are outside b, as up to four rectangles
// that do not overlap.
func subtract(a, b image.Rectangle) []image.Rectangle {
	if a.Empty() {
		return nil
	}
	b = b.Intersect(a)
	if b.Empty() {
		return []image.Rectangle{a}
	}

	var parts []image.Rectangle
	for _, r := range []image.Rectangle{
		image.Rect(a.Min.X, a.Min.Y, a.Max.X, b.Min.Y), // above
		image.Rect(a.Min.X, b.Max.Y, a.Max.X, a.Max.Y), // below
		image.Rect(a.Min.X, b.Min.Y, b.Min.X, b.Max.Y), // left
		image.Rect(b.Max.X, b.Min.Y, a.Max.X, b.Max.Y), // right
	} {
		if !r.Empty() {
			parts = append(parts, r)
		}
	}
	return parts
}

// damagedRegion returns where in the pixmap of a window with the given border
// width a damage notification's area lies. Damage is reported from the origin
// of the window, which the pixmap surrounds with its border.
func damagedRegion(area xproto.Rectangle, border uint16) image.Rectangle {
	x, y := int(area.X)+int(border), int(area.Y)+int(border)
	return image.Rect(x, y, x+int(area.Width), y+int(area.Height))
}

// toRGBA returns a capture as an ordinary image, for drawing with.
func toRGBA(img *image2.BGRA) *image.RGBA {
	out := image.NewRGBA(img.Rect)
	row := img.Rect.Dx() * 4
	for y := 0; y < img.Rect.Dy(); y++ {
		swapRedBlue(out.Pix[y*out.Stride:][:row], img.Pix[y*img.Stride:][:row], img.Opaque)
	}
	return out
}

// swapRedBlue writes the pixels of src to dst with their red and blue bytes
// trading places, and as fully opaque ones if opaque is set. Only the leading
// min(len(dst), len(src)) bytes (rounded down to a whole pixel) are touched.
func swapRedBlue(dst, src []byte, opaque bool) {
	n := min(len(dst), len(src))
	n -= n % 4
	dst = dst[:n:n]
	src = src[:n:n]

	// Two pixels at a time, as little-endian words.
	const alpha, green, red, blue = 0xff000000_ff000000, 0x0000ff00_0000ff00, 0x00ff0000_00ff0000, 0x000000ff_000000ff
	keep, set := uint64(green|alpha), uint64(0)
	if opaque {
		keep, set = green, alpha
	}
	i := 0
	for ; i+8 <= n; i += 8 {
		v := binary.LittleEndian.Uint64(src[i:])
		binary.LittleEndian.PutUint64(dst[i:], set|v&keep|v&blue<<16|v&red>>16)
	}
	if i < n {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], src[i+3]
		if opaque {
			dst[i+3] = 0xff
		}
	}
}

// roundCorners clears pixels outside a circular arc of the given radius
// at each corner of the image, making them fully transparent.
func roundCorners(img *image.RGBA, radius int) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if radius <= 0 || w < radius*2 || h < radius*2 {
		return
	}

	transparent := color.RGBA{}
	r2 := float64(radius) * float64(radius)
	for dy := 0; dy < radius; dy++ {
		for dx := 0; dx < radius; dx++ {
			cx := float64(radius-dx) - 0.5
			cy := float64(radius-dy) - 0.5
			if cx*cx+cy*cy > r2 {
				img.SetRGBA(dx, dy, transparent)         // top-left
				img.SetRGBA(w-1-dx, dy, transparent)     // top-right
				img.SetRGBA(dx, h-1-dy, transparent)     // bottom-left
				img.SetRGBA(w-1-dx, h-1-dy, transparent) // bottom-right
			}
		}
	}
}
