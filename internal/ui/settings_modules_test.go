package ui

import (
	"runtime"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/assert"

	"fyshos.com/tyde/modules/clipboard"
)

func TestMissingFrom(t *testing.T) {
	assert.Equal(t, []string{"b"}, missingFrom([]string{"a", "b", "c"}, []string{"c", "a"}))
	assert.Empty(t, missingFrom([]string{"a"}, []string{"a"}))
	assert.Equal(t, []string{"a"}, missingFrom([]string{"a"}, nil))
}

func TestLoadModuleNames(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("the clipboard module is not a default here")
	}
	a := test.NewApp()
	defer a.Quit()
	prefs := a.Preferences()
	d := &deskSettings{}

	// a new user gets the defaults
	d.loadModuleNames()
	assert.Equal(t, defaultModuleNames(), d.moduleNames)

	// settings saved before the clipboard module existed, with a default turned off
	old := missingFrom(defaultModuleNames(), []string{clipboard.ModuleName, "Updates"})
	prefs.SetString("modulenames", strings.Join(old, "|"))
	prefs.SetStringList("modulesdisabled", nil)
	d.loadModuleNames()
	assert.Contains(t, d.moduleNames, clipboard.ModuleName)
	assert.NotContains(t, d.moduleNames, "Updates")
	assert.Equal(t, []string{"Updates"}, prefs.StringList("modulesdisabled"))
	assert.Contains(t, prefs.String("modulenames"), clipboard.ModuleName)

	// a module that becomes a default later needs nothing more
	prefs.SetString("modulenames", "Sound")
	prefs.SetStringList("modulesdisabled", missingFrom(defaultModuleNames(), []string{"Sound", "Network"}))
	d.loadModuleNames()
	assert.Equal(t, []string{"Sound", "Network"}, d.moduleNames)

	// no modules at all is respected
	prefs.SetString("modulenames", "")
	prefs.SetStringList("modulesdisabled", defaultModuleNames())
	d.loadModuleNames()
	assert.Empty(t, d.moduleNames)
}

func TestSetModuleNames_RecordsDisabledDefaults(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("the clipboard module is not a default here")
	}
	a := test.NewApp()
	defer a.Quit()
	d := &deskSettings{}

	d.setModuleNames(missingFrom(defaultModuleNames(), []string{clipboard.ModuleName}))
	assert.Equal(t, []string{clipboard.ModuleName}, a.Preferences().StringList("modulesdisabled"))

	d.loadModuleNames()
	assert.NotContains(t, d.moduleNames, clipboard.ModuleName, "turned off, it stays off")
}
