// Package clipboard keeps what you copied available after the application you
// copied it from has gone.
//
// On X11 a "copy" stores nothing: the application just announces that it owns
// the CLIPBOARD selection and hands the data over when something pastes. When
// that application exits the clipboard goes with it. This module is the usual
// cure, a clipboard manager: it takes its own copy of the clipboard whenever
// the owner changes, and when the owner disappears it becomes the owner itself
// and answers pastes from that copy.
//
// It also remembers the last few things that were copied. An icon in the widget
// panel and the Super+V keyboard shortcut list them, and choosing one puts it
// back on the clipboard and pastes it into the window you were working in.
package clipboard

import (
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"fyshos.com/tyde"
	"fyshos.com/tyde/internal/modhelper"
)

// ModuleName is the registered name of the clipboard module.
const ModuleName = "Clipboard"

// releaseGrace is how long the manager outlives its last module instance. Tyde
// rebuilds its modules whenever the settings change, and a manager that went
// with the old instance would drop the clipboard it was holding each time.
const releaseGrace = 2 * time.Second

var meta = tyde.ModuleMetadata{
	Name:        ModuleName,
	NewInstance: newClipboard,
}

// The manager is shared between module instances, see releaseGrace.
var (
	sharedLock sync.Mutex
	shared     *manager
	users      int
)

type module struct {
	released bool
	button   *widget.Button
}

func newClipboard() tyde.Module {
	sharedLock.Lock()
	defer sharedLock.Unlock()

	users++
	if shared == nil {
		m, err := newManager()
		if err != nil {
			fyne.LogError("Clipboard contents will not be kept", err)
		} else {
			shared = m
			go m.run()
		}
	}
	return &module{}
}

func (m *module) Metadata() tyde.ModuleMetadata {
	return meta
}

func (m *module) Destroy() {
	sharedLock.Lock()
	defer sharedLock.Unlock()
	if m.released {
		return
	}
	m.released = true
	users--

	time.AfterFunc(releaseGrace, func() {
		sharedLock.Lock()
		defer sharedLock.Unlock()

		if users == 0 && shared != nil {
			shared.close()
			shared = nil
		}
	})
}

// StatusAreaWidget puts a button in the widget panel that lists what was
// copied recently.
func (m *module) StatusAreaWidget() fyne.CanvasObject {
	m.button = &widget.Button{
		Icon: theme.ContentPasteIcon(), Importance: widget.LowImportance,
		OnTapped: m.showHistory,
	}
	return m.button
}

// Shortcuts binds the history to Super+V, the chord Windows uses for the same
// thing: paste, but with a choice.
func (m *module) Shortcuts() map[*tyde.Shortcut]func() {
	return map[*tyde.Shortcut]func(){
		tyde.NewShortcut("Show Clipboard History", fyne.KeyV, tyde.UserModifier): m.showHistoryCentred,
	}
}

// showHistory drops the history down from the widget panel button, as a menu
// for the mouse.
func (m *module) showHistory() {
	desk := tyde.Instance()
	if desk == nil {
		return
	}

	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(m.button)
	desk.ShowMenuAt(m.menu(), pos)
}

// menu lists the history, with the actions bound to paste into the window in
// use right now - so build it before showing anything that takes the focus.
func (m *module) menu() *fyne.Menu {
	sharedLock.Lock()
	mgr := shared
	sharedLock.Unlock()

	var entries []Entry
	if mgr != nil {
		entries = mgr.entries()
	}
	target := modhelper.PasteTarget()

	return historyMenu(entries,
		func(id uint64) { go paste(mgr, id, target) },
		func() { go mgr.forget() })
}

// showHistoryCentred is what the keyboard shortcut calls: the same menu, in
// the middle of the screen as there is no pointer to put it by.
func (m *module) showHistoryCentred() {
	fyne.Do(func() {
		desk := tyde.Instance()
		if desk == nil || desk.Screens() == nil || desk.Screens().Primary() == nil {
			return
		}

		menu := m.menu()
		screen := desk.Screens().Primary()
		scale := screen.CanvasScale()
		size := widget.NewMenu(menu).MinSize()
		desk.ShowMenuAt(menu, fyne.NewPos(
			(float32(screen.Width)/scale-size.Width)/2,
			(float32(screen.Height)/scale-size.Height)/2,
		))
	})
}

// historyMenu lists the remembered copies, most recent first.
func historyMenu(entries []Entry, choose func(id uint64), forget func()) *fyne.Menu {
	if len(entries) == 0 {
		nothing := fyne.NewMenuItem("Nothing copied yet", nil)
		nothing.Disabled = true
		return fyne.NewMenu("", nothing)
	}

	items := make([]*fyne.MenuItem, 0, len(entries)+2)
	for _, e := range entries {
		id := e.ID
		items = append(items, fyne.NewMenuItem(e.Label, func() { choose(id) }))
	}
	items = append(items, fyne.NewMenuItemSeparator(), fyne.NewMenuItem("Clear History", forget))
	return fyne.NewMenu("", items...)
}

// paste puts an earlier copy back on the clipboard and pastes it into the
// window that was in use. If that cannot be done the copy is on the clipboard
// all the same, for the user to paste.
func paste(mgr *manager, id uint64, target tyde.Window) {
	if !mgr.choose(id) || target == nil {
		return
	}
	if err := modhelper.PasteInto(target); err != nil {
		fyne.LogError("Could not paste into the window", err)
	}
}
