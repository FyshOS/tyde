package icon

import (
	"runtime"

	"fyshos.com/tyde"
	"github.com/FyshOS/appie"
)

// FindAppFromWinInfo searches the known applications and tries to find one
// based on the properties of an open window.
func FindAppFromWinInfo(win tyde.Window, provider appie.Provider) appie.AppData {
	if runtime.GOOS == "darwin" { // simpler handling when we are not the desktop environment
		title := win.Properties().Title()
		if title != "" {
			apps := provider.FindAppsMatching(title)
			if len(apps) > 0 {
				return apps[0]
			}
		}
		return nil
	}

	// an exact match on the desktop file ID or name identifies the app.
	props := win.Properties()
	ids := append([]string{props.Command()}, props.Class()...)
	ids = append(ids, props.IconName())
	for _, id := range ids {
		if id == "" {
			continue
		}
		if app := provider.FindAppFromName(id); app != nil {
			return app
		}
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if apps := provider.FindAppsMatching(id); len(apps) > 0 {
			return apps[0]
		}
	}
	return nil
}
