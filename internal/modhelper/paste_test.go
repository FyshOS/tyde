package modhelper

import (
	"testing"

	"github.com/BurntSushi/xgb/xproto"
	"github.com/stretchr/testify/assert"
)

func TestKeycodeFor(t *testing.T) {
	// three keys of two levels starting at keycode 8: "a A", "Cyrillic_em v", "v V"
	syms := []xproto.Keysym{'a', 'A', 0x6cd, 'v', 'v', 'V'}

	code, ok := keycodeFor('a', 8, 2, syms)
	assert.True(t, ok)
	assert.Equal(t, xproto.Keycode(8), code)

	code, ok = keycodeFor('v', 8, 2, syms)
	assert.True(t, ok)
	assert.Equal(t, xproto.Keycode(10), code, "prefers the key that has it unshifted")

	code, ok = keycodeFor('v', 8, 2, syms[:4])
	assert.True(t, ok)
	assert.Equal(t, xproto.Keycode(9), code, "but takes it from another level if it must")

	_, ok = keycodeFor('z', 8, 2, syms)
	assert.False(t, ok)
	_, ok = keycodeFor('a', 8, 0, syms)
	assert.False(t, ok)
}

func TestPastesWithShift(t *testing.T) {
	assert.True(t, pastesWithShift([]string{"gnome-terminal-server", "Gnome-terminal"}))
	assert.True(t, pastesWithShift([]string{"xfce4-terminal", "Xfce4-terminal"}))
	assert.True(t, pastesWithShift([]string{"fyneterm"}))
	assert.True(t, pastesWithShift([]string{"kitty", "kitty"}))
	assert.True(t, pastesWithShift([]string{"Alacritty"}))

	assert.False(t, pastesWithShift([]string{"Navigator", "firefox"}))
	assert.False(t, pastesWithShift([]string{"gedit", "Gedit"}))
	assert.False(t, pastesWithShift(nil))
}

func TestPasteInto_NoWindow(t *testing.T) {
	assert.Error(t, PasteInto(nil))
}

func TestPasteTarget_NoDesktop(t *testing.T) {
	assert.Nil(t, PasteTarget())
}
