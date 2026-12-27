package clipboard

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyshos.com/tyde"

	"github.com/BurntSushi/xgb/xproto"
	"github.com/stretchr/testify/assert"
)

const (
	testUTF8 xproto.Atom = iota + 100
	testPNG
	testCustom
)

func testName(a xproto.Atom) string {
	switch a {
	case testUTF8:
		return "UTF8_STRING"
	case testPNG:
		return "image/png"
	case testCustom:
		return "application/x-custom"
	}
	return ""
}

func textCopy(text string) contents {
	var c contents
	c.add(testUTF8, item{format: 8, data: []byte(text)})
	return c
}

func labels(h *history) []string {
	var out []string
	for _, e := range h.list() {
		out = append(out, e.Label)
	}
	return out
}

func TestHistory_Add(t *testing.T) {
	var h history
	h.add(textCopy("one"), testName)
	h.add(textCopy("two"), testName)
	assert.Equal(t, []string{"two", "one"}, labels(&h))

	// copying something again moves it up rather than repeating it
	e := h.add(textCopy("one"), testName)
	assert.Equal(t, []string{"one", "two"}, labels(&h))
	assert.Equal(t, e.ID, h.list()[0].ID)
}

func TestHistory_AddLimit(t *testing.T) {
	var h history
	for i := 0; i < maxHistory+5; i++ {
		h.add(textCopy(strings.Repeat("x", i+1)), testName)
	}
	assert.Len(t, h.entries, maxHistory)
	assert.Equal(t, strings.Repeat("x", maxHistory+5), h.list()[0].Label)
}

func TestHistory_Promote(t *testing.T) {
	var h history
	one := h.add(textCopy("one"), testName)
	h.add(textCopy("two"), testName)
	h.add(textCopy("three"), testName)

	assert.Same(t, one, h.promote(one.ID))
	assert.Equal(t, []string{"one", "three", "two"}, labels(&h))
	assert.Same(t, one, h.promote(one.ID))
	assert.Equal(t, []string{"one", "three", "two"}, labels(&h))

	assert.Nil(t, h.promote(999))
}

func TestEntry_Label(t *testing.T) {
	var h history
	assert.Equal(t, "hello world", h.add(textCopy("  hello\n\tworld \n"), testName).Label)

	var image contents
	image.add(testPNG, item{format: 8, data: []byte{1}})
	assert.Equal(t, "Image", h.add(image, testName).Label)

	var other contents
	other.add(testCustom, item{format: 8, data: []byte{1}})
	assert.Equal(t, "Other content", h.add(other, testName).Label)

	// text that says nothing does not hide what else there is
	image.add(testUTF8, item{format: 8, data: []byte(" \n")})
	assert.Equal(t, "Image", h.add(image, testName).Label)

	// more formats of the same copy arriving later relabel it
	e := h.add(other, testName)
	more := other.clone()
	more.add(testUTF8, item{format: 8, data: []byte("now with text")})
	e.set(more, testName)
	assert.Equal(t, "now with text", e.Label)
}

func TestLabelFor(t *testing.T) {
	assert.Equal(t, "", labelFor(nil))
	assert.Equal(t, "short", labelFor([]byte("short")))

	long := labelFor([]byte(strings.Repeat("é", 100)))
	assert.Equal(t, maxLabel, len([]rune(long)))
	assert.True(t, strings.HasSuffix(long, "…"))

	// megabytes of text, and a multi-byte character split by the cut
	huge := labelFor([]byte(strings.Repeat("日本語", 1<<18)))
	assert.Equal(t, maxLabel, len([]rune(huge)))
	assert.NotContains(t, huge, "\uFFFD")

	// mostly space at the start still says it goes on
	assert.Equal(t, "a…", labelFor([]byte("a"+strings.Repeat(" ", 1000)+"b")))
}

func TestHistoryMenu(t *testing.T) {
	empty := historyMenu(nil, nil, nil)
	assert.Len(t, empty.Items, 1)
	assert.True(t, empty.Items[0].Disabled)

	var chose uint64
	forgot := false
	menu := historyMenu([]Entry{{ID: 7, Label: "seven"}, {ID: 3, Label: "three"}},
		func(id uint64) { chose = id }, func() { forgot = true })
	assert.Len(t, menu.Items, 4)
	assert.Equal(t, "seven", menu.Items[0].Label)

	menu.Items[1].Action()
	assert.Equal(t, uint64(3), chose)
	assert.True(t, menu.Items[2].IsSeparator)
	menu.Items[3].Action()
	assert.True(t, forgot)
}

func TestModule_Shortcut(t *testing.T) {
	m := &module{}
	shortcuts := m.Shortcuts()
	if assert.Len(t, shortcuts, 1) {
		for s := range shortcuts {
			assert.Equal(t, fyne.KeyV, s.KeyName)
			assert.Equal(t, tyde.UserModifier, s.Modifier)
			assert.Equal(t, "Show Clipboard History", s.Name)
		}
	}
}
