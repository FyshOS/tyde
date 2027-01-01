package fyles

import (
	"fmt"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"

	lib "github.com/FyshOS/fyles/pkg/fyles"
	"golang.org/x/sys/execabs"

	"fyshos.com/tyde"
	wmtheme "fyshos.com/tyde/theme"
)

var fylesMeta = tyde.ModuleMetadata{
	Name:        "Desktop Files",
	NewInstance: newFyles,
}

type fyles struct {
	icons *lib.Panel

	panels    []*lib.Panel // every panel handed out, one per screen background
	stopWatch func()       // ends following the desktop directory

	disks     *disks // nil when there is no system bus to ask
	diskOnce  sync.Once
	diskMu    sync.Mutex
	diskItems []disk // the removable volumes last reported
}

func (f *fyles) Destroy() {
	if f.stopWatch != nil {
		f.stopWatch()
	}
	if f.disks != nil {
		f.disks.close()
	}
}

func (f *fyles) ScreenAreaWidget() fyne.CanvasObject {
	if f.stopWatch == nil {
		f.stopWatch = lib.WatchDir(desktopDir(), f.desktopChanged)
	}

	holder := container.NewPadded()
	win := tyde.Instance().Root()
	go func() {
		for win == nil {
			time.Sleep(10 * time.Millisecond)
			win = tyde.Instance().Root()
		}
		icons := lib.NewFylesPanel(f.tapped, win)
		icons.HideParent = true
		icons.Filter = filterHidden()
		icons.Actions = f.actions
		f.diskOnce.Do(f.startDisks)
		list := f.desktopListing()
		f.icons = icons

		fyne.Do(func() {
			if list != nil {
				icons.SetListing(list)
			}

			f.panels = append(f.panels, icons)
			holder.Objects = []fyne.CanvasObject{icons}
			holder.Refresh()
		})
	}()

	desk := tyde.Instance()
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(wmtheme.NarrowBarWidth, 1))
	barPad := r

	rightIndent := wmtheme.WidgetPanelWidth
	if desk.Settings().NarrowWidgetPanel() {
		rightIndent = wmtheme.NarrowBarWidth
	}
	widgetPad := canvas.NewRectangle(color.Transparent)
	widgetPad.SetMinSize(fyne.NewSize(rightIndent, 1))

	return container.NewBorder(nil, nil, barPad, widgetPad, holder)
}

func (f *fyles) Metadata() tyde.ModuleMetadata {
	return fylesMeta
}

// desktopChanged lists the desktop again after its directory changed.
// It is called on the watcher's goroutine, keeping the read off the UI thread.
func (f *fyles) desktopChanged() {
	list := f.desktopListing()
	if list == nil {
		return
	}

	fyne.Do(func() {
		for _, icons := range f.panels {
			icons.SetListing(list)
		}
	})
}

func desktopDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Desktop")
}

// startDisks begins following removable volumes, blocking for the first list
// so that the desktop opens with them in place.
func (f *fyles) startDisks() {
	f.disks = watchDisks(f.disksChanged)
	if f.disks != nil {
		f.diskItems = f.disks.list()
	}
}

// disksChanged lists the volumes and the desktop again after udisks reported
// a change. It is called on the watcher's goroutine.
func (f *fyles) disksChanged() {
	list := f.disks.list()
	f.diskMu.Lock()
	f.diskItems = list
	f.diskMu.Unlock()

	f.desktopChanged()
}

// desktopListing reads the desktop directory and returns the items to show,
// the shortcuts we always offer first, then any removable volumes.
// Call this from a goroutine as it can be slow.
// Returns nil if the directory could not be read.
func (f *fyles) desktopListing() []fyne.URI {
	home, _ := os.UserHomeDir()
	u := storage.NewFileURI(desktopDir())
	homeDir := newCustomURI("file://"+home, "Home", theme.FolderIcon())
	settings := newCustomURI("settings://", "Settings", theme.SettingsIcon())
	trash := newCustomURI("file://"+filepath.Join(home, ".local", "share", "Trash", "files"), "Trash", theme.DeleteIcon())

	list, err := storage.List(u)
	if err != nil {
		fyne.LogError("Could not read Desktop dir", err)
		return nil
	}

	items := []fyne.URI{homeDir, trash, settings}
	f.diskMu.Lock()
	for _, d := range f.diskItems {
		items = append(items, d.uri())
	}
	f.diskMu.Unlock()

	return append(items, list...)
}

// actions returns what the context menu of a desktop item offers beyond
// opening it, which is nothing unless it is a removable volume.
func (f *fyles) actions(u fyne.URI) []*fyne.MenuItem {
	d, ok := u.(*diskURI)
	if !ok {
		return nil
	}

	return []*fyne.MenuItem{fyne.NewMenuItem("Eject", func() {
		go func() {
			if err := f.disks.eject(d.disk); err != nil {
				diskError(fmt.Errorf("could not eject %s: %w", d.Name(), err))
			}
		}()
	})}
}

// openDisk shows the content of a volume, mounting it first if needed.
func (f *fyles) openDisk(d *diskURI) {
	if d.mount != "" {
		f.open(d.URI)
		return
	}

	go func() {
		mount, err := f.disks.mountDisk(d.disk)
		if err != nil {
			diskError(fmt.Errorf("could not mount %s: %w", d.Name(), err))
			return
		}
		fyne.Do(func() {
			f.open(storage.NewFileURI(mount))
		})
	}()
}

func diskError(err error) {
	fyne.LogError("Disk failure", err)
	fyne.Do(func() {
		dialog.ShowError(err, tyde.Instance().Root())
	})
}

func (f *fyles) tapped(u fyne.URI) {
	go func() {
		time.Sleep(canvas.DurationShort)
		fyne.Do(f.icons.ClearSelection)
	}()

	if u.Scheme() == "settings" {
		tyde.Instance().ShowSettings("")
		return
	}
	if d, ok := u.(*diskURI); ok {
		f.openDisk(d)
		return
	}
	f.open(u)
}

// open shows a folder in the file manager, or a file in its default app.
func (f *fyles) open(u fyne.URI) {
	p, err := execabs.LookPath("fyles")
	if p != "" && err == nil {
		if ok, _ := storage.CanList(u); ok {
			cmd := execabs.Command(p, u.Path())
			if err := cmd.Start(); err != nil {
				log.Println("Error opening Fyles", err)
				return
			}
			go func() {
				_ = cmd.Wait() // collect it once closed, or it lingers as a zombie
			}()
			return
		}
	} else {
		log.Println("Error opening folder in Fyles app", err)
		return
	}

	err = lib.Open(u)
	if err != nil {
		log.Println("Error opening file", err)
	}
}

// newFyles creates a new module that will manage desktop file icons.
func newFyles() tyde.Module {
	return &fyles{}
}

type filter struct{}

func (f *filter) Matches(u fyne.URI) bool {
	return u.Name()[0] != '.'
}

func filterHidden() storage.FileFilter {
	return &filter{}
}

type trashURI struct {
	fyne.URI

	name string
	icon fyne.Resource
}

func newCustomURI(str, name string, icon fyne.Resource) fyne.URI {
	u, _ := storage.ParseURI(str)
	return &trashURI{URI: u, name: name, icon: icon}
}

func (t *trashURI) Name() string {
	return t.name
}

func (t *trashURI) Icon() fyne.Resource {
	return t.icon
}
