package cursors

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
)

// ThemeName is the cursor theme that comes with the desktop.
const ThemeName = "Tyde"

// BaseSize is the size of a cursor on a screen that is not scaled.
const BaseSize = 24

// sizes are the nominal cursor sizes the bundled theme is drawn at.
var sizes = []int{24, 32, 48, 64, 96}

// render draws one frame of a cursor at the given size.
func (d design) render(frame, size int) (Image, error) {
	icon, err := oksvg.ReadIconStream(strings.NewReader(d.svg(frame)))
	if err != nil {
		return Image{}, err
	}
	icon.SetTarget(0, 0, float64(size), float64(size))
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	scanner := rasterx.NewScannerGV(size, size, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(size, size, scanner), 1)

	out := Image{
		Size: size, Width: size, Height: size,
		XHot:   int(math.Round(d.hotX * float64(size) / grid)),
		YHot:   int(math.Round(d.hotY * float64(size) / grid)),
		Pixels: make([]uint32, size*size),
	}
	if d.frames > 1 {
		out.Delay = spinDelay
	}

	shadow := dropShadow(img, size)
	for i := range out.Pixels {
		r, g, b, a := uint32(img.Pix[i*4]), uint32(img.Pix[i*4+1]), uint32(img.Pix[i*4+2]), uint32(img.Pix[i*4+3])
		a += shadow[i] * (255 - a) / 255 // the cursor, over its shadow
		out.Pixels[i] = a<<24 | r<<16 | g<<8 | b
	}
	return out, nil
}

// dropShadow returns the alpha of a soft shadow cast just below the picture.
func dropShadow(img *image.RGBA, size int) []uint32 {
	const strength = 90 // of 255
	radius := max(1, size/20)
	drop := max(1, size/24)

	alpha := make([]uint32, size*size)
	for i := range alpha {
		alpha[i] = uint32(img.Pix[i*4+3])
	}
	blur := func(src []uint32, step int) []uint32 {
		dst := make([]uint32, len(src))
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				var sum uint32
				for o := -radius; o <= radius; o++ {
					px, py := x, y
					if step == 1 {
						px += o
					} else {
						py += o
					}
					if px >= 0 && px < size && py >= 0 && py < size {
						sum += src[py*size+px]
					}
				}
				dst[y*size+x] = sum / uint32(2*radius+1)
			}
		}
		return dst
	}
	soft := blur(blur(alpha, 1), size)

	shadow := make([]uint32, size*size)
	for y := drop; y < size; y++ {
		for x := 0; x < size; x++ {
			shadow[y*size+x] = soft[(y-drop)*size+x] * strength / 255
		}
	}
	return shadow
}

func (d design) images() ([]Image, error) {
	var images []Image
	for _, size := range sizes {
		for frame := 0; frame < max(1, d.frames); frame++ {
			img, err := d.render(frame, size)
			if err != nil {
				return nil, fmt.Errorf("cursor %s: %w", d.name, err)
			}
			images = append(images, img)
		}
	}
	return images, nil
}

// version identifies the drawings of the bundled theme, so that a copy
// installed by an older desktop is replaced.
func version() string {
	hash := sha256.New()
	fmt.Fprint(hash, sizes, outline)
	for _, d := range designs {
		fmt.Fprint(hash, d.name, d.aliases, d.hotX, d.hotY)
		for frame := 0; frame < max(1, d.frames); frame++ {
			hash.Write([]byte(d.svg(frame)))
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// Install makes sure the bundled theme is in the user's icon directory, where
// every app that uses cursor themes will find it under ThemeName.
func Install() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	// ~/.icons is the one user directory that every build of libXcursor
	// searches, not all of them know about ~/.local/share/icons.
	return installTo(filepath.Join(home, ".icons", ThemeName))
}

func installTo(dir string) error {
	stamp := filepath.Join(dir, "cursors", ".version")
	want := version()
	if have, err := os.ReadFile(stamp); err == nil && string(have) == want {
		return nil
	}

	cursorDir := filepath.Join(dir, "cursors")
	if err := os.RemoveAll(cursorDir); err != nil {
		return err
	}
	if err := os.MkdirAll(cursorDir, 0o755); err != nil {
		return err
	}
	index := "[Icon Theme]\nName=" + ThemeName + "\nComment=The Tyde desktop cursor theme\n"
	if err := os.WriteFile(filepath.Join(dir, "index.theme"), []byte(index), 0o644); err != nil {
		return err
	}

	for _, d := range designs {
		images, err := d.images()
		if err != nil {
			return err
		}
		f, err := os.Create(filepath.Join(cursorDir, d.name))
		if err != nil {
			return err
		}
		err = Encode(f, images)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		for _, alias := range d.aliases {
			if err := os.Symlink(d.name, filepath.Join(cursorDir, alias)); err != nil {
				return err
			}
		}
	}
	return os.WriteFile(stamp, []byte(want), 0o644)
}
