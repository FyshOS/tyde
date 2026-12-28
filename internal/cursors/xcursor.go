// Package cursors reads and writes Xcursor themes, and carries the cursor theme
// that is bundled with the desktop.
package cursors

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"io"
)

const (
	fileMagic     = 0x72756358 // "Xcur", little endian
	fileHeaderLen = 16
	fileVersion   = 0x10000
	imageType     = 0xfffd0002
	imageHeader   = 36
	imageVersion  = 1
	maxImageSize  = 0x7fff
)

// Image is one picture of a cursor. An animated cursor has several of the same
// nominal size, shown in order for Delay milliseconds each.
type Image struct {
	Size          int      // nominal size, the one a cursor size setting is matched against
	Width, Height int      // real size of the picture
	XHot, YHot    int      // the pixel that points
	Delay         int      // milliseconds this frame is shown for
	Pixels        []uint32 // ARGB with premultiplied alpha, row by row
}

// RGBA returns the picture of the cursor.
func (i Image) RGBA() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, i.Width, i.Height))
	for p, pix := range i.Pixels {
		img.Pix[p*4], img.Pix[p*4+1], img.Pix[p*4+2], img.Pix[p*4+3] = uint8(pix>>16), uint8(pix>>8), uint8(pix), uint8(pix>>24)
	}
	return img
}

// Decode reads every image of an Xcursor file.
func Decode(r io.Reader) ([]Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	u32 := func(off int) int {
		if off < 0 || off+4 > len(data) {
			return -1
		}
		return int(binary.LittleEndian.Uint32(data[off:]))
	}
	if u32(0) != fileMagic {
		return nil, errors.New("not an Xcursor file")
	}

	var images []Image
	toc, count := u32(4), u32(12)
	for i := range count {
		entry := toc + i*12
		if u32(entry) != imageType {
			continue
		}
		pos := u32(entry + 8)
		w, h := u32(pos+16), u32(pos+20)
		if w <= 0 || h <= 0 || w > maxImageSize || h > maxImageSize || pos+imageHeader+w*h*4 > len(data) {
			return nil, errors.New("corrupt Xcursor image")
		}
		img := Image{
			Size:  u32(pos + 8),
			Width: w, Height: h,
			XHot: u32(pos + 24), YHot: u32(pos + 28),
			Delay:  u32(pos + 32),
			Pixels: make([]uint32, w*h),
		}
		for p := range img.Pixels {
			img.Pixels[p] = binary.LittleEndian.Uint32(data[pos+imageHeader+p*4:])
		}
		images = append(images, img)
	}
	if len(images) == 0 {
		return nil, errors.New("no images in Xcursor file")
	}
	return images, nil
}

// Encode writes the images as an Xcursor file.
func Encode(w io.Writer, images []Image) error {
	var out bytes.Buffer
	put := func(vals ...int) {
		for _, v := range vals {
			_ = binary.Write(&out, binary.LittleEndian, uint32(v))
		}
	}

	put(fileMagic, fileHeaderLen, fileVersion, len(images))
	pos := fileHeaderLen + len(images)*12
	for _, img := range images {
		put(imageType, img.Size, pos)
		pos += imageHeader + len(img.Pixels)*4
	}
	for _, img := range images {
		put(imageHeader, imageType, img.Size, imageVersion,
			img.Width, img.Height, img.XHot, img.YHot, img.Delay)
		_ = binary.Write(&out, binary.LittleEndian, img.Pixels)
	}

	_, err := w.Write(out.Bytes())
	return err
}

// BestSize picks the images whose nominal size is nearest to size - the frames
// of the cursor to show at that size.
func BestSize(images []Image, size int) []Image {
	best, bestDiff := 0, -1
	for _, img := range images {
		diff := img.Size - size
		if diff < 0 {
			diff = -diff
		}
		if bestDiff == -1 || diff < bestDiff {
			best, bestDiff = img.Size, diff
		}
	}

	var frames []Image
	for _, img := range images {
		if img.Size == best {
			frames = append(frames, img)
		}
	}
	return frames
}
