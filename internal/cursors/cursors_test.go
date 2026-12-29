package cursors

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeDecode(t *testing.T) {
	in := []Image{
		{Size: 24, Width: 2, Height: 1, XHot: 1, Pixels: []uint32{0xff000000, 0x80404040}},
		{Size: 48, Width: 1, Height: 2, YHot: 1, Delay: 50, Pixels: []uint32{1, 2}},
	}
	var buf bytes.Buffer
	require.NoError(t, Encode(&buf, in))

	out, err := Decode(&buf)
	require.NoError(t, err)
	assert.Equal(t, in, out)
}

func TestDecode_Corrupt(t *testing.T) {
	_, err := Decode(bytes.NewReader([]byte("not a cursor")))
	assert.Error(t, err)

	var buf bytes.Buffer
	require.NoError(t, Encode(&buf, []Image{{Size: 24, Width: 4, Height: 4, Pixels: make([]uint32, 16)}}))
	_, err = Decode(bytes.NewReader(buf.Bytes()[:buf.Len()-8]))
	assert.Error(t, err)
}

func TestBestSize(t *testing.T) {
	images := []Image{{Size: 24}, {Size: 48, Delay: 1}, {Size: 48, Delay: 2}, {Size: 96}}

	assert.Equal(t, []Image{{Size: 24}}, BestSize(images, 16))
	assert.Equal(t, []Image{{Size: 48, Delay: 1}, {Size: 48, Delay: 2}}, BestSize(images, 60))
	assert.Equal(t, []Image{{Size: 96}}, BestSize(images, 200))
}

func TestDesigns_UniqueNames(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range designs {
		for _, name := range append([]string{d.name}, d.aliases...) {
			assert.False(t, seen[name], "cursor name %s is used twice", name)
			seen[name] = true
		}
	}
}

func TestDesigns_Render(t *testing.T) {
	for _, d := range designs {
		img, err := d.render(0, 48)
		require.NoError(t, err, d.name)

		assert.Less(t, img.XHot, 48, d.name)
		assert.Less(t, img.YHot, 48, d.name)

		drawn := 0
		for _, pix := range img.Pixels {
			if pix>>24 != 0 {
				drawn++
			}
		}
		assert.Greater(t, drawn, 48, "%s is empty", d.name)
	}
}

func TestInstallAndLoad(t *testing.T) {
	icons := t.TempDir()
	t.Setenv("XCURSOR_PATH", icons)
	require.NoError(t, installTo(filepath.Join(icons, ThemeName)))

	arrow := Load(ThemeName, "left_ptr", 30) // an alias, at a size between two that are drawn
	require.Len(t, arrow, 1)
	assert.Equal(t, 32, arrow[0].Size)

	assert.Len(t, Load(ThemeName, "wait", 24), spinFrames)
	assert.Nil(t, Load(ThemeName, "no-such-cursor", 24))

	// a theme can get its cursors from another
	child := filepath.Join(icons, "Child")
	require.NoError(t, os.MkdirAll(child, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(child, "index.theme"),
		[]byte("[Icon Theme]\nInherits=Missing,"+ThemeName+"\n"), 0o644))
	assert.Len(t, Load("Child", "pointer", 24), 1)

	assert.Equal(t, []string{ThemeName}, Themes()) // Child has no cursors of its own
	assert.Equal(t, image.Rect(0, 0, 32, 32), arrow[0].RGBA().Bounds())

	// installing again leaves an up to date theme alone
	marker := filepath.Join(icons, ThemeName, "cursors", "marker")
	require.NoError(t, os.WriteFile(marker, nil, 0o644))
	require.NoError(t, installTo(filepath.Join(icons, ThemeName)))
	assert.FileExists(t, marker)
}

// TestContactSheet draws every cursor to the file named by CURSOR_SHEET, for
// looking over the theme when changing it.
func TestContactSheet(t *testing.T) {
	path := os.Getenv("CURSOR_SHEET")
	if path == "" {
		t.Skip("CURSOR_SHEET is not set")
	}

	const cell, cols = 144, 7
	shown := []int{96, 32, 24}
	rows := (len(designs) + cols - 1) / cols
	sheet := image.NewNRGBA(image.Rect(0, 0, cols*cell*2, rows*cell))
	for i := range sheet.Pix {
		sheet.Pix[i] = 0xff
	}
	for y := 0; y < rows*cell; y++ { // the right half is dark
		for x := cols * cell; x < cols*cell*2; x++ {
			sheet.SetNRGBA(x, y, color.NRGBA{R: 0x20, G: 0x24, B: 0x2a, A: 0xff})
		}
	}

	for i, d := range designs {
		for half := 0; half < 2; half++ {
			left := (i%cols)*cell + half*cols*cell
			top := (i / cols) * cell
			for _, size := range shown {
				img, err := d.render(3, size)
				require.NoError(t, err)
				x0, y0 := left+4, top+4
				if size != 96 {
					x0, y0 = left+104, top+4+(size-24)*5
				}
				for p, pix := range img.Pixels {
					a := pix >> 24
					if a == 0 {
						continue
					}
					x, y := x0+p%size, y0+p/size
					under := sheet.NRGBAAt(x, y)
					mix := func(c uint32, u uint8) uint8 { return uint8(c + uint32(u)*(255-a)/255) }
					sheet.SetNRGBA(x, y, color.NRGBA{
						R: mix(pix>>16&0xff, under.R), G: mix(pix>>8&0xff, under.G), B: mix(pix&0xff, under.B), A: 0xff,
					})
				}
			}
		}
	}

	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, sheet))
	require.NoError(t, f.Close())
}
