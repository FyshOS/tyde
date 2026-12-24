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
// It has no interface of its own - it is working when nothing seems to happen.
package clipboard

import (
	"sync"
	"time"

	"fyne.io/fyne/v2"

	"fyshos.com/tyde"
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
