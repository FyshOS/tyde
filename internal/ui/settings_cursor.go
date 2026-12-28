package ui

import (
	"image"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"fyshos.com/tyde"
	"fyshos.com/tyde/internal/cursors"
)

// cursorPreviewSize is how big the cursors of a theme are shown in the list.
const cursorPreviewSize = 24

// cursorPreviewNames are the cursors shown for each theme, each under the
// names that newer and older themes have it as.
var cursorPreviewNames = [][]string{
	{"default", "left_ptr"},
	{"pointer", "hand2"},
	{"text", "xterm"},
	{"move", "fleur"},
	{"ew-resize", "sb_h_double_arrow"},
	{"wait", "watch"},
}

// cursorPreviews loads the cursors that show what a theme looks like. One that
// the theme does not have is nil.
func cursorPreviews(theme string, size int) []image.Image {
	previews := make([]image.Image, len(cursorPreviewNames))
	for i, names := range cursorPreviewNames {
		for _, name := range names {
			if frames := cursors.Load(theme, name, size); frames != nil {
				previews[i] = frames[0].RGBA()
				break
			}
		}
	}
	return previews
}

func (d *settingsUI) loadCursorScreen() fyne.CanvasObject {
	// our own theme is offered even if another has been in use since install
	if err := cursors.Install(); err != nil {
		fyne.LogError("Could not install cursor theme", err)
	}
	themes := cursors.Themes()
	size := int(cursorPreviewSize * tyde.Instance().Screens().Primary().CanvasScale())
	previews := make(map[string][]image.Image)

	list := widget.NewList(
		func() int { return len(themes) },
		func() fyne.CanvasObject {
			images := container.NewHBox()
			for range cursorPreviewNames {
				img := &canvas.Image{FillMode: canvas.ImageFillContain}
				img.SetMinSize(fyne.NewSquareSize(cursorPreviewSize))
				images.Add(img)
			}
			return container.NewBorder(nil, nil, nil, images, widget.NewLabel(""))
		},
		func(id widget.ListItemID, item fyne.CanvasObject) {
			name := themes[id]
			if _, ok := previews[name]; !ok {
				previews[name] = cursorPreviews(name, size)
			}

			row := item.(*fyne.Container)
			row.Objects[0].(*widget.Label).SetText(name)
			for i, img := range row.Objects[1].(*fyne.Container).Objects {
				img.(*canvas.Image).Image = previews[name][i]
				img.Refresh()
			}
		})
	list.Select(slices.Index(themes, d.settings.CursorTheme()))
	list.OnSelected = func(id widget.ListItemID) {
		d.settings.setCursorTheme(themes[id])
	}

	note := widget.NewLabel("Apps that are already open keep the cursor they started with. " +
		"The desktop's own panels and menus change the next time you log in.")
	note.Wrapping = fyne.TextWrapWord
	return container.NewBorder(nil, note, nil, nil, list)
}
