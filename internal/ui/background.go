package ui

import (
	"bytes"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"  // register decoders so RenderWallpaper can read any wallpaper
	_ "image/jpeg" // ...
	_ "image/png"  // ...
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/template"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/software"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/FyshOS/backgrounds"
	"github.com/FyshOS/backgrounds/abstract"
	xdraw "golang.org/x/image/draw"

	"fyshos.com/tyde"
)

const abstractPrefix = "abstract:"

type background struct {
	widget.BaseWidget

	wallpaper *fyne.Container // holds the current wallpaper so it can be rebuilt live
}

func (b *background) CreateRenderer() fyne.WidgetRenderer {
	b.wallpaper = container.NewStack(b.loadModules()...)
	return &backgroundRenderer{WidgetRenderer: widget.NewSimpleRenderer(b.wallpaper), bg: b}
}

// backgroundRenderer draws the wallpaper with the screen area modules over it.
type backgroundRenderer struct {
	fyne.WidgetRenderer
	bg *background
}

// Refresh passes a refresh of the desktop on to the screen area modules only.
// The wallpaper is replaced when it changes, and refreshing the one showing
// would load it again, which can be slow and is unnecessary.
func (r *backgroundRenderer) Refresh() {
	for _, overlay := range r.bg.wallpaper.Objects[1:] {
		overlay.Refresh()
	}
}

func (b *background) loadModules() []fyne.CanvasObject {
	objects := []fyne.CanvasObject{loadWallpaper()}

	// Add screen area modules (e.g. desktop files)
	for _, m := range tyde.Instance().Modules() {
		if deskMod, ok := m.(tyde.ScreenAreaModule); ok {
			if wid := deskMod.ScreenAreaWidget(); wid != nil {
				objects = append(objects, wid)
			}
		}
	}

	return objects
}

// updateBackground rebuilds the background content - the wallpaper and the
// screen area module overlays.
func (b *background) updateBackground(_ string) {
	if b.wallpaper != nil {
		b.wallpaper.Objects = b.loadModules()
		b.wallpaper.Refresh()
	}
}

// updateWallpaper replaces just the wallpaper, keeping the screen area module
// overlays that are showing.
func (b *background) updateWallpaper() {
	if b.wallpaper != nil {
		b.wallpaper.Objects[0] = loadWallpaper()
		b.wallpaper.Refresh()
	}
}

func loadWallpaper() fyne.CanvasObject {
	path := ""
	fill := ""
	colorHex := ""
	inst := tyde.Instance()
	if inst != nil {
		path = inst.Settings().Background()
		fill = inst.Settings().BackgroundFill()
		colorHex = inst.Settings().BackgroundColor()
	}

	if path != "" {
		if stat, err := os.Stat(path); err == nil && stat.Mode().IsRegular() {
			img := canvas.NewImageFromFile(path)
			img.ScaleMode = canvas.ImageScaleFastest
			img.FillMode = backgroundFillMode(fill)

			bg := canvas.NewRectangle(ParseHexColor(colorHex))
			return container.NewStack(bg, img)
		}
	}

	set := fyne.CurrentApp().Settings()
	return BundledBackground(path).Load(set.Theme(), set.ThemeVariant())
}

// abstractBackgroundKey returns the background setting that selects a.
func abstractBackgroundKey(a *abstract.Abstract) string {
	return abstractPrefix + strings.TrimPrefix(a.Name(), "Abstract ")
}

// BundledBackground returns the bundled wallpaper that the background setting
// names: one of the abstract designs, or otherwise the wallpaper of the current
// theme, which is the FyshOS default for a theme that does not bring its own.
func BundledBackground(setting string) backgrounds.Background {
	if strings.HasPrefix(setting, abstractPrefix) {
		for _, a := range abstract.All() {
			if abstractBackgroundKey(a) == setting {
				return a
			}
		}
	}

	name := fyne.CurrentApp().Preferences().StringWithFallback("currentTheme", themeNameDefault)
	if bg := loadThemeBackground(name); bg != nil {
		return bg
	}
	return backgrounds.Default()
}

// themeBackgroundFiles lists the wallpaper a theme directory can hold, the
// first one found being used.
var themeBackgroundFiles = []string{"background.svg", "background.png", "background.jpg", "background.jpeg"}

// loadThemeBackground returns the wallpaper in the directory of the named theme,
// or nil if it has none. Bundled themes are preferred over ones the user added.
func loadThemeBackground(name string) *themeBackground {
	for _, file := range themeBackgroundFiles {
		if data, err := bundledThemes.ReadFile("themes/" + name + "/" + file); err == nil {
			return &themeBackground{name: name, file: file, data: data}
		}
	}

	custom := filepath.Join(fyne.CurrentApp().Storage().RootURI().Path(), "themes", name)
	for _, file := range themeBackgroundFiles {
		if data, err := os.ReadFile(filepath.Join(custom, file)); err == nil {
			return &themeBackground{name: name, file: file, data: data}
		}
	}
	return nil
}

// themeBackground is the wallpaper that a theme provides, vector or bitmap.
// An SVG can take its colors from the current theme.
// These template functions are offered for that, the colours being returned as
// "#rrggbb":
//
//	{{color "background"}}              a theme colour, by its Fyne name
//	{{mix "background" "primary" 0.4}}  the first colour, 40% of the way to the second
//	{{if dark}}...{{else}}...{{end}}    whether the dark variant is showing
type themeBackground struct {
	name string
	file string // the name of the file in the theme directory
	data []byte
}

// Name returns a string representation of this design
func (b *themeBackground) Name() string {
	return "Theme " + b.name
}

// Load returns a background image, coloured for the given theme and variant
// if it is an SVG.
func (b *themeBackground) Load(t fyne.Theme, v fyne.ThemeVariant) fyne.CanvasObject {
	name, data := "theme-"+b.name+"-"+b.file, b.data
	if filepath.Ext(b.file) == ".svg" {
		data = b.render(t, v)
		// Images are cached by resource name, so it has to change with the colours.
		name = fmt.Sprintf("theme-%s-%08x.svg", b.name, crc32.ChecksumIEEE(data))
	}

	img := canvas.NewImageFromResource(fyne.NewStaticResource(name, data))
	img.FillMode = canvas.ImageFillCover
	img.ScaleMode = canvas.ImageScaleFastest
	return img
}

// render fills in the theme colours that the SVG asks for, returning it
// untouched if it is not a valid template.
func (b *themeBackground) render(t fyne.Theme, v fyne.ThemeVariant) []byte {
	themed := func(name string) color.NRGBA {
		return color.NRGBAModel.Convert(t.Color(fyne.ThemeColorName(name), v)).(color.NRGBA)
	}
	hex := func(c color.NRGBA) string {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}

	tmpl, err := template.New(b.name).Funcs(template.FuncMap{
		"dark": func() bool {
			return v == theme.VariantDark
		},
		"color": func(name string) string {
			return hex(themed(name))
		},
		"mix": func(from, to string, amount float64) string {
			a, z := themed(from), themed(to)
			blend := func(x, y uint8) uint8 {
				return uint8(math.Round(float64(x) + (float64(y)-float64(x))*amount))
			}
			return hex(color.NRGBA{R: blend(a.R, z.R), G: blend(a.G, z.G), B: blend(a.B, z.B)})
		},
	}).Parse(string(b.data))
	if err != nil {
		return b.data
	}

	var out bytes.Buffer
	if err = tmpl.Execute(&out, nil); err != nil {
		return b.data
	}
	return out.Bytes()
}

// IsBundledBackground reports whether the background setting names a bundled
// wallpaper instead of an image file.
func IsBundledBackground(setting string) bool {
	return setting == "" || strings.HasPrefix(setting, abstractPrefix)
}

// RenderWallpaper returns the current wallpaper as an opaque image of the given
// pixel size, with the configured background colour and fill mode as loadWallpaper
// shows it. It is used for the root window and for a desktop that has not been
// captured live, by the cube transition and the desktop overview. It returns nil
// if there is no desktop to draw for.
func RenderWallpaper(w, h int) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	inst := tyde.Instance()
	if inst == nil {
		return nil
	}

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := ParseHexColor(inst.Settings().BackgroundColor())
	draw.Draw(out, out.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	src, fill := wallpaperSource(inst.Settings())
	if src == nil {
		return out
	}

	dst := wallpaperRect(src.Bounds(), w, h, fill)
	if dst.Size() == src.Bounds().Size() {
		draw.Draw(out, dst, src, src.Bounds().Min, draw.Over) // nothing to scale
		return out
	}
	xdraw.CatmullRom.Scale(out, dst, src, src.Bounds(), draw.Over, nil)
	return out
}

// wallpaperSource returns the decoded wallpaper, mirroring loadWallpaper.
func wallpaperSource(set tyde.DeskSettings) (image.Image, string) {
	path := set.Background()
	if !IsBundledBackground(path) {
		if img := cachedWallpaper("file:"+path, func() image.Image {
			return decodeWallpaper(func() (io.ReadCloser, error) {
				return os.Open(path)
			})
		}); img != nil {
			return img, set.BackgroundFill()
		}
	}

	app := fyne.CurrentApp()
	if app == nil {
		return nil, ""
	}
	s := app.Settings()
	img, _ := BundledBackground(path).Load(s.Theme(), s.ThemeVariant()).(*canvas.Image)
	if img == nil || img.Resource == nil {
		return nil, ""
	}

	res := img.Resource
	return cachedWallpaper("res:"+res.Name(), func() image.Image {
		if raster := decodeWallpaper(func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(res.Content())), nil
		}); raster != nil {
			return raster
		}
		return rasteriseWallpaper(img) // a vector design
	}), "Fill"
}

// rasteriseWallpaper paints a bundled vector wallpaper at the size of the
// primary screen, so it can be scaled down like a decoded image file.
func rasteriseWallpaper(img *canvas.Image) image.Image {
	w, h := 1920, 1080
	if inst := tyde.Instance(); inst != nil && inst.Screens() != nil {
		if primary := inst.Screens().Primary(); primary != nil && primary.Width > 0 && primary.Height > 0 {
			w, h = primary.Width, primary.Height
		}
	}

	// A vector image that is not in a window is drawn at twice its size, in case
	// the screen is a dense one, so ask for half the size at twice the scale.
	c := software.NewCanvas()
	c.SetPadded(false) // the wallpaper reaches every edge
	c.SetContent(img)
	c.SetScale(2.0)
	c.Resize(fyne.NewSize(float32(w)/2, float32(h)/2))
	return c.Capture()
}

// wallpaperCache holds the most recently decoded wallpaper.
var wallpaperCache struct {
	sync.Mutex
	key string
	img image.Image
}

// cachedWallpaper returns the image from load(), caching the result under key.
// Returns nil if it cannot be loaded.
func cachedWallpaper(key string, load func() image.Image) image.Image {
	wallpaperCache.Lock()
	defer wallpaperCache.Unlock()
	if wallpaperCache.key == key && wallpaperCache.img != nil {
		return wallpaperCache.img
	}

	img := load()
	if img == nil {
		return nil
	}

	wallpaperCache.key, wallpaperCache.img = key, img
	return img
}

// decodeWallpaper decodes the image from open(), returning nil if it cannot be
// read or decoded.
func decodeWallpaper(open func() (io.ReadCloser, error)) image.Image {
	r, err := open()
	if err != nil {
		return nil
	}
	defer r.Close()
	img, _, err := image.Decode(r)
	if err != nil {
		return nil
	}
	return img
}

// wallpaperRect returns the destination rectangle for the wallpaper within a
// w×h image for the given fill mode, matching backgroundFillMode: Fit scales to
// fit inside (letterboxed), Fill scales to cover (overflow clipped by Scale),
// and the default stretches to the full size.
func wallpaperRect(src image.Rectangle, w, h int, fill string) image.Rectangle {
	sw, sh := src.Dx(), src.Dy()
	if sw <= 0 || sh <= 0 {
		return image.Rect(0, 0, w, h)
	}

	var scale float64
	switch fill {
	case "Fit":
		scale = math.Min(float64(w)/float64(sw), float64(h)/float64(sh))
	case "Fill":
		scale = math.Max(float64(w)/float64(sw), float64(h)/float64(sh))
	default: // Stretch
		return image.Rect(0, 0, w, h)
	}

	dw, dh := int(float64(sw)*scale), int(float64(sh)*scale)
	ox, oy := (w-dw)/2, (h-dh)/2
	return image.Rect(ox, oy, ox+dw, oy+dh)
}

func newBackground() *background {
	ret := &background{}
	ret.ExtendBaseWidget(ret)
	return ret
}

// backgroundFillModes lists the user-facing fill options in display order.
var backgroundFillModes = []string{"Stretch", "Fit", "Fill"}

// backgroundFillMode maps a user-facing fill name to a canvas fill mode.
func backgroundFillMode(name string) canvas.ImageFill {
	switch name {
	case "Fit":
		return canvas.ImageFillContain
	case "Fill":
		return canvas.ImageFillCover
	default: // "Stretch"
		return canvas.ImageFillStretch
	}
}

// ParseHexColor turns a "#rrggbb" or "#rrggbbaa" string into a colour,
// falling back to opaque black for empty or malformed input.
func ParseHexColor(hex string) color.NRGBA {
	c := color.NRGBA{A: 0xff}
	if len(hex) == 0 || hex[0] != '#' {
		return c
	}

	switch len(hex) {
	case 7: // #rrggbb
		_, err := fmt.Sscanf(hex, "#%02x%02x%02x", &c.R, &c.G, &c.B)
		if err != nil {
			return color.NRGBA{A: 0xff}
		}
	case 9: // #rrggbbaa
		_, err := fmt.Sscanf(hex, "#%02x%02x%02x%02x", &c.R, &c.G, &c.B, &c.A)
		if err != nil {
			return color.NRGBA{A: 0xff}
		}
	}
	return c
}

// HexColor formats a colour as a "#rrggbbaa" string for storage.
func HexColor(c color.Color) string {
	r, g, b, a := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x%02x", uint8(r>>8), uint8(g>>8), uint8(b>>8), uint8(a>>8))
}
