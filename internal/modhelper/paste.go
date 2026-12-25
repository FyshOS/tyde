package modhelper

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
	"github.com/BurntSushi/xgb/xtest"

	"fyshos.com/tyde"
)

const (
	// pasteSettle is how long to let the desktop finish putting away whatever
	// the user picked from (a menu, the emoji picker) before pasting. Closing
	// it hands the keyboard focus back to a window, and that must not land
	// after ours.
	pasteSettle = 120 * time.Millisecond
	// focusSettle gives the application time to notice that it has the focus,
	// as some toolkits ignore key presses that arrive before they know.
	focusSettle = 40 * time.Millisecond

	keyControl xproto.Keysym = 0xffe3 // Control_L
	keyShift   xproto.Keysym = 0xffe1 // Shift_L
	keyV       xproto.Keysym = 'v'
)

// xWindow is the part of a managed X11 window that pasting needs: the id of
// the client window that key events are delivered to.
type xWindow interface {
	ChildID() xproto.Window
}

// PasteTarget returns the window the user is working in, for a later PasteInto,
// or nil if there is none. Ask before showing anything that takes the keyboard
// focus, as that is what this goes by.
func PasteTarget() tyde.Window {
	desk := tyde.Instance()
	if desk == nil || desk.WindowManager() == nil {
		return nil
	}

	// Clicking on the desktop's own panels can leave no window focused, in
	// which case the topmost one on show is what the user was last using.
	var top tyde.Window
	current := desk.Desktop()
	for _, win := range desk.WindowManager().Windows() {
		if win.Iconic() || (win.Desktop() != current && !win.Pinned()) {
			continue
		}
		if win.Focused() {
			return win
		}
		if top == nil {
			top = win
		}
	}
	return top
}

// PasteInto pastes the clipboard into a window, as if the user had gone back
// to it and pressed the paste shortcut. Put the content on the clipboard and
// close what the user picked it from first. This waits for the desktop to
// settle, so must not be called on the UI thread.
func PasteInto(win tyde.Window) error {
	if win == nil {
		return errors.New("no window to paste into")
	}
	x, ok := win.(xWindow)
	if !ok {
		return errors.New("pasting into a window needs an X11 desktop")
	}

	time.Sleep(pasteSettle)
	win.Focus()

	conn, err := xgb.NewConn()
	if err != nil {
		return fmt.Errorf("no X display to paste on: %w", err)
	}
	defer conn.Close()

	return pasteKeys(conn, x.ChildID(), pastesWithShift(win.Properties().Class()))
}

// pasteKeys gives a window the keyboard focus and presses Ctrl+V for it, or
// Ctrl+Shift+V if asked.
func pasteKeys(conn *xgb.Conn, target xproto.Window, shift bool) error {
	if err := xtest.Init(conn); err != nil {
		return fmt.Errorf("XTEST extension unavailable: %w", err)
	}
	setup := xproto.Setup(conn)
	if setup == nil || len(setup.Roots) == 0 {
		return errors.New("x11 server reported no screens")
	}
	root := setup.DefaultScreen(conn).Root

	count := int(setup.MaxKeycode) - int(setup.MinKeycode) + 1
	mapping, err := xproto.GetKeyboardMapping(conn, setup.MinKeycode, byte(count)).Reply()
	if err != nil {
		return fmt.Errorf("could not read the keyboard mapping: %w", err)
	}

	syms := []xproto.Keysym{keyControl, keyV}
	if shift {
		syms = []xproto.Keysym{keyControl, keyShift, keyV}
	}
	codes := make([]xproto.Keycode, len(syms))
	for i, sym := range syms {
		code, found := keycodeFor(sym, setup.MinKeycode, int(mapping.KeysymsPerKeycode), mapping.Keysyms)
		if !found {
			return errors.New("the keyboard layout has no key to paste with")
		}
		codes[i] = code
	}

	// Fake keys go to whichever window has the focus, so make sure of it. This
	// shares a connection with the key presses so they cannot overtake it.
	err = xproto.SetInputFocusChecked(conn, xproto.InputFocusPointerRoot, target, xproto.TimeCurrentTime).Check()
	if err != nil {
		return fmt.Errorf("could not focus the window to paste into: %w", err)
	}
	time.Sleep(focusSettle)

	var failed error
	for _, code := range codes {
		if err := xtest.FakeInputChecked(conn, xproto.KeyPress, byte(code), 0, root, 0, 0, 0).Check(); err != nil {
			failed = fmt.Errorf("could not fake a key press: %w", err)
		}
	}
	// Whatever went down comes back up, or the user is left with Ctrl held.
	for i := len(codes) - 1; i >= 0; i-- {
		xtest.FakeInputChecked(conn, xproto.KeyRelease, byte(codes[i]), 0, root, 0, 0, 0).Check()
	}
	return failed
}

// keycodeFor finds the key carrying a keysym in a keyboard mapping. A key that
// has it unshifted is preferred, but any level will do: the keys wanted here
// are pressed for the shortcut they make with Ctrl, not for what they type, and
// on a layout without Latin letters "v" is only found on a second group.
func keycodeFor(sym xproto.Keysym, first xproto.Keycode, per int, keysyms []xproto.Keysym) (xproto.Keycode, bool) {
	if per <= 0 {
		return 0, false
	}

	for level := 0; level < per; level++ {
		for k := 0; (k+1)*per <= len(keysyms); k++ {
			if keysyms[k*per+level] == sym {
				return xproto.Keycode(int(first) + k), true
			}
		}
	}
	return 0, false
}

// pastesWithShift reports whether a window of this class is a terminal, where
// Ctrl+V means something else and paste is Ctrl+Shift+V.
func pastesWithShift(class []string) bool {
	for _, name := range class {
		name = strings.ToLower(name)
		if strings.Contains(name, "term") {
			return true
		}
		switch name {
		case "konsole", "yakuake", "kitty", "alacritty", "tilix", "guake", "tilda", "ghostty", "foot":
			return true
		}
	}
	return false
}
