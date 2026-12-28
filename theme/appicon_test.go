package theme

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	_ "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/stretchr/testify/assert"
)

const tileSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16">
  <rect width="16" height="16" fill="#424242"/>
  <rect x="2" y="2" width="12" height="12" fill="#ffffff"/>
  <g fill="#424242"><rect x="4" y="4" width="8" height="2"/></g>
</svg>`

func themedColors() (fg, bg string) {
	return hexColor(toNRGBA(theme.Color(theme.ColorNameForeground))), hexColor(toNRGBA(theme.Color(theme.ColorNameBackground)))
}

func TestThemedAppIcon_TwoColors(t *testing.T) {
	fyne.CurrentApp().Settings().SetTheme(&testTheme{Theme: theme.DefaultTheme(), fg: color.White})
	icon := ThemedAppIcon(fyne.NewStaticResource("tile.svg", []byte(tileSVG)))
	fg, bg := themedColors()
	assert.NotEqual(t, fg, bg)

	// the colour in the corner is the background, the other one the foreground
	content := string(icon.Content())
	assert.Contains(t, content, `<rect width="16" height="16" fill="`+bg+`"/>`)
	assert.Contains(t, content, `<rect x="2" y="2" width="12" height="12" fill="`+fg+`"/>`)
	assert.Contains(t, content, `<g fill="`+bg+`">`)

	fyne.CurrentApp().Settings().SetTheme(&testTheme{Theme: theme.DefaultTheme(), fg: color.Black})
	fg2, _ := themedColors()
	assert.NotEqual(t, fg, fg2)
	assert.Contains(t, string(icon.Content()), `width="12" height="12" fill="`+fg2+`"/>`)
}

func TestThemedAppIcon_Greys(t *testing.T) {
	fyne.CurrentApp().Settings().SetTheme(&testTheme{Theme: theme.DefaultTheme(), fg: color.White})
	src := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16">
  <path d="M2 2h12v12h-12z"/>
  <path d="M4 4h8v8h-8z" style="fill:#808080"/>
  <path d="M6 6h4v4h-4z" fill="#fff"/>
</svg>`
	icon := ThemedAppIcon(fyne.NewStaticResource("greys.svg", []byte(src)))
	fg, bg := themedColors()

	// nothing opaque in the corner, so the lightest is the background and the default black fill the foreground
	content := string(icon.Content())
	assert.Contains(t, content, `<svg fill="`+fg+`"`)
	assert.Contains(t, content, `fill="`+bg+`"/>`)
	assert.NotContains(t, content, "#808080")
	assert.NotContains(t, content, "fill:"+fg)
	assert.NotContains(t, content, "fill:"+bg)
}

func TestThemedAppIcon_Unchanged(t *testing.T) {
	colourful := fyne.NewStaticResource("colourful.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16">
  <rect width="16" height="8" fill="#ff0000"/><rect y="8" width="16" height="8" fill="#00ff00"/>
  <circle cx="8" cy="8" r="2" fill="#0000ff"/></svg>`))
	assert.Same(t, colourful, ThemedAppIcon(colourful))

	unknown := fyne.NewStaticResource("unknown.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1" fill="rgb(1,2,3)"/></svg>`))
	assert.Same(t, unknown, ThemedAppIcon(unknown))

	themed := theme.NewThemedResource(fyne.NewStaticResource("themed.svg", []byte(tileSVG)))
	assert.Same(t, themed, ThemedAppIcon(themed))

	bitmap := fyne.NewStaticResource("icon.png", []byte{1, 2, 3})
	assert.Same(t, bitmap, ThemedAppIcon(bitmap))
	assert.Nil(t, ThemedAppIcon(nil))
}
