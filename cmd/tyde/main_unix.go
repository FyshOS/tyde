//go:build linux || openbsd || freebsd || netbsd
// +build linux openbsd freebsd netbsd

package main

import (
	"log"

	"github.com/FyshOS/appie"

	"fyne.io/fyne/v2"

	"fyshos.com/tyde"
	"fyshos.com/tyde/internal/ui"
	"fyshos.com/tyde/internal/x11/composit"
	"fyshos.com/tyde/internal/x11/wm"
)

func setupDesktop(a fyne.App) tyde.Desktop {
	icons := appie.NewFDOProvider()
	mgr, err := wm.NewX11WindowManager(a)
	if err != nil {
		log.Println("Could not create window manager:", err)
		return ui.NewEmbeddedDesktop(a, icons)
	}
	return ui.NewDesktop(a, mgr, icons, wm.NewX11ScreensProvider, composit.Run)
}
