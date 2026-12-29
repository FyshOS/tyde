//go:build linux || openbsd || freebsd || netbsd
// +build linux openbsd freebsd netbsd

package x11

import (
	"encoding/binary"
	"errors"
	"log"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/BurntSushi/xgb/render"
	"github.com/BurntSushi/xgb/xproto"
	"github.com/BurntSushi/xgbutil"
	"github.com/BurntSushi/xgbutil/xcursor"

	"fyshos.com/tyde/internal/cursors"
)

var (
	// DefaultCursor is the default X11 cursor
	DefaultCursor xproto.Cursor
	// PointerCursor is the X11 cursor shown over something that can be pressed
	PointerCursor xproto.Cursor
	// ResizeBottomCursor is the bottom only resize X11 cursor
	ResizeBottomCursor xproto.Cursor
	// ResizeBottomLeftCursor is the bottom left resize X11 cursor
	ResizeBottomLeftCursor xproto.Cursor
	// ResizeBottomRightCursor is the bottom right resize X11 cursor
	ResizeBottomRightCursor xproto.Cursor
	// ResizeLeftCursor is the left resize X11 cursor
	ResizeLeftCursor xproto.Cursor
	// ResizeRightCursor is the right resize X11 cursor
	ResizeRightCursor xproto.Cursor
	// ResizeTopLeftCursor is the top left resize X11 cursor
	ResizeTopLeftCursor xproto.Cursor
	// ResizeTopRightCursor is the top right resize X11 cursor
	ResizeTopRightCursor xproto.Cursor
)

// cursorLoader creates X11 cursors from a cursor theme.
type cursorLoader struct {
	x      *xgbutil.XUtil
	theme  string
	size   int
	format render.Pictformat // 32 bit ARGB, 0 if the server cannot draw one
}

// cursorSize is the size the cursors were last loaded at.
var cursorSize int

// LoadCursors chooses the cursor theme and size for the whole desktop, tells
// apps about them and sets up the cursors that the window manager shows.
// The theme is the one from the settings, and the scale is that of the screen
// the cursor size should suit.
func LoadCursors(x *xgbutil.XUtil, theme string, scale float32) {
	cursorSize = int(math.Round(float64(cursors.BaseSize * scale)))
	SetCursorTheme(x, theme)
}

// SetCursorTheme changes the cursor theme of the desktop. The window manager
// shows it straight away and apps do from when they are next started.
func SetCursorTheme(x *xgbutil.XUtil, theme string) {
	if theme == cursors.ThemeName {
		if err := cursors.Install(); err != nil {
			log.Println("Could not install cursor theme", err)
		}
	}
	size := cursorSize

	// Apps we start read the environment, anything else the X resources.
	// Our own toolkit reads the same, so this is before it creates a cursor.
	_ = os.Setenv("XCURSOR_THEME", theme)
	_ = os.Setenv("XCURSOR_SIZE", strconv.Itoa(size))
	setCursorResources(x, theme, size)

	old := []xproto.Cursor{
		DefaultCursor, PointerCursor, ResizeBottomCursor, ResizeBottomLeftCursor,
		ResizeBottomRightCursor, ResizeLeftCursor, ResizeRightCursor, ResizeTopLeftCursor, ResizeTopRightCursor,
	}
	l := &cursorLoader{x: x, theme: theme, size: size, format: argbFormat(x)}
	DefaultCursor = l.load(xcursor.LeftPtr, "default", "left_ptr")
	PointerCursor = l.load(xcursor.Hand2, "pointer", "hand2")
	ResizeBottomCursor = l.load(xcursor.BottomSide, "ns-resize", "sb_v_double_arrow")
	ResizeBottomLeftCursor = l.load(xcursor.BottomLeftCorner, "nesw-resize", "bottom_left_corner")
	ResizeBottomRightCursor = l.load(xcursor.BottomRightCorner, "nwse-resize", "bottom_right_corner")
	ResizeLeftCursor = l.load(xcursor.LeftSide, "ew-resize", "sb_h_double_arrow")
	ResizeRightCursor = l.load(xcursor.RightSide, "ew-resize", "sb_h_double_arrow")
	ResizeTopLeftCursor = l.load(xcursor.TopLeftCorner, "nwse-resize", "top_left_corner")
	ResizeTopRightCursor = l.load(xcursor.TopRightCorner, "nesw-resize", "top_right_corner")

	// windows that do not ask for a cursor show the one of the root
	xproto.ChangeWindowAttributes(x.Conn(), x.RootWin(), xproto.CwCursor, []uint32{uint32(DefaultCursor)})

	// a window still showing one of the cursors we had before keeps it alive
	for _, cursor := range old {
		if cursor != 0 {
			xproto.FreeCursor(x.Conn(), cursor)
		}
	}
}

// setCursorResources records the cursor theme in the X resources of the
// display, keeping whatever else is set there.
func setCursorResources(x *xgbutil.XUtil, theme string, size int) {
	var lines []string
	reply, err := xproto.GetProperty(x.Conn(), false, x.RootWin(), xproto.AtomResourceManager,
		xproto.AtomString, 0, math.MaxUint32).Reply()
	if err == nil {
		for line := range strings.SplitSeq(string(reply.Value), "\n") {
			if line != "" && !strings.HasPrefix(line, "Xcursor.theme:") && !strings.HasPrefix(line, "Xcursor.size:") {
				lines = append(lines, line)
			}
		}
	}
	lines = append(lines, "Xcursor.theme:\t"+theme, "Xcursor.size:\t"+strconv.Itoa(size))

	data := []byte(strings.Join(lines, "\n") + "\n")
	xproto.ChangeProperty(x.Conn(), xproto.PropModeReplace, x.RootWin(), xproto.AtomResourceManager,
		xproto.AtomString, 8, uint32(len(data)), data)
}

// argbFormat finds the picture format that the images of a cursor theme use.
func argbFormat(x *xgbutil.XUtil) render.Pictformat {
	if err := render.Init(x.Conn()); err != nil {
		log.Println("No render extension, using plain cursors", err)
		return 0
	}
	formats, err := render.QueryPictFormats(x.Conn()).Reply()
	if err != nil {
		return 0
	}
	for _, f := range formats.Formats {
		d := f.Direct
		if f.Type == render.PictTypeDirect && f.Depth == 32 && d.AlphaShift == 24 && d.AlphaMask == 0xff &&
			d.RedShift == 16 && d.RedMask == 0xff && d.GreenShift == 8 && d.GreenMask == 0xff &&
			d.BlueShift == 0 && d.BlueMask == 0xff {
			return f.Id
		}
	}
	return 0
}

// load creates the cursor that the theme has under the first of the names it
// knows, or failing that the plain cursor that X11 has built in.
func (l *cursorLoader) load(builtin uint16, names ...string) xproto.Cursor {
	if l.format != 0 {
		for _, name := range names {
			frames := cursors.Load(l.theme, name, l.size)
			if frames == nil {
				continue
			}
			cursor, err := l.create(frames)
			if err == nil {
				return cursor
			}
			log.Println("Could not create cursor", name, err)
		}
	}

	cursor, err := xcursor.CreateCursor(l.x, builtin)
	if err != nil {
		log.Println("CreateCursor err", err)
		return 0
	}
	return cursor
}

func (l *cursorLoader) create(frames []cursors.Image) (xproto.Cursor, error) {
	if len(frames) == 1 {
		return l.createImage(frames[0])
	}

	conn := l.x.Conn()
	elements := make([]render.Animcursorelt, len(frames))
	for i, frame := range frames {
		cursor, err := l.createImage(frame)
		if err != nil {
			return 0, err
		}
		defer xproto.FreeCursor(conn, cursor) // the animation keeps its own reference
		elements[i] = render.Animcursorelt{Cursor: cursor, Delay: uint32(frame.Delay)}
	}

	id, err := xproto.NewCursorId(conn)
	if err != nil {
		return 0, err
	}
	return id, render.CreateAnimCursorChecked(conn, id, elements).Check()
}

func (l *cursorLoader) createImage(img cursors.Image) (xproto.Cursor, error) {
	conn := l.x.Conn()
	setup := xproto.Setup(conn)
	width, height := uint16(img.Width), uint16(img.Height)

	pixmap, err := xproto.NewPixmapId(conn)
	if err != nil {
		return 0, err
	}
	gc, err := xproto.NewGcontextId(conn)
	if err != nil {
		return 0, err
	}
	picture, err := render.NewPictureId(conn)
	if err != nil {
		return 0, err
	}
	cursor, err := xproto.NewCursorId(conn)
	if err != nil {
		return 0, err
	}

	xproto.CreatePixmap(conn, 32, pixmap, xproto.Drawable(l.x.RootWin()), width, height)
	defer xproto.FreePixmap(conn, pixmap)
	xproto.CreateGC(conn, gc, xproto.Drawable(pixmap), 0, nil)
	defer xproto.FreeGC(conn, gc)

	var order binary.ByteOrder = binary.LittleEndian
	if setup.ImageByteOrder == xproto.ImageOrderMSBFirst {
		order = binary.BigEndian
	}
	// a request has a size limit, so the picture goes over a few rows at a time
	rows := (int(setup.MaximumRequestLength)*4 - 64) / (img.Width * 4)
	if rows < 1 {
		return 0, errors.New("cursor image is too wide")
	}
	for y := 0; y < img.Height; y += rows {
		count := min(rows, img.Height-y)
		data := make([]byte, count*img.Width*4)
		for i, pix := range img.Pixels[y*img.Width : (y+count)*img.Width] {
			order.PutUint32(data[i*4:], pix)
		}
		xproto.PutImage(conn, xproto.ImageFormatZPixmap, xproto.Drawable(pixmap), gc,
			width, uint16(count), 0, int16(y), 0, 32, data)
	}

	render.CreatePicture(conn, picture, xproto.Drawable(pixmap), l.format, 0, nil)
	defer render.FreePicture(conn, picture)
	return cursor, render.CreateCursorChecked(conn, cursor, picture, uint16(img.XHot), uint16(img.YHot)).Check()
}
