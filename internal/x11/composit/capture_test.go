//go:build linux || openbsd || freebsd || netbsd
// +build linux openbsd freebsd netbsd

package composit

import (
	"image"
	"image/color"
	"testing"

	image2 "fyne.io/fyne/v2/canvas/image"

	"fyshos.com/tyde"
	"github.com/BurntSushi/xgb/xproto"
	"github.com/stretchr/testify/assert"
)

func TestHidden(t *testing.T) {
	left := &tyde.Screen{Name: "L", X: 0, Y: 0, Width: 1920, Height: 1080}
	right := &tyde.Screen{Name: "R", X: 1920, Y: 0, Width: 1280, Height: 1024}
	ws := &widgets{screens: []screenWidgets{{screen: left}, {screen: right}}}

	viewable := xproto.GetWindowAttributesReply{MapState: xproto.MapStateViewable}
	spanning := func(s *tyde.Screen) xproto.GetGeometryReply {
		// the saver sizes its windows a pixel beyond each screen edge
		return xproto.GetGeometryReply{
			X: int16(s.X - 1), Y: int16(s.Y - 1),
			Width: uint16(s.Width + 2), Height: uint16(s.Height + 2),
		}
	}
	saver := func(s *tyde.Screen) *client {
		return &client{skipped: true, attributes: viewable, geom: spanning(s)}
	}
	game := &client{
		fullscreened: true, attributes: viewable,
		geom: xproto.GetGeometryReply{X: 0, Y: 0, Width: 1920, Height: 1080},
	}
	app := &client{attributes: viewable, geom: xproto.GetGeometryReply{X: 100, Y: 100, Width: 800, Height: 600}}
	wide := &client{attributes: viewable, geom: xproto.GetGeometryReply{X: 1000, Y: 100, Width: 1800, Height: 600}}

	assert.False(t, hidden(app, nil, ws), "nothing above")
	assert.False(t, hidden(app, []*client{wide}, ws), "an ordinary window above does not hide")
	assert.True(t, hidden(app, []*client{saver(left)}, ws), "a saver over its screen hides")
	assert.True(t, hidden(app, []*client{game}, ws), "an unredirected fullscreen window over its screen hides")
	assert.False(t, hidden(wide, []*client{game}, ws), "a window reaching the other screen still shows there")
	assert.True(t, hidden(wide, []*client{game, saver(right)}, ws), "unless that screen is covered too")

	unmapped := saver(left)
	unmapped.attributes.MapState = xproto.MapStateUnmapped
	assert.False(t, hidden(app, []*client{unmapped}, ws), "an unmapped window hides nothing")

	grab := saver(left)
	grab.attributes.Class = xproto.WindowClassInputOnly
	assert.False(t, hidden(app, []*client{grab}, ws), "an input-only window is invisible")
}

// swapNaive is a straightforward, independent reference implementation of
// swapRedBlue, used as a correctness oracle and as a benchmark baseline.
func swapNaive(pix, data []byte, opaque bool) {
	n := min(len(pix), len(data))
	n -= n % 4
	for i := 0; i < n; i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = data[i+2], data[i+1], data[i], data[i+3]
		if opaque {
			pix[i+3] = 0xff
		}
	}
}

func sampleZPixmap(w, h int) []byte {
	data := make([]byte, w*h*4)
	for i := range data {
		data[i] = byte(i*7 + 3) // deterministic, varies across all 4 bytes
	}
	return data
}

func TestSwapRedBlueMatchesNaive(t *testing.T) {
	for _, opaque := range []bool{true, false} {
		src := sampleZPixmap(63, 1) // an odd pixel is left over from the pairs
		want := make([]byte, len(src))
		got := make([]byte, len(src))

		swapNaive(want, src, opaque)
		swapRedBlue(got, src, opaque)
		assert.Equal(t, want, got, "opaque=%v", opaque)
	}
}

func TestSwapRedBlueShortBuffers(t *testing.T) {
	// dst smaller than src: only dst-many whole pixels are converted, no panic.
	src := sampleZPixmap(10, 1)
	dst := make([]byte, 5*4)
	swapRedBlue(dst, src, true)
	for i := 0; i < len(dst); i += 4 {
		if dst[i] != src[i+2] || dst[i+3] != 0xff {
			t.Fatalf("pixel %d not converted correctly", i/4)
		}
	}

	// Non-pixel-multiple tail is ignored rather than read out of range.
	swapRedBlue(make([]byte, 7), sampleZPixmap(2, 1), false) // must not panic
}

func benchSwap(b *testing.B, fn func(dst, src []byte, opaque bool)) {
	const w, h = 1920, 1080 // a typical maximised Chrome window
	src := sampleZPixmap(w, h)
	dst := make([]byte, len(src))
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fn(dst, src, true)
	}
}

func BenchmarkSwapNaive(b *testing.B)   { benchSwap(b, swapNaive) }
func BenchmarkSwapRedBlue(b *testing.B) { benchSwap(b, swapRedBlue) }

// testCapture returns a capture with the bounds r and every byte set to fill.
func testCapture(r image.Rectangle, fill byte) *image2.BGRA {
	img := newBGRA(r)
	for i := range img.Pix {
		img.Pix[i] = fill
	}
	return img
}

func TestStoreZPixmapRegion(t *testing.T) {
	r := image.Rect(2, 1, 5, 3)
	src := sampleZPixmap(r.Dx(), r.Dy())

	for _, opaque := range []bool{true, false} {
		img := testCapture(image.Rect(0, 0, 6, 5), 9)
		img.Opaque = opaque
		storeZPixmapRegion(img, r, src)

		for y := 0; y < 5; y++ {
			for x := 0; x < 6; x++ {
				got := img.Pix[pixOffset(img, x, y):][:4]
				if !image.Pt(x, y).In(r) {
					assert.Equal(t, []byte{9, 9, 9, 9}, got, "pixel %d,%d outside the region", x, y)
					continue
				}
				i := ((y-r.Min.Y)*r.Dx() + x - r.Min.X) * 4
				assert.Equal(t, src[i:i+4], got, "opaque=%v pixel %d,%d", opaque, x, y)
			}
		}
	}
}

func TestCopyRegion(t *testing.T) {
	src := newBGRA(image.Rect(0, 0, 6, 5))
	for i := range src.Pix {
		src.Pix[i] = byte(i)
	}
	dst := newBGRA(src.Rect)

	r := image.Rect(1, 2, 4, 5)
	copyRegion(dst, src, r)
	for y := 0; y < 5; y++ {
		for x := 0; x < 6; x++ {
			off := pixOffset(src, x, y)
			want := []byte{0, 0, 0, 0}
			if image.Pt(x, y).In(r) {
				want = src.Pix[off : off+4]
			}
			assert.Equal(t, want, dst.Pix[off:off+4], "pixel %d,%d", x, y)
		}
	}

	copyRegion(dst, src, image.Rectangle{}) // nothing to copy, must not panic
}

func TestToRGBA(t *testing.T) {
	img := newBGRA(image.Rect(0, 0, 3, 2))
	copy(img.Pix[pixOffset(img, 2, 1):], []byte{0x10, 0x20, 0x30, 0x80})

	assert.Equal(t, color.RGBA{R: 0x30, G: 0x20, B: 0x10, A: 0x80}, toRGBA(img).RGBAAt(2, 1))
	img.Opaque = true
	assert.Equal(t, color.RGBA{R: 0x30, G: 0x20, B: 0x10, A: 0xff}, toRGBA(img).RGBAAt(2, 1))
}

func TestDamagedRegion(t *testing.T) {
	area := xproto.Rectangle{X: 10, Y: 20, Width: 30, Height: 40}
	assert.Equal(t, image.Rect(10, 20, 40, 60), damagedRegion(area, 0))
	assert.Equal(t, image.Rect(12, 22, 42, 62), damagedRegion(area, 2))
}

func TestSubtract(t *testing.T) {
	a := image.Rect(0, 0, 10, 10)
	assert.Empty(t, subtract(a, a))
	assert.Empty(t, subtract(image.Rectangle{}, a))
	assert.Equal(t, []image.Rectangle{a}, subtract(a, image.Rect(20, 20, 30, 30)))

	// A hole in the middle leaves a band above and below and a strip either side.
	assert.Equal(t, []image.Rectangle{
		image.Rect(0, 0, 10, 3), image.Rect(0, 7, 10, 10), image.Rect(0, 3, 2, 7), image.Rect(8, 3, 10, 7),
	}, subtract(a, image.Rect(2, 3, 8, 7)))

	// What reaches past an edge leaves nothing on that side.
	assert.Equal(t, []image.Rectangle{image.Rect(0, 0, 10, 4), image.Rect(0, 4, 5, 10)},
		subtract(a, image.Rect(5, 4, 15, 15)))
}
