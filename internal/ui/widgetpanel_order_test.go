package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/assert"

	"fyshos.com/tyde"
	"fyshos.com/tyde/modules/desktops"
)

type statusModule struct {
	name string
	wid  fyne.CanvasObject
}

func (s *statusModule) Metadata() tyde.ModuleMetadata       { return tyde.ModuleMetadata{Name: s.name} }
func (s *statusModule) Destroy()                            {}
func (s *statusModule) StatusAreaWidget() fyne.CanvasObject { return s.wid }

func TestWidgetPanel_LoadModules(t *testing.T) {
	clip := &statusModule{"Clipboard", widget.NewLabel("clip")}
	desks := &statusModule{desktops.ModuleName, widget.NewLabel("desks")}
	emoji := &statusModule{"Emoji Picker", widget.NewLabel("emoji")}
	none := &statusModule{"Nothing to show", nil}

	w := &widgetPanel{modules: container.NewVBox(), topModules: container.NewVBox()}
	w.loadModules([]tyde.Module{clip, desks, none, emoji})

	assert.Equal(t, []fyne.CanvasObject{desks.wid}, w.topModules.Objects)
	assert.Equal(t, []fyne.CanvasObject{clip.wid, emoji.wid}, w.modules.Objects)

	w.reloadModules([]tyde.Module{emoji})
	assert.Empty(t, w.topModules.Objects)
	assert.Equal(t, []fyne.CanvasObject{emoji.wid}, w.modules.Objects)
}
