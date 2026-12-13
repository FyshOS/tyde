package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"fyne.io/fyne/v2"
	"fyshos.com/tyde"
	wmTest "fyshos.com/tyde/test"
)

type heldWM struct {
	tyde.WindowManager
	wins []tyde.Window
}

func (w *heldWM) Windows() []tyde.Window {
	return w.wins
}

type heldWindow struct {
	*wmTest.Window
}

func (heldWindow) Held() bool {
	return true
}

func TestSetDesktop_CarriesHeldWindow(t *testing.T) {
	l := &desktop{screens: wmTest.NewScreensProvider(&tyde.Screen{
		Name: "Screen0", Width: 2000, Height: 1000, Scale: 1.0,
	}), settings: wmTest.NewSettings(), moduleCache: []tyde.Module{}}

	left := wmTest.NewWindow("left")
	left.Move(fyne.NewPos(10, 20))
	held := heldWindow{wmTest.NewWindow("held")}
	held.Move(fyne.NewPos(30, 40))
	l.wm = &heldWM{wins: []tyde.Window{held, left}}

	l.setDesktop(1, false)

	assert.Equal(t, 0, left.Desktop())
	assert.Equal(t, fyne.NewPos(10, -980), left.Position())
	assert.Equal(t, 1, held.Desktop())
	assert.Equal(t, fyne.NewPos(30, 40), held.Position())
}
