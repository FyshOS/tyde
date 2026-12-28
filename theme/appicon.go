package theme

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"regexp"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
)

var (
	svgPaint = regexp.MustCompile(`(?i)\b((?:fill|stroke|[a-z-]*color)\s*(?:=\s*["']|:)\s*)([^"';]+)`)
	svgRoot  = regexp.MustCompile(`<svg\b`)

	appIcons sync.Map // resource name to *appIcon
)

// ThemedAppIcon returns a version of an application icon that follows the current theme where that is possible.
// Vector icons drawn only in greys, or in no more than two colours, are mapped onto the theme background
// and foreground colours. Any other resource, or one that is already themed, is returned as it was passed.
func ThemedAppIcon(res fyne.Resource) fyne.Resource {
	if res == nil || !strings.EqualFold(pathExt(res.Name()), ".svg") {
		return res
	}
	if _, ok := res.(fyne.ThemedResource); ok {
		return res // already follows the theme
	}

	found, ok := appIcons.Load(res.Name())
	if !ok || found.(*appIcon).source != res {
		found = newAppIcon(res)
		appIcons.Store(res.Name(), found)
	}

	if icon := found.(*appIcon); !icon.plain {
		return icon
	}
	return res
}

func pathExt(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i:]
	}
	return ""
}

// appIcon is a vector icon whose paint colours are replaced with ones from the current theme.
// The colour of the top left pixel is its "paper", drawn in the theme background, and the colour
// furthest from that is its "ink", drawn in the theme foreground. Greys between them are blended.
type appIcon struct {
	source     fyne.Resource
	plain      bool // the colours can not be mapped, so the source is used as it is
	paper, ink color.NRGBA
	fillRoot   bool // shapes rely on the default black fill, so it must be set on the root element

	lock           sync.Mutex
	cachedFG       color.Color
	cachedBG       color.Color
	cachedContents []byte
}

func newAppIcon(res fyne.Resource) *appIcon {
	src := res.Content()
	palette, ok := svgPalette(src)
	if !ok {
		return &appIcon{source: res, plain: true}
	}
	fillRoot := svgUsesDefaultFill(src)
	if fillRoot {
		palette = appendColor(palette, color.NRGBA{A: 0xff})
	}
	if len(palette) == 0 || (len(palette) > 2 && !allGrey(palette)) {
		return &appIcon{source: res, plain: true}
	}

	icon := &appIcon{source: res, fillRoot: fillRoot}
	icon.ink = palette[0]
	if len(palette) == 1 {
		icon.paper = icon.ink // nothing to contrast with, so it is all drawn as foreground
		return icon
	}

	corner, opaque := svgCornerColor(src)
	icon.paper = palette[0]
	for _, c := range palette[1:] {
		if opaque {
			if colorDistance(c, corner) < colorDistance(icon.paper, corner) {
				icon.paper = c
			}
		} else if luminance(c) > luminance(icon.paper) {
			icon.paper = c
		}
	}
	icon.ink = icon.paper
	for _, c := range palette {
		if c == icon.paper {
			continue
		}
		if icon.ink == icon.paper || abs(luminance(c)-luminance(icon.paper)) > abs(luminance(icon.ink)-luminance(icon.paper)) {
			icon.ink = c
		}
	}
	return icon
}

// Name returns the name of the icon this was created from.
func (i *appIcon) Name() string {
	return i.source.Name()
}

// Content returns the vector icon painted in the colours of the current theme.
func (i *appIcon) Content() []byte {
	fg, bg := theme.Color(theme.ColorNameForeground), theme.Color(theme.ColorNameBackground)

	i.lock.Lock()
	defer i.lock.Unlock()
	if i.cachedContents != nil && i.cachedFG == fg && i.cachedBG == bg {
		return i.cachedContents
	}

	i.cachedFG, i.cachedBG = fg, bg
	i.cachedContents = i.paint(toNRGBA(fg), toNRGBA(bg))
	return i.cachedContents
}

func (i *appIcon) paint(fg, bg color.NRGBA) []byte {
	out := svgPaint.ReplaceAllFunc(i.source.Content(), func(match []byte) []byte {
		parts := svgPaint.FindSubmatch(match)
		c, ok := parseSVGColor(string(parts[2]))
		if !ok {
			return match
		}
		return append(append([]byte{}, parts[1]...), hexColor(i.themed(c, fg, bg))...)
	})
	if !i.fillRoot {
		return out
	}

	loc := svgRoot.FindIndex(out)
	if loc == nil {
		return out
	}
	fill := ` fill="` + hexColor(i.themed(color.NRGBA{A: 0xff}, fg, bg)) + `"`
	return append(out[:loc[1]:loc[1]], append([]byte(fill), out[loc[1]:]...)...)
}

// themed returns the theme colour to use in place of an icon colour.
func (i *appIcon) themed(c, fg, bg color.NRGBA) color.NRGBA {
	if i.ink == i.paper || c == i.ink {
		return fg
	}
	if c == i.paper {
		return bg
	}

	span := luminance(i.ink) - luminance(i.paper)
	if span == 0 {
		return fg
	}
	t := (luminance(c) - luminance(i.paper)) / span
	t = max(0, min(1, t))
	blend := func(from, to uint8) uint8 {
		return uint8(float64(from) + (float64(to)-float64(from))*t + 0.5)
	}
	return color.NRGBA{R: blend(bg.R, fg.R), G: blend(bg.G, fg.G), B: blend(bg.B, fg.B), A: 0xff}
}

// svgPalette lists the distinct colours that an SVG paints with.
// It reports false if there is a colour that could not be understood.
func svgPalette(src []byte) ([]color.NRGBA, bool) {
	var palette []color.NRGBA
	for _, match := range svgPaint.FindAllSubmatch(src, -1) {
		value := strings.ToLower(strings.TrimSpace(string(match[2])))
		switch {
		case value == "none", value == "inherit", value == "transparent", strings.HasPrefix(value, "url("):
			continue
		}

		c, ok := parseSVGColor(value)
		if !ok {
			return nil, false
		}
		palette = appendColor(palette, c)
	}
	return palette, true
}

// svgUsesDefaultFill reports whether any shape has no fill of its own or from a parent, so is drawn in black.
func svgUsesDefaultFill(src []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(src))
	dec.Strict = false
	var filled []bool
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}

		switch el := tok.(type) {
		case xml.StartElement:
			if el.Name.Local == "style" {
				return false // fills may come from a stylesheet, which is not followed here
			}

			set := len(filled) > 0 && filled[len(filled)-1]
			for _, attr := range el.Attr {
				switch attr.Name.Local {
				case "fill":
					set = true
				case "style":
					set = set || strings.Contains(attr.Value, "fill:")
				}
			}
			filled = append(filled, set)

			switch el.Name.Local {
			case "path", "rect", "circle", "ellipse", "polygon", "text":
				if !set {
					return true
				}
			}
		case xml.EndElement:
			if len(filled) > 0 {
				filled = filled[:len(filled)-1]
			}
		}
	}
}

// svgCornerColor draws the SVG and returns the colour of its top left pixel, reporting false if it is not opaque.
func svgCornerColor(src []byte) (c color.NRGBA, opaque bool) {
	const size = 32
	defer func() {
		if r := recover(); r != nil {
			opaque = false
		}
	}()

	icon, err := oksvg.ReadReplacingCurrentColor(bytes.NewReader(src), "#000000")
	if err != nil {
		return c, false
	}
	icon.SetTarget(0, 0, size, size)
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	scanner := rasterx.NewScannerGV(size, size, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(size, size, scanner), 1)

	pix := img.RGBAAt(0, 0)
	if pix.A < 0xf0 {
		return c, false
	}
	return color.NRGBA{R: pix.R, G: pix.G, B: pix.B, A: 0xff}, true
}

func parseSVGColor(value string) (color.NRGBA, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "black", "currentcolor":
		return color.NRGBA{A: 0xff}, true
	case "white":
		return color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, true
	}

	if !strings.HasPrefix(value, "#") {
		return color.NRGBA{}, false
	}
	hex := value[1:]
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return color.NRGBA{}, false
	}

	c := color.NRGBA{A: 0xff}
	if _, err := fmt.Sscanf(hex, "%02x%02x%02x", &c.R, &c.G, &c.B); err != nil {
		return color.NRGBA{}, false
	}
	return c, true
}

func appendColor(palette []color.NRGBA, c color.NRGBA) []color.NRGBA {
	for _, have := range palette {
		if have == c {
			return palette
		}
	}
	return append(palette, c)
}

func allGrey(palette []color.NRGBA) bool {
	const tolerance = 8
	for _, c := range palette {
		if abs(float64(c.R)-float64(c.G)) > tolerance || abs(float64(c.G)-float64(c.B)) > tolerance {
			return false
		}
	}
	return true
}

func luminance(c color.NRGBA) float64 {
	return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
}

func colorDistance(a, b color.NRGBA) float64 {
	return abs(float64(a.R)-float64(b.R)) + abs(float64(a.G)-float64(b.G)) + abs(float64(a.B)-float64(b.B))
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func toNRGBA(c color.Color) color.NRGBA {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	n.A = 0xff
	return n
}

func hexColor(c color.NRGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}
