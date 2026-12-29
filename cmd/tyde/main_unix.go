//go:build linux || openbsd || freebsd || netbsd
// +build linux openbsd freebsd netbsd

package main

import (
	"log"
	"os"

	"github.com/FyshOS/appie"
	"github.com/godbus/dbus/v5"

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

	exportSessionEnvironment()
	return ui.NewDesktop(a, mgr, icons, wm.NewX11ScreensProvider, composit.Run)
}

// exportSessionEnvironment shares the display details of this session with the
// DBus daemon and the systemd user manager.
func exportSessionEnvironment() {
	conn, err := dbus.SessionBus()
	if err != nil {
		log.Println("Could not connect to DBus to share session environment:", err)
		return
	}

	env := make(map[string]string)
	var assignments []string
	for _, name := range []string{"DISPLAY", "XAUTHORITY"} {
		if val, ok := os.LookupEnv(name); ok {
			env[name] = val
			assignments = append(assignments, name+"="+val)
		}
	}

	call := conn.BusObject().Call("org.freedesktop.DBus.UpdateActivationEnvironment", 0, env)
	if call.Err != nil {
		log.Println("Could not share session environment with DBus:", call.Err)
	}

	systemd := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1")
	_ = systemd.Call("org.freedesktop.systemd1.Manager.SetEnvironment", 0, assignments)
}
