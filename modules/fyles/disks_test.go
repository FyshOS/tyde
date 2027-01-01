package fyles

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestSizeName(t *testing.T) {
	for size, want := range map[uint64]string{
		0:                 "Volume",
		512_000:           "512 kB Volume",
		16_000_000_000:    "16 GB Volume",
		2_000_398_934_016: "2 TB Volume",
	} {
		if got := sizeName(size); got != want {
			t.Errorf("sizeName(%d) = %q, want %q", size, got, want)
		}
	}
}

func TestProp(t *testing.T) {
	props := map[string]dbus.Variant{"IdLabel": dbus.MakeVariant("STICK")}
	if got := prop[string](props, "IdLabel"); got != "STICK" {
		t.Errorf("got %q", got)
	}
	if prop[bool](props, "HintSystem") || prop[bool](nil, "HintIgnore") {
		t.Error("missing property should be the zero value")
	}
}

func TestDiskURI(t *testing.T) {
	mounted := disk{name: "STICK", mount: "/media/me/STICK"}.uri()
	if mounted.Scheme() != "file" || mounted.Path() != "/media/me/STICK" || mounted.Name() != "STICK" {
		t.Errorf("unexpected mounted uri %s (%s)", mounted, mounted.Name())
	}

	idle := disk{name: "STICK", block: "/org/freedesktop/UDisks2/block_devices/sdb1"}.uri()
	if idle.Scheme() != "disk" || idle.Name() != "STICK" {
		t.Errorf("unexpected unmounted uri %s (%s)", idle, idle.Name())
	}
}
