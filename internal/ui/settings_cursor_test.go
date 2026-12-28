package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"fyshos.com/tyde/internal/cursors"
)

func TestCursorPreviews(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XCURSOR_PATH", "~/.icons")
	require.NoError(t, cursors.Install())

	previews := cursorPreviews(cursors.ThemeName, 30)
	require.Len(t, previews, len(cursorPreviewNames))
	for i, img := range previews {
		require.NotNil(t, img, cursorPreviewNames[i][0])
		assert.Equal(t, 32, img.Bounds().Dx()) // the nearest size the theme is drawn at
	}

	for _, img := range cursorPreviews("NoSuchTheme", 30) {
		assert.Nil(t, img)
	}
}
