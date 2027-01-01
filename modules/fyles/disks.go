package fyles

import (
	"bytes"
	"fmt"
	"sort"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"github.com/godbus/dbus/v5"
)

const (
	udisksName  = "org.freedesktop.UDisks2"
	udisksPath  = "/org/freedesktop/UDisks2"
	udisksBlock = udisksName + ".Block"
	udisksFS    = udisksName + ".Filesystem"
	udisksDrive = udisksName + ".Drive"

	// disksSettle is how long the bus must stay quiet before listing again,
	// as plugging in one device sends a burst of signals.
	disksSettle = 250 * time.Millisecond
)

// disk is a mountable volume that udisks offers to the user, such as a USB stick.
type disk struct {
	block dbus.ObjectPath // the block device holding the filesystem
	drive dbus.ObjectPath // the drive it is on
	name  string
	mount string // where it is mounted, empty if it is not

	ejectable, canPowerOff bool
}

// diskURI is the desktop item for a disk.
type diskURI struct {
	fyne.URI
	disk
}

func (d *diskURI) Name() string {
	return d.name
}

func (d *diskURI) Icon() fyne.Resource {
	return theme.StorageIcon()
}

// disks follows the volumes known to udisks.
type disks struct {
	conn *dbus.Conn
}

// watchDisks connects to udisks and calls changed, on its own goroutine,
// whenever the volumes it offers may have changed.
// It returns nil if the system bus is not available.
func watchDisks(changed func()) *disks {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		fyne.LogError("Could not connect to system bus for disks", err)
		return nil
	}

	err = conn.AddMatchSignal(dbus.WithMatchSender(udisksName),
		dbus.WithMatchPathNamespace(udisksPath))
	if err != nil {
		fyne.LogError("Could not follow disk changes", err)
	}
	signals := make(chan *dbus.Signal, 32)
	conn.Signal(signals)

	go func() {
		settle := time.NewTimer(disksSettle)
		settle.Stop()
		for {
			select {
			case _, ok := <-signals:
				if !ok {
					return // connection closed
				}
				settle.Reset(disksSettle)
			case <-settle.C:
				changed()
			}
		}
	}()

	return &disks{conn: conn}
}

func (d *disks) close() {
	_ = d.conn.Close()
}

// list returns the volumes to show, sorted by name. It blocks on the bus.
func (d *disks) list() []disk {
	var objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err := d.conn.Object(udisksName, udisksPath).
		Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objects)
	if err != nil {
		return nil // udisks is not installed or not running
	}

	var list []disk
	for path, ifaces := range objects {
		fs, ok := ifaces[udisksFS]
		block := ifaces[udisksBlock]
		if !ok || prop[bool](block, "HintSystem") || prop[bool](block, "HintIgnore") {
			continue
		}

		item := disk{block: path, name: prop[string](block, "IdLabel")}
		if item.name == "" {
			item.name = sizeName(prop[uint64](block, "Size"))
		}
		if mounts := prop[[][]byte](fs, "MountPoints"); len(mounts) > 0 {
			item.mount = string(bytes.TrimRight(mounts[0], "\x00"))
		}

		item.drive = prop[dbus.ObjectPath](block, "Drive")
		if drive, ok := objects[item.drive][udisksDrive]; ok {
			item.ejectable = prop[bool](drive, "Ejectable")
			item.canPowerOff = prop[bool](drive, "CanPowerOff")
		}
		list = append(list, item)
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].name != list[j].name {
			return list[i].name < list[j].name
		}
		return list[i].block < list[j].block
	})
	return list
}

// mountDisk mounts the volume, returning where it can be found.
func (d *disks) mountDisk(item disk) (string, error) {
	var mount string
	err := d.conn.Object(udisksName, item.block).
		Call(udisksFS+".Mount", 0, map[string]dbus.Variant{}).Store(&mount)
	return mount, err
}

// eject unmounts the volume and, where the drive supports it, releases the
// media or powers the drive down so it is safe to remove.
func (d *disks) eject(item disk) error {
	noOpts := map[string]dbus.Variant{}
	if item.mount != "" {
		err := d.conn.Object(udisksName, item.block).Call(udisksFS+".Unmount", 0, noOpts).Err
		if err != nil {
			return err
		}
	}

	drive := d.conn.Object(udisksName, item.drive)
	if item.ejectable {
		if err := drive.Call(udisksDrive+".Eject", 0, noOpts).Err; err != nil {
			return err
		}
	}
	if item.canPowerOff {
		return drive.Call(udisksDrive+".PowerOff", 0, noOpts).Err
	}
	return nil
}

// uri returns the desktop item for a disk.
func (item disk) uri() fyne.URI {
	u := storage.NewFileURI(item.mount)
	if item.mount == "" {
		u, _ = storage.ParseURI("disk://" + string(item.block))
	}
	return &diskURI{URI: u, disk: item}
}

// prop reads a property of type T, the zero value if it is missing.
func prop[T any](props map[string]dbus.Variant, name string) T {
	v, _ := props[name].Value().(T)
	return v
}

// sizeName names a volume that has no label after its capacity.
func sizeName(size uint64) string {
	const unit = 1000 // capacity is marketed in decimal units
	if size < unit {
		return "Volume"
	}

	div, exp := uint64(unit), 0
	for n := size / unit; n >= unit && exp < 3; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.0f %cB Volume", float64(size)/float64(div), "kMGT"[exp])
}
