package ui

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"github.com/FyshOS/backgrounds"
	"github.com/stretchr/testify/assert"

	wmTest "fyshos.com/tyde/test"
)

// Check the default wallpaper fills our background.
func TestWallpaperSource_Default(t *testing.T) {
	test.NewApp()

	img, fill := wallpaperSource(wmTest.NewSettings())
	assert.NotNil(t, img)
	assert.Equal(t, "Fill", fill) // the default wallpaper always covers the screen
}

// Check configured wallpaper file is drawn, with the configured fill mode.
func TestWallpaperSource_File(t *testing.T) {
	test.NewApp()

	set := wmTest.NewSettings()
	set.SetBackground(writeTestWallpaper(t))
	set.SetBackgroundFill("Fit")

	img, fill := wallpaperSource(set)
	assert.NotNil(t, img)
	assert.Equal(t, image.Rect(0, 0, 4, 3), img.Bounds())
	assert.Equal(t, "Fit", fill)
}

// An unreadable wallpaper file falls back to the default rather than to nothing.
func TestWallpaperSource_MissingFile(t *testing.T) {
	test.NewApp()

	set := wmTest.NewSettings()
	set.SetBackground(filepath.Join(t.TempDir(), "not-there.png"))

	img, _ := wallpaperSource(set)
	assert.NotNil(t, img)
}

// RenderWallpaper paints the wallpaper, not just a flat colour fill.
func TestRenderWallpaper_NotBlank(t *testing.T) {
	_ = NewEmbeddedDesktop(test.NewApp(), wmTest.NewAppProvider())

	img := RenderWallpaper(160, 100)
	assert.NotNil(t, img)
	assert.False(t, isUniformImage(img), "wallpaper should be rasterised, not a flat fill")
}

// A vector wallpaper is painted with a pixel for each one of the screen.
func TestRasteriseWallpaper_ScreenSize(t *testing.T) {
	a := test.NewApp()
	desk := NewEmbeddedDesktop(a, wmTest.NewAppProvider())
	a.Preferences().SetString("currentTheme", themeNameSystem)

	img := BundledBackground("").Load(theme.DefaultTheme(), theme.VariantDark).(*canvas.Image)
	primary := desk.Screens().Primary()
	out := rasteriseWallpaper(img)
	assert.Equal(t, image.Pt(primary.Width, primary.Height), out.Bounds().Size())

	// the wallpaper reaches the corner, with no padding around it
	inset := int(theme.Padding()) * 4
	assert.Equal(t, out.At(inset, inset), out.At(0, 0))
	assert.NotEqual(t, color.NRGBAModel.Convert(theme.Color(theme.ColorNameBackground)), color.NRGBAModel.Convert(out.At(0, 0)))
}

// A theme change replaces the wallpaper but keeps the module overlays showing,
// so that modules are not asked for a second widget for the same screen.
func TestBackground_UpdateWallpaperKeepsModules(t *testing.T) {
	_ = NewEmbeddedDesktop(test.NewApp(), wmTest.NewAppProvider())

	overlay := canvas.NewRectangle(color.Transparent)
	oldWallpaper := loadWallpaper()
	bg := &background{wallpaper: container.NewStack(oldWallpaper, overlay)}

	bg.updateWallpaper()
	assert.Len(t, bg.wallpaper.Objects, 2)
	assert.NotSame(t, oldWallpaper, bg.wallpaper.Objects[0])
	assert.Same(t, overlay, bg.wallpaper.Objects[1])
}

// Refreshing the desktop, as each desktop switch does, must not reload the
// wallpaper, but the module overlays still have to hear about it.
func TestBackground_RefreshKeepsWallpaper(t *testing.T) {
	_ = NewEmbeddedDesktop(test.NewApp(), wmTest.NewAppProvider())

	bg := newBackground()
	w := test.NewWindow(bg)
	defer w.Close()

	wallpaper, overlay := &refreshCounter{}, &refreshCounter{}
	bg.wallpaper.Objects = []fyne.CanvasObject{wallpaper, overlay}

	bg.Refresh()
	assert.Zero(t, wallpaper.count)
	assert.Equal(t, 1, overlay.count)
}

// refreshCounter is a canvas object that counts how often it is refreshed.
type refreshCounter struct {
	canvas.Rectangle
	count int
}

func (r *refreshCounter) Refresh() {
	r.count++
}

// writeTestWallpaper saves a small two-tone PNG and returns its path.
func writeTestWallpaper(t *testing.T) string {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for x := 0; x < 4; x++ {
		img.Set(x, 0, color.RGBA{R: 0xff, A: 0xff})
		img.Set(x, 1, color.RGBA{G: 0xff, A: 0xff})
		img.Set(x, 2, color.RGBA{B: 0xff, A: 0xff})
	}

	path := filepath.Join(t.TempDir(), "wallpaper.png")
	f, err := os.Create(path)
	assert.NoError(t, err)
	assert.NoError(t, png.Encode(f, img))
	assert.NoError(t, f.Close())
	return path
}

// isUniformImage reports whether every pixel of img is the same colour, which is
// what a preview looks like when the wallpaper could not be rasterised.
func isUniformImage(img *image.RGBA) bool {
	if len(img.Pix) < 8 {
		return true
	}
	for i := 4; i < len(img.Pix); i += 4 {
		if img.Pix[i] != img.Pix[0] || img.Pix[i+1] != img.Pix[1] ||
			img.Pix[i+2] != img.Pix[2] || img.Pix[i+3] != img.Pix[3] {
			return false
		}
	}
	return true
}

// The background setting names a bundled abstract design by key, with anything
// that is not one falling back to the FyshOS default.
func TestBundledBackground(t *testing.T) {
	test.NewApp()

	assert.Equal(t, "Abstract bars", BundledBackground("abstract:bars").Name())
	assert.Equal(t, backgrounds.Default().Name(), BundledBackground("").Name())
	assert.Equal(t, backgrounds.Default().Name(), BundledBackground("abstract:nope").Name())

	assert.True(t, IsBundledBackground(""))
	assert.True(t, IsBundledBackground("abstract:bars"))
	assert.False(t, IsBundledBackground("/home/me/wall.png"))
}

// A theme that brings its own wallpaper replaces the FyshOS default, and that
// wallpaper is drawn in the colours of the theme and variant it is loaded for.
func TestBundledBackground_Theme(t *testing.T) {
	a := test.NewApp()
	a.Preferences().SetString("currentTheme", themeNameSystem)

	bg := BundledBackground("")
	assert.Equal(t, "Theme system", bg.Name())
	assert.Equal(t, "Abstract bars", BundledBackground("abstract:bars").Name())

	th := theme.DefaultTheme()
	dark := bg.Load(th, theme.VariantDark).(*canvas.Image).Resource
	light := bg.Load(th, theme.VariantLight).(*canvas.Image).Resource
	assert.NotContains(t, string(dark.Content()), "{{")
	assert.Contains(t, string(dark.Content()), HexColor(th.Color(theme.ColorNameBackground, theme.VariantDark))[:7])
	assert.NotEqual(t, dark.Name(), light.Name(), "each colouring needs its own cache entry")

	img, fill := wallpaperSource(wmTest.NewSettings())
	painted := image.NewRGBA(img.Bounds())
	draw.Draw(painted, painted.Bounds(), img, img.Bounds().Min, draw.Src)
	assert.False(t, isUniformImage(painted), "theme wallpaper should be painted")
	assert.Equal(t, "Fill", fill)
}

// A theme can bring a picture for its wallpaper instead of a drawing, which is
// shown as it is whichever variant is in use.
func TestBundledBackground_ThemePicture(t *testing.T) {
	a := test.NewApp()
	a.Preferences().SetString("currentTheme", "neon")

	bg := BundledBackground("")
	assert.Equal(t, "Theme neon", bg.Name())

	th := theme.DefaultTheme()
	dark := bg.Load(th, theme.VariantDark).(*canvas.Image).Resource
	light := bg.Load(th, theme.VariantLight).(*canvas.Image).Resource
	assert.Equal(t, dark.Name(), light.Name())

	img, fill := wallpaperSource(wmTest.NewSettings())
	assert.NotNil(t, img)
	assert.Equal(t, "Fill", fill)
}

// The abstract designs are vector images, so they have to be painted rather
// than decoded for the previews that rasterise the wallpaper.
func TestWallpaperSource_Abstract(t *testing.T) {
	test.NewApp()

	set := wmTest.NewSettings()
	set.SetBackground("abstract:bars")

	img, fill := wallpaperSource(set)
	assert.NotNil(t, img)
	painted := image.NewRGBA(img.Bounds())
	draw.Draw(painted, painted.Bounds(), img, img.Bounds().Min, draw.Src)
	assert.False(t, isUniformImage(painted), "abstract design should be painted")
	assert.Equal(t, "Fill", fill)
}
