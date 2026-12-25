package clipboard

import (
	"bytes"
	"strings"

	"github.com/BurntSushi/xgb/xproto"
)

const (
	// maxHistory is how many copies are remembered.
	maxHistory = 10
	// maxLabel is how much of a copy's text is shown to identify it, in characters.
	maxLabel = 40
)

// textTargets are the formats a copy's text is read from to describe it, in
// order of preference.
var textTargets = []string{"UTF8_STRING", "text/plain;charset=utf-8", "STRING", "TEXT", "text/plain"}

// Entry describes a remembered copy to the user.
type Entry struct {
	ID    uint64
	Label string
}

// entry is one remembered copy.
type entry struct {
	Entry
	contents
	text []byte // the plain text of the copy, if it has any
}

// history is the copies that were made, most recent first.
type history struct {
	entries []*entry
	lastID  uint64
}

// add remembers a copy as the most recent one. An earlier copy of the same
// text is dropped, so that copying something again moves it to the top rather
// than filling the list with it.
func (h *history) add(c contents, name func(xproto.Atom) string) *entry {
	h.lastID++
	e := &entry{Entry: Entry{ID: h.lastID}}
	e.set(c, name)

	kept := []*entry{e}
	for _, old := range h.entries {
		if len(e.text) > 0 && bytes.Equal(old.text, e.text) {
			continue
		}
		if len(kept) == maxHistory {
			break
		}
		kept = append(kept, old)
	}
	h.entries = kept
	return e
}

// promote moves a remembered copy to the top, returning nil if it has gone.
func (h *history) promote(id uint64) *entry {
	for i, e := range h.entries {
		if e.ID != id {
			continue
		}
		copy(h.entries[1:i+1], h.entries[:i])
		h.entries[0] = e
		return e
	}
	return nil
}

// list describes what is remembered, most recent first.
func (h *history) list() []Entry {
	out := make([]Entry, len(h.entries))
	for i, e := range h.entries {
		out[i] = e.Entry
	}
	return out
}

// set replaces what the entry holds, for when more formats of the same copy arrive.
func (e *entry) set(c contents, name func(xproto.Atom) string) {
	e.contents = c
	e.text = nil
	e.Label = "Other content"

	names := make(map[string]xproto.Atom, len(c.order))
	for _, target := range c.order {
		n := name(target)
		names[n] = target
		if strings.HasPrefix(n, "image/") {
			e.Label = "Image"
		}
	}

	for _, want := range textTargets {
		target, ok := names[want]
		if !ok {
			continue
		}
		if label := labelFor(c.items[target].data); label != "" {
			e.text = c.items[target].data
			e.Label = label
			return
		}
	}
}

// labelFor shortens text to a single line that will fit in a menu.
func labelFor(text []byte) string {
	// Only the start can be shown, so only look at the start - bounded, as
	// megabytes of text can be copied.
	const window = maxLabel * 8
	cut := len(text) > window
	if cut {
		text = text[:window] // a character split by this is dropped below
	}

	line := strings.Join(strings.Fields(strings.ToValidUTF8(string(text), "")), " ")
	runes := []rune(line)
	if len(runes) > maxLabel {
		return string(runes[:maxLabel-1]) + "…"
	}
	if cut && line != "" {
		return line + "…"
	}
	return line
}
