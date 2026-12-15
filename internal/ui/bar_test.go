package ui

import (
	"testing"

	"github.com/FyshOS/appie"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	wmTest "fyshos.com/tyde/test"
	wmTheme "fyshos.com/tyde/theme"

	"github.com/stretchr/testify/assert"
)

type dummyIcon struct {
	name string
}

func (d *dummyIcon) Actions() []appie.Action {
	return nil
}

func (d *dummyIcon) Categories() []string {
	return []string{}
}

func (d *dummyIcon) Name() string {
	return d.name
}

func (d *dummyIcon) Hidden() bool {
	return false
}

func (d *dummyIcon) Icon(theme string, size int) fyne.Resource {
	return fyne.NewStaticResource("test.png", []byte{})
}

func (d *dummyIcon) MimeTypes() []string {
	return []string{}
}

func (d *dummyIcon) Run([]string) error {
	// no-op
	return nil
}

func (d *dummyIcon) RunWithParameters([]string, []string) error {
	// no-op
	return nil
}

func (d *dummyIcon) Source() *appie.AppSource {
	// no-op
	return nil
}

func testBar(icons []string) *bar {
	testBar := newBar(wmTest.NewDesktopWithWM(&embededWM{}))
	testBar.children = []fyne.CanvasObject{} // remove divider, then we add it again later
	for _, name := range icons {
		icon := testBar.createIcon(&dummyIcon{name: name}, nil)
		if icon != nil {
			testBar.append(icon)
		}
	}
	return testBar
}

func TestAppBar_Append(t *testing.T) {
	icons := []string{"fyne", "fyne", "fyne", "fyne"}
	testBar := testBar(icons)
	assert.Equal(t, len(icons), len(testBar.children))
	testBar.appendSeparator()
	assert.Equal(t, len(icons)+1, len(testBar.children))
	win := wmTest.NewWindow("")
	icon := testBar.createIcon(&dummyIcon{}, win)
	testBar.append(icon)
	assert.Equal(t, len(icons)+2, len(testBar.children))
	testBar.removeFromTaskbar(icon)
	assert.Equal(t, len(icons)+1, len(testBar.children))
}

func TestAppBarBackground(t *testing.T) {
	icons := []string{"fyne"}
	testBar := testBar(icons)
	testBar.disableTaskbar = true

	bg := test.WidgetRenderer(testBar).(*barRenderer).background
	assert.Equal(t, wmTheme.WidgetPanelBackground(), bg.(*canvas.Rectangle).FillColor)
	assert.Equal(t, wmTheme.NarrowBarWidth, bg.Size().Width)
}

func TestIconsAndIconThemeChange(t *testing.T) {
	testBar := testBar(nil)

	assert.Equal(t, 0, len(testBar.icons))
	testBar.desk.Settings().(*wmTest.Settings).SetLauncherIcons([]string{"App1", "App2", "App3"})
	testBar.updateIconOrder()

	assert.Equal(t, 3, len(testBar.icons))

	testBar.desk.Settings().(*wmTest.Settings).SetIconTheme("Maximize")
	testBar.updateIcons()

	assert.Equal(t, "Maximize", testBar.desk.Settings().IconTheme())
	assert.Equal(t, theme.SearchIcon(), testBar.children[0].(*barIcon).resource)
	assert.Equal(t, wmTheme.MaximizeIcon, testBar.children[1].(*barIcon).resource)

	testBar.desk.Settings().(*wmTest.Settings).SetIconTheme("TestIconTheme")
	testBar.updateIcons()

	assert.Equal(t, "TestIconTheme", testBar.desk.Settings().IconTheme())
	assert.Equal(t, wmTheme.IconsIcon, testBar.children[1].(*barIcon).resource)
}

func TestIconOrderChange(t *testing.T) {
	testBar := testBar(nil)

	assert.Equal(t, 0, len(testBar.icons))

	testBar.desk.Settings().(*wmTest.Settings).SetLauncherIcons([]string{"App1", "App2", "App3"})
	testBar.updateIconOrder()
	assert.Equal(t, theme.SearchIcon(), testBar.children[0].(*barIcon).resource)
	assert.Equal(t, "App1", testBar.children[1].(*barIcon).appData.Name())
	assert.Equal(t, "App2", testBar.children[2].(*barIcon).appData.Name())
	assert.Equal(t, "App3", testBar.children[3].(*barIcon).appData.Name())

	testBar.desk.Settings().(*wmTest.Settings).SetLauncherIcons([]string{"App3", "App1", "App2"})
	testBar.updateIconOrder()
	assert.Equal(t, "App3", testBar.children[1].(*barIcon).appData.Name())
	assert.Equal(t, "App1", testBar.children[2].(*barIcon).appData.Name())
	assert.Equal(t, "App2", testBar.children[3].(*barIcon).appData.Name())
}

func TestIconSizeChange(t *testing.T) {
	testBar := testBar(nil)

	testBar.desk.Settings().(*wmTest.Settings).SetLauncherIcons([]string{"App1", "App2", "App3"})
	testBar.updateIconOrder()

	assert.Equal(t, testBar.iconSize(), testBar.icons[0].Size().Width)
}

func TestIconTaskbarDisabled(t *testing.T) {
	testBar := testBar(nil)

	testBar.desk.Settings().(*wmTest.Settings).SetLauncherIcons([]string{"App1", "App2", "App3"})
	testBar.updateIconOrder()

	separatorTest := false
	if len(testBar.icons) == len(testBar.children)-2 {
		separatorTest = true
	}
	assert.Equal(t, true, separatorTest)

	icon := testBar.createIcon(wmTest.NewAppData("dummy"), wmTest.NewWindow(""))
	testBar.append(icon)

	taskbarIconTest := false
	if testBar.children[len(testBar.children)-1].(*barIcon).windowData != nil {
		taskbarIconTest = true
	}
	assert.Equal(t, true, taskbarIconTest)

	testBar.desk.Settings().(*wmTest.Settings).SetLauncherDisableTaskbar(true)
	testBar.updateIconOrder()
	testBar.updateTaskbar()

	// Last Child at this point should not be the separator or a taskbar icon
	taskbarIconTest = false
	if testBar.children[len(testBar.children)-1].(*barIcon).windowData == nil {
		taskbarIconTest = true
	}
	assert.Equal(t, true, taskbarIconTest)
}
