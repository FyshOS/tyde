package clipboard

import (
	"strings"

	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
)

const (
	// maxItemSize is the largest single format of a copy that will be kept.
	maxItemSize = 32 << 20
	// maxTotalSize bounds everything kept for one copy, across all its formats.
	maxTotalSize = 64 << 20

	// secretHint is the target password managers add to a copy to ask that
	// clipboard managers leave it alone, by giving it the value "secret".
	secretHint = "x-kde-passwordManagerHint"
)

// item is one format of the clipboard, exactly as its owner delivered it.
type item struct {
	typ    xproto.Atom
	format byte // bits per unit: 8, 16 or 32
	data   []byte
}

// contents is a copy of the clipboard: the same data in each format (target)
// that was saved, in the order the owner listed them.
type contents struct {
	order []xproto.Atom
	items map[xproto.Atom]item
	size  int
}

// add stores a format, replacing any earlier data for it. It reports false,
// storing nothing, if that would take the copy over its size limits.
func (c *contents) add(target xproto.Atom, it item) bool {
	old, replacing := c.items[target]
	size := c.size - len(old.data) + len(it.data)
	if len(it.data) > maxItemSize || size > maxTotalSize {
		return false
	}

	if c.items == nil {
		c.items = make(map[xproto.Atom]item)
	}
	if !replacing {
		c.order = append(c.order, target)
	}
	c.items[target] = it
	c.size = size
	return true
}

func (c *contents) empty() bool {
	return len(c.order) == 0
}

// clone returns a copy that can be added to without changing the original.
// The data itself is shared, it is never modified once stored.
func (c *contents) clone() contents {
	out := contents{order: append([]xproto.Atom(nil), c.order...), size: c.size}
	if len(c.items) > 0 {
		out.items = make(map[xproto.Atom]item, len(c.items))
		for k, v := range c.items {
			out.items[k] = v
		}
	}
	return out
}

// isMetaTarget reports whether a target is part of the selection protocol
// rather than a format of the data, so there is nothing in it worth keeping.
func isMetaTarget(name string) bool {
	switch name {
	case "TARGETS", "MULTIPLE", "TIMESTAMP", "SAVE_TARGETS", "DELETE", "INCR",
		"INSERT_SELECTION", "INSERT_PROPERTY", secretHint:
		return true
	}
	return false
}

// isEagerTarget reports whether a target is cheap and useful enough to copy
// every time the clipboard changes: text in its various spellings and the file
// lists that file managers use for copy and paste. Images are chosen
// separately, see eagerTargets.
func isEagerTarget(name string) bool {
	switch name {
	case "UTF8_STRING", "STRING", "TEXT", "COMPOUND_TEXT",
		"x-special/gnome-copied-files", "application/x-kde-cutselection":
		return true
	}
	return strings.HasPrefix(name, "text/")
}

// eagerTargets picks which of the offered targets to copy as soon as the
// clipboard changes, returning their indexes in names. An application that
// offers a picture usually offers it in every encoding it knows and renders
// each one on request, so only one image format is taken - PNG if there is one.
// An application that exits politely asks for everything to be saved anyway.
func eagerTargets(names []string) []int {
	var out []int
	image := -1
	for i, name := range names {
		switch {
		case isMetaTarget(name):
		case name == "UTF8_STRING":
			// First, as the one most pastes will ask for: the owner could be
			// gone before we have been through the whole list.
			out = append([]int{i}, out...)
		case isEagerTarget(name):
			out = append(out, i)
		case name == "image/png":
			image = i
		case image == -1 && strings.HasPrefix(name, "image/"):
			image = i
		}
	}

	if image >= 0 {
		out = append(out, image)
	}
	return out
}

// savableTargets returns the indexes of every target that is a data format.
func savableTargets(names []string) []int {
	var out []int
	for i, name := range names {
		if name != "" && !isMetaTarget(name) {
			out = append(out, i)
		}
	}
	return out
}

// chunkSize is the most data that can be written to a property in one request
// on a server with the given maximum request length (counted in 4 byte units).
// Anything larger has to be transferred incrementally. The result is a multiple
// of 4 so that a chunk never splits a 16 or 32 bit unit.
func chunkSize(maxRequestLength uint16) int {
	const (
		headroom = 64 // the ChangeProperty request header, generously
		ceiling  = 256 << 10
	)

	size := int(maxRequestLength)*4 - headroom
	if size > ceiling {
		size = ceiling
	}
	if size < 4 {
		size = 4
	}
	return size &^ 3
}

// atomsFrom decodes the value of a 32 bit ATOM property.
func atomsFrom(value []byte) []xproto.Atom {
	out := make([]xproto.Atom, 0, len(value)/4)
	for i := 0; i+4 <= len(value); i += 4 {
		out = append(out, xproto.Atom(xgb.Get32(value[i:])))
	}
	return out
}

// atomBytes encodes atoms as the value of a 32 bit ATOM property.
func atomBytes(atoms []xproto.Atom) []byte {
	out := make([]byte, len(atoms)*4)
	for i, a := range atoms {
		xgb.Put32(out[i*4:], uint32(a))
	}
	return out
}
