//go:build openbsd || freebsd || netbsd

package composit

import (
	"image"

	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
)

// shmCapture is not available: pixels are read through the connection.
func shmCapture(*xgb.Conn, xproto.Drawable, image.Rectangle) []byte {
	return nil
}
