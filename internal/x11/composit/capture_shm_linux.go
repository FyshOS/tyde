package composit

import (
	"image"
	"math"

	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/shm"
	"github.com/BurntSushi/xgb/xproto"
	"golang.org/x/sys/unix"
)

// shared is the memory that the X server writes captured pixels into, saving
// them the trip through the connection: a window that repaints in full on each
// frame, as a browser does, sends megabytes a frame that way.
var shared struct {
	seg         shm.Seg
	data        []byte
	unavailable bool // the server cannot share memory with us, as when it is remote
}

// shmCapture reads the pixels in region r of an X pixmap into memory shared
// with the X server and returns them. They are valid until the next call. It
// returns nil if the pixels could not be read this way.
func shmCapture(conn *xgb.Conn, drawable xproto.Drawable, r image.Rectangle) []byte {
	size := r.Dx() * r.Dy() * 4
	if !shmEnsure(conn, size) {
		return nil
	}

	reply, err := shm.GetImage(conn, drawable, int16(r.Min.X), int16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()),
		math.MaxUint32, xproto.ImageFormatZPixmap, shared.seg, 0).Reply()
	if err != nil || int(reply.Size) < size {
		return nil
	}
	return shared.data[:size]
}

// shmEnsure makes sure that at least size bytes are shared with the X server.
func shmEnsure(conn *xgb.Conn, size int) bool {
	if shared.unavailable {
		return false
	}
	if len(shared.data) >= size {
		return true
	}

	if shared.data == nil {
		if err := shm.Init(conn); err != nil {
			shared.unavailable = true
			return false
		}
	} else {
		shm.Detach(conn, shared.seg)
		_ = unix.SysvShmDetach(shared.data)
		shared.data = nil
	}

	// Room for any window that fits the screen, so that one being resized
	// does not need a new segment at each step.
	size = max(size, int(rootWidth)*int(rootHeight)*4)
	shared.unavailable = true
	id, err := unix.SysvShmGet(unix.IPC_PRIVATE, size, unix.IPC_CREAT|0o600)
	if err != nil {
		return false
	}
	// The segment goes once nothing is attached to it, whatever happens to us.
	defer unix.SysvShmCtl(id, unix.IPC_RMID, nil)

	data, err := unix.SysvShmAttach(id, 0, 0)
	if err != nil {
		return false
	}
	seg, err := shm.NewSegId(conn)
	if err == nil {
		err = shm.AttachChecked(conn, seg, uint32(id), false).Check()
	}
	if err != nil {
		_ = unix.SysvShmDetach(data)
		return false
	}

	shared.seg, shared.data, shared.unavailable = seg, data, false
	return true
}
