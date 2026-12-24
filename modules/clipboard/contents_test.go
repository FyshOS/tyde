package clipboard

import (
	"testing"

	"github.com/BurntSushi/xgb/xproto"
	"github.com/stretchr/testify/assert"
)

func TestContents_Add(t *testing.T) {
	var c contents
	assert.True(t, c.empty())

	assert.True(t, c.add(1, item{data: []byte("hello")}))
	assert.True(t, c.add(2, item{data: []byte("hi")}))
	assert.Equal(t, []xproto.Atom{1, 2}, c.order)
	assert.Equal(t, 7, c.size)

	// replacing keeps its place and corrects the size
	assert.True(t, c.add(1, item{data: []byte("hey")}))
	assert.Equal(t, []xproto.Atom{1, 2}, c.order)
	assert.Equal(t, 5, c.size)
	assert.Equal(t, "hey", string(c.items[1].data))
}

func TestContents_AddLimits(t *testing.T) {
	var c contents
	assert.False(t, c.add(1, item{data: make([]byte, maxItemSize+1)}))
	assert.True(t, c.empty())

	assert.True(t, c.add(1, item{data: make([]byte, maxItemSize)}))
	assert.True(t, c.add(2, item{data: make([]byte, maxItemSize)}))
	assert.False(t, c.add(3, item{data: []byte("x")}), "over the total")
	assert.Equal(t, []xproto.Atom{1, 2}, c.order)

	// replacing with something smaller makes room again
	assert.True(t, c.add(2, item{data: []byte("y")}))
	assert.True(t, c.add(3, item{data: []byte("x")}))
}

func TestContents_Clone(t *testing.T) {
	var c contents
	c.add(1, item{data: []byte("one")})

	d := c.clone()
	d.add(2, item{data: []byte("two")})
	assert.Equal(t, []xproto.Atom{1}, c.order)
	assert.Len(t, c.items, 1)
	assert.Equal(t, []xproto.Atom{1, 2}, d.order)

	empty := contents{}
	e := empty.clone()
	assert.True(t, e.add(1, item{}))
}

func TestEagerTargets(t *testing.T) {
	pick := func(names ...string) []string {
		var out []string
		for _, i := range eagerTargets(names) {
			out = append(out, names[i])
		}
		return out
	}

	assert.Equal(t, []string{"UTF8_STRING", "text/html", "STRING"},
		pick("TARGETS", "TIMESTAMP", "text/html", "UTF8_STRING", "MULTIPLE", "STRING", "application/x-custom"))
	assert.Equal(t, []string{"x-special/gnome-copied-files", "text/uri-list"},
		pick("x-special/gnome-copied-files", "text/uri-list"))

	// one image format only, PNG wherever it is listed
	assert.Equal(t, []string{"image/png"}, pick("image/bmp", "image/png", "image/tiff"))
	assert.Equal(t, []string{"image/png"}, pick("image/png", "image/bmp"))
	assert.Equal(t, []string{"image/jpeg"}, pick("image/jpeg", "image/bmp"))
	assert.Equal(t, []string{"text/plain", "image/png"}, pick("image/bmp", "text/plain", "image/png"))

	assert.Empty(t, pick("TARGETS", "SAVE_TARGETS", secretHint))
}

func TestSavableTargets(t *testing.T) {
	names := []string{"TARGETS", "application/x-custom", "", "image/bmp", "DELETE", "UTF8_STRING"}
	assert.Equal(t, []int{1, 3, 5}, savableTargets(names))
}

func TestChunkSize(t *testing.T) {
	assert.Equal(t, 65535*4-64, chunkSize(65535)) // the usual server limit
	assert.Equal(t, 0, chunkSize(65535)%4)
	assert.Equal(t, 0, chunkSize(4097)%4)
	assert.Less(t, chunkSize(4096), 4096*4)
	assert.Equal(t, 4, chunkSize(0))
}

func TestAtoms(t *testing.T) {
	atoms := []xproto.Atom{1, 0x12345678, 300}
	assert.Equal(t, atoms, atomsFrom(atomBytes(atoms)))
	assert.Equal(t, []byte{0x78, 0x56, 0x34, 0x12}, atomBytes(atoms[1:2]))
	assert.Empty(t, atomsFrom(nil))
	assert.Equal(t, []xproto.Atom{1}, atomsFrom([]byte{1, 0, 0, 0, 9, 9}), "ignores a partial atom")
}
