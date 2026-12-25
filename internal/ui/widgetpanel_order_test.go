package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	wmTest "fyshos.com/tyde/test"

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

func TestWidgetPanel_ReloadModulesLaysOut(t *testing.T) {
	test.NewTempApp(t)
	desk := wmTest.NewDesktop()
	desk.Settings().(*wmTest.Settings).SetNarrowWidgetPanel(true)

	block := func(name string) *statusModule {
		r := canvas.NewRectangle(color.Black)
		r.SetMinSize(fyne.NewSize(20, 100))
		return &statusModule{name, r}
	}

	p := newWidgetPanel(desk)
	w := test.NewWindow(p)
	defer w.Close()
	w.Resize(fyne.NewSize(36, 700))
	assert.Zero(t, p.topModules.Size().Height)

	// modules turned on later are given room, and what is below them moves
	notificationsAt := p.notifications.Position().Y
	accountAt := p.account.Position().Y
	p.reloadModules([]tyde.Module{block(desktops.ModuleName), block("Clipboard")})
	assert.Equal(t, float32(100), p.topModules.Size().Height)
	assert.Equal(t, float32(100), p.modules.Size().Height)
	assert.Equal(t, notificationsAt+100, p.notifications.Position().Y)
	assert.Equal(t, accountAt, p.account.Position().Y)
	assert.Equal(t, accountAt-theme.Padding(), p.modules.Position().Y+p.modules.Size().Height)

	// and the room is taken back when they are turned off again
	p.reloadModules(nil)
	assert.Zero(t, p.topModules.Size().Height)
	assert.Equal(t, notificationsAt, p.notifications.Position().Y)
}
