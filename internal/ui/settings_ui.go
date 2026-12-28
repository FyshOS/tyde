package ui

import (
	"embed"
	"fmt"
	"image/color"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	deskDriver "fyne.io/fyne/v2/driver/desktop"
	"github.com/FyshOS/appie"
	"github.com/FyshOS/backgrounds/abstract"
	"github.com/FyshOS/screens/pkg/screenmanager"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/cmd/fyne_settings/settings"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"fyshos.com/tyde"
	"fyshos.com/tyde/modules/ai"
	"fyshos.com/tyde/modules/desktops"
	"fyshos.com/tyde/modules/updates"
	wmtheme "fyshos.com/tyde/theme"
	"fyshos.com/tyde/wm"
	"github.com/godbus/dbus/v5"
)

const (
	// themeNameSystem is the Fyne built-in, so choosing it clears the theme.
	themeNameSystem = "system"

	// themeNameDefault is the theme a FyshOS install ships in its Fyne config.
	themeNameDefault = "fyshos"
)

// themeInfo is how one theme is introduced in the settings list.
type themeInfo struct {
	title       string
	description string
}

// bundledThemeInfo describes the themes that ship with the desktop.
var bundledThemeInfo = map[string]themeInfo{
	themeNameDefault: {"FyshOS", "Deep ocean blues with a cyan accent"},
	themeNameSystem:  {"System", "The stock Fyne colours, light or dark"},
	"neon":           {"Neon", "Funky orange, blues and purples"},
	"matrix":         {"Matrix", "Movie-esque greens on black"},
	"sur":            {"Sur", "Soft greys with a blue accent, light or dark"},
}

//go:embed "themes/*"
var bundledThemes embed.FS

type settingsUI struct {
	settings *deskSettings
	win      fyne.Window
	panel    *widgetPanel // owning panel, so the Account tab can refresh its avatar

	launcherIcons []string

	netConn *dbus.Conn    // system bus backing the Network tab, closed with the window
	fprint  *fprintClient // fprintd connection backing the Account tab, closed with the window
}

func (d *settingsUI) populateThemeIcons(box *fyne.Container, theme string) {
	box.Objects = nil
	for _, appName := range d.launcherIcons {
		appData := tyde.Instance().IconProvider().FindAppFromName(appName)
		if appData == nil { // if app was removed!
			continue
		}
		iconRes := wmtheme.ThemedAppIcon(appData.Icon(theme, int(32*tyde.Instance().Screens().Primary().CanvasScale())))
		icon := widget.NewIcon(iconRes)
		box.Add(icon)
	}
	box.Refresh()
}

func (d *settingsUI) loadAppearanceScreen() fyne.CanvasObject {
	clockLabel := widget.NewLabelWithStyle("Clock Format", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	clockFormat := &widget.RadioGroup{Options: []string{"12h", "24h"}, Required: true, Horizontal: true}
	clockFormat.SetSelected(d.settings.ClockFormatting())
	clockFormat.OnChanged = func(s string) {
		d.settings.setClockFormatting(s)
	}

	layoutLabel := widget.NewLabelWithStyle("Layout", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	narrowWidget := widget.NewCheck("Narrow Widget Bar", nil)
	narrowWidget.Checked = d.settings.NarrowWidgetPanel()
	narrowWidget.OnChanged = func(b bool) {
		d.settings.setNarrowWidgetPanel(b)
	}

	effectsLabel := widget.NewLabelWithStyle("Effects", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	noShadows := widget.NewCheck("Disable Window Shadows", d.settings.setDisableWindowShadows)
	noShadows.Checked = d.settings.DisableWindowShadows()
	noAlpha := widget.NewCheck("Disable Window Transparency", d.settings.setDisableWindowAlpha)
	noAlpha.Checked = d.settings.DisableWindowAlpha()
	no3D := widget.NewCheck("Disable 3D Animations", d.settings.setDisable3DAnimations)
	no3D.Checked = d.settings.Disable3DAnimations()

	borderButtonLabel := widget.NewLabelWithStyle("Border Button Position", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	borderButton := &widget.Select{Options: []string{"Left", "Right"}}
	borderButton.SetSelected(d.settings.BorderButtonPosition())
	borderButton.OnChanged = func(s string) {
		d.settings.setBorderButtonPosition(s)
	}

	saverLabel := widget.NewLabelWithStyle("Screensaver", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	saverType := &widget.RadioGroup{Options: []string{"FyshOS", "XScreensaver"}, Required: true, Horizontal: true}
	saverType.SetSelected(d.settings.ScreenSaverType())
	saverType.OnChanged = func(s string) {
		// TODO if s == "XScreensaver" disable the saverClock and saverText
		d.settings.setScreenSaver(s)
	}
	saverText := widget.NewEntry()
	saverText.SetText(d.settings.ScreenSaverLabel())
	saverText.OnChanged = func(s string) {
		d.settings.setScreenSaverLabel(s)
	}
	saverClock := widget.NewCheck("Clock", nil)
	saverClock.Checked = d.settings.ScreenSaverClock()
	saverClock.OnChanged = func(b bool) {
		d.settings.setScreenSaverClock(b)
	}

	computer := newComputerTypeChoice(d.settings.ComputerType(), d.settings.setComputerType)
	time := container.NewBorder(nil, nil, clockLabel, clockFormat)
	lay := container.NewBorder(nil, nil, layoutLabel, narrowWidget)
	border := container.NewBorder(nil, nil, borderButtonLabel, borderButton)
	effects := container.NewBorder(nil, nil, effectsLabel, container.NewVBox(noShadows, noAlpha, no3D))
	saver := container.NewBorder(nil, nil, saverLabel, saverType)
	saverPref := container.NewGridWithColumns(2, layout.NewSpacer(),
		container.NewBorder(nil, nil, widget.NewLabel("Label:"), saverClock, saverText))
	return container.NewVBox(newThemeModeChoice(), computer, time, lay, border, effects, saver, saverPref)
}

func (d *settingsUI) loadBackgroundScreen() fyne.CanvasObject {
	current := fyne.CurrentApp().Preferences().String("background")
	set := fyne.CurrentApp().Settings()

	// Live preview of the chosen background, rendered inside a monitor surround.
	screen := canvas.NewImageFromFile("")
	screen.ScaleMode = canvas.ImageScaleFastest

	// Solid colour drawn behind an image file, shown wherever it does not cover.
	fileColor := ParseHexColor(d.settings.BackgroundColor())
	screenColor := canvas.NewRectangle(fileColor)
	preview := container.NewCenter(monitorSurround(screen, screenColor))

	// Abstract: a grid of the bundled designs to pick from.
	designs := abstract.All()
	design := 0
	for i, a := range designs {
		if abstractBackgroundKey(a) == current {
			design = i
		}
	}
	designGrid := widget.NewGridWrap(
		func() int { return len(designs) },
		func() fyne.CanvasObject {
			thumb := canvas.NewImageFromResource(nil)
			thumb.FillMode = canvas.ImageFillCover
			thumb.ScaleMode = canvas.ImageScaleFastest
			thumb.SetMinSize(fyne.NewSize(96, 54))
			return container.NewPadded(thumb)
		},
		func(id widget.GridWrapItemID, o fyne.CanvasObject) {
			thumb := o.(*fyne.Container).Objects[0].(*canvas.Image)
			thumb.Resource = designs[id].Load(set.Theme(), set.ThemeVariant()).(*canvas.Image).Resource
			thumb.Refresh()
		},
	)

	// Image file: the path, how it fills the screen and the colour behind it.
	bgPath := widget.NewEntry()
	bgPath.SetPlaceHolder("Choose an image")
	if !IsBundledBackground(current) {
		bgPath.SetText(current)
	}

	bgDialog := dialog.NewFileOpen(func(file fyne.URIReadCloser, err error) {
		if err != nil || file == nil {
			return
		}

		// not advisable for cross-platform but we are desktop only
		path := file.URI().String()[7:]
		_ = file.Close()

		bgPath.SetText(path)
	}, d.win)
	bgDialog.SetFilter(storage.NewExtensionFileFilter([]string{".jpg", ".jpeg", ".png", ".svg"}))
	if dir, err := getPicturesDir(); err == nil {
		bgDialog.SetLocation(dir)
	} else {
		fyne.LogError("error finding pictures dir, falling back to home directory", err)
	}
	bgBrowse := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
		bgDialog.Show()
	})

	fillSelect := widget.NewSelect(backgroundFillModes, nil)
	fillSelect.SetSelected(d.settings.BackgroundFill())

	// One tab per kind of background, each showing available options that apply.
	defaultPreview, abstractPreview, filePreview := container.NewStack(), container.NewStack(), container.NewStack()
	fileOptions := container.NewVBox()
	defaultTab := container.NewTabItem("Theme default", defaultPreview)
	abstractTab := container.NewTabItem("Abstract",
		container.NewBorder(abstractPreview, nil, nil, nil, designGrid))
	fileTab := container.NewTabItem("Image file",
		container.NewBorder(fileOptions, nil, nil, nil, filePreview))
	source := container.NewAppTabs(defaultTab, abstractTab, fileTab)

	// selected returns the background setting for the current choices.
	selected := func() string {
		switch source.Selected() {
		case abstractTab:
			return abstractBackgroundKey(designs[design])
		case fileTab:
			return bgPath.Text
		default:
			return ""
		}
	}

	refreshPreview := func() {
		if choice := selected(); IsBundledBackground(choice) {
			// Bundled designs always cover the screen, so no colour shows behind.
			screen.File = ""
			screen.Resource = BundledBackground(choice).Load(set.Theme(), set.ThemeVariant()).(*canvas.Image).Resource
			screen.FillMode = canvas.ImageFillCover
		} else {
			screen.Resource = nil
			screen.File = choice
			screen.FillMode = backgroundFillMode(fillSelect.Selected)
		}
		screen.Refresh()
	}

	// A small swatch showing the currently selected background colour.
	colorSwatch := canvas.NewRectangle(fileColor)
	colorSwatch.CornerRadius = theme.Size(theme.SizeNameInputRadius)
	colorSwatch.SetMinSize(fyne.NewSize(24, 24))

	colorButton := widget.NewButtonWithIcon("Colour", theme.ColorChromaticIcon(), func() {
		picker := dialog.NewColorPicker("Background colour", "Colour drawn behind the image",
			func(c color.Color) {
				fileColor = color.NRGBAModel.Convert(c).(color.NRGBA)
				screenColor.FillColor = c
				screenColor.Refresh()
				colorSwatch.FillColor = c
				colorSwatch.Refresh()
			}, d.win)
		picker.Advanced = true
		picker.SetColor(fileColor)
		picker.Show()
	})
	colorControls := container.NewHBox(container.NewCenter(colorSwatch), colorButton)
	fileOptions.Add(container.NewBorder(nil, nil, nil, bgBrowse, bgPath))
	fileOptions.Add(container.NewBorder(nil, nil, widget.NewLabel("Fill"), colorControls, fillSelect))

	showPreview := func(tab *container.TabItem) {
		for holder, owner := range map[*fyne.Container]*container.TabItem{
			defaultPreview: defaultTab, abstractPreview: abstractTab, filePreview: fileTab,
		} {
			holder.Objects = nil
			if owner == tab {
				holder.Objects = []fyne.CanvasObject{preview}
			}
			holder.Refresh()
		}
		refreshPreview()
	}
	source.OnSelected = showPreview
	designGrid.OnSelected = func(id widget.GridWrapItemID) {
		design = id
		refreshPreview()
	}
	fillSelect.OnChanged = func(string) {
		refreshPreview()
	}
	bgPath.OnChanged = func(string) {
		refreshPreview()
	}
	set.AddListener(func(fyne.Settings) {
		designGrid.Refresh() // the designs follow the theme variant
		refreshPreview()
	})

	designGrid.Select(design)
	switch {
	case current == "":
		source.Select(defaultTab)
	case IsBundledBackground(current):
		source.Select(abstractTab)
	default:
		source.Select(fileTab)
	}
	showPreview(source.Selected())

	applyButton := container.NewHBox(layout.NewSpacer(),
		&widget.Button{Text: "Apply", Importance: widget.HighImportance, OnTapped: func() {
			d.settings.setBackground(selected())
			if source.Selected() == fileTab {
				d.settings.setBackgroundFill(fillSelect.Selected)
				d.settings.setBackgroundColor(HexColor(fileColor))
			}
		}})

	return container.NewBorder(nil, applyButton, nil, nil, source)
}

// monitorSurround wraps the given screen image in a simple monitor-shaped frame:
// a dark bezel around the screen area sitting on a small stand. The screen area
// matches the aspect ratio of the primary display so the preview is faithful.
func monitorSurround(screen *canvas.Image, screenColor *canvas.Rectangle) fyne.CanvasObject {
	frameColor := color.NRGBA{R: 0x2b, G: 0x2b, B: 0x2b, A: 0xff}

	const previewHeight = 144
	previewWidth := float32(previewHeight) * 16.0 / 9.0 // default 16:9
	if screens := tyde.Instance().Screens(); screens != nil {
		if primary := screens.Primary(); primary != nil && primary.Height > 0 {
			previewWidth = float32(previewHeight) * float32(primary.Width) / float32(primary.Height)
		}
	}
	screen.SetMinSize(fyne.NewSize(previewWidth, previewHeight))

	bezel := canvas.NewRectangle(frameColor)
	bezel.CornerRadius = theme.Size(theme.SizeNameInputRadius)
	display := container.NewStack(bezel, container.NewPadded(container.NewStack(screenColor, screen)))

	neck := canvas.NewRectangle(frameColor)
	neck.SetMinSize(fyne.NewSize(28, 14))
	base := canvas.NewRectangle(frameColor)
	base.CornerRadius = theme.Size(theme.SizeNameInputRadius)
	base.SetMinSize(fyne.NewSize(96, 8))
	stand := container.NewVBox(container.NewCenter(neck), container.NewCenter(base))

	return container.NewVBox(display, stand)
}

func (d *settingsUI) populateOrderList(list *fyne.Container, add fyne.CanvasObject) {
	var icons []fyne.CanvasObject
	for i, appName := range d.launcherIcons {
		index := i // capture
		appData := tyde.Instance().IconProvider().FindAppFromName(appName)
		if appData == nil {
			continue // uninstalled?
		}
		left := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() {
			d.launcherIcons[index-1], d.launcherIcons[index] = d.launcherIcons[index], d.launcherIcons[index-1]
			d.populateOrderList(list, add)
		})
		if index <= 0 {
			left.Disable()
		}

		remove := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			if index == 0 {
				d.launcherIcons = d.launcherIcons[1:]
			} else if index == len(d.launcherIcons)-1 {
				d.launcherIcons = d.launcherIcons[:len(d.launcherIcons)-1]
			} else {
				d.launcherIcons = append(d.launcherIcons[:index], d.launcherIcons[index+1])
			}
			d.populateOrderList(list, add)
		})

		right := widget.NewButtonWithIcon("", theme.NavigateNextIcon(), func() {
			d.launcherIcons[index+1], d.launcherIcons[index] = d.launcherIcons[index], d.launcherIcons[index+1]
			d.populateOrderList(list, add)
		})
		if index >= len(d.launcherIcons)-1 {
			right.Disable()
		}
		iconRes := wmtheme.ThemedAppIcon(appData.Icon(d.settings.IconTheme(), int(32*tyde.Instance().Screens().Primary().CanvasScale())))
		icon := canvas.NewImageFromResource(iconRes)
		icon.FillMode = canvas.ImageFillContain
		icon.SetMinSize(fyne.NewSquareSize(32))
		label := widget.NewLabelWithStyle(appName, fyne.TextAlignCenter, fyne.TextStyle{})
		hbox := container.NewVBox(icon, label, container.NewHBox(left, remove, right))
		icons = append(icons, hbox)
	}

	icons = append(icons, add)
	list.Objects = icons
	list.Refresh()
}

// loadIconsScreen configures the icons pinned to the app bar and the theme they are drawn from.
func (d *settingsUI) loadIconsScreen() fyne.CanvasObject {
	addButton := widget.NewButtonWithIcon("", theme.ContentAddIcon(), func() {})
	addIcon := canvas.NewImageFromResource(theme.ContentAddIcon())
	addIcon.FillMode = canvas.ImageFillContain
	addIcon.SetMinSize(fyne.NewSquareSize(32))
	addItem := container.NewVBox(addIcon, widget.NewLabel("Add Icon"), addButton)
	orderList := container.NewHBox()
	d.populateOrderList(orderList, addItem)

	addButton.OnTapped = func() {
		p := newAppPicker(func(data appie.AppData, _ int) {
			d.launcherIcons = append(d.launcherIcons, data.Name())
			d.populateOrderList(orderList, addItem)
		})
		p.show()
	}

	bar := container.NewHScroll(orderList)

	disableTaskbar := widget.NewCheck("Disable Taskbar", nil)
	disableTaskbar.SetChecked(d.settings.LauncherDisableTaskbar())

	iconTheme := d.settings.IconTheme()
	themeIcons := container.NewHBox()
	d.populateThemeIcons(themeIcons, iconTheme)
	themeSelect := widget.NewSelect(tyde.Instance().IconProvider().AvailableThemes(), func(name string) {
		iconTheme = name
		tyde.Instance().IconProvider().ClearCache() // or the preview shows what was loaded before
		d.populateThemeIcons(themeIcons, name)
	})
	themeSelect.Selected = iconTheme
	themeHelp := widget.NewLabel("Icons missing from the chosen theme are taken from other installed themes.")
	themeHelp.Wrapping = fyne.TextWrapWord

	details := container.NewVBox(disableTaskbar,
		widget.NewSeparator(), widget.NewRichTextFromMarkdown("## Icon Theme"),
		container.NewBorder(nil, nil, themeSelect, nil, container.NewHScroll(themeIcons)), themeHelp)

	applyButton := container.NewHBox(layout.NewSpacer(),
		&widget.Button{Text: "Apply", Importance: widget.HighImportance, OnTapped: func() {
			d.settings.setLauncherDisableTaskbar(disableTaskbar.Checked)
			d.settings.setLauncherIcons(d.launcherIcons)
			d.settings.setIconTheme(iconTheme)
		}})

	return container.NewBorder(nil, applyButton, nil, nil,
		container.NewVBox(widget.NewRichTextFromMarkdown("## App Bar"), bar, details))
}

// loadNetworkScreen builds the Wi-Fi management tab from our networks app package.
func (d *settingsUI) loadNetworkScreen() fyne.CanvasObject {
	nm, conn, err := newWifiNetworks(d.win)
	if err != nil {
		msg := widget.NewLabel("Wi-Fi management is unavailable.\n\n" + err.Error())
		msg.Wrapping = fyne.TextWrapWord
		return container.NewCenter(msg)
	}
	d.netConn = conn
	return nm
}

func (d *settingsUI) loadModulesScreen() fyne.CanvasObject {
	var modules, launchers []fyne.CanvasObject

	applyModules := func() {
		var names []string
		for _, item := range modules {
			check := item.(*widget.Check)
			if check.Checked {
				names = append(names, check.Text)
			}
		}
		for _, item := range launchers {
			check := item.(*widget.Check)
			if check.Checked {
				names = append(names, "Launcher:"+check.Text)
			}
		}

		d.settings.setModuleNames(names)
	}

	for _, mod := range tyde.AvailableModules() {
		name := mod.Name
		enabled := isModuleEnabled(name, d.settings)

		check := widget.NewCheck(name, func(bool) {})
		check.SetChecked(enabled)
		check.OnChanged = func(_ bool) {
			applyModules()
		}

		if strings.Index(name, "Launcher:") == 0 {
			check.SetText(name[9:])
			launchers = append(launchers, check)
		} else {
			modules = append(modules, check)
		}
	}
	return container.NewGridWithColumns(2,
		container.NewBorder(widget.NewRichTextFromMarkdown("## Modules"), nil, nil, nil,
			container.NewVScroll(container.NewVBox(modules...))),
		container.NewBorder(widget.NewRichTextFromMarkdown("## Launchers"), nil, nil, nil,
			container.NewVScroll(container.NewVBox(launchers...))))
}

// loadAIScreen builds the AI assistant setup: an enable toggle (wired into the
// module enable/disable machinery) above the module's own provider/token panel.
func (d *settingsUI) loadAIScreen() fyne.CanvasObject {
	enable := widget.NewCheck("Enable AI Assistant", nil)
	enable.SetChecked(isModuleEnabled(ai.ModuleName, d.settings))
	enable.OnChanged = func(on bool) {
		names := d.settings.ModuleNames()
		var out []string
		for _, n := range names {
			if n != ai.ModuleName {
				out = append(out, n)
			}
		}
		if on {
			out = append(out, ai.ModuleName)
		}
		d.settings.setModuleNames(out)
	}

	head := container.NewVBox(enable, widget.NewSeparator())
	return container.NewBorder(head, nil, nil, nil, ai.SettingsContent())
}

// loadDesktopsScreen builds the virtual desktop configuration: how many desktops
// to offer, and a name for each.
func (d *settingsUI) loadDesktopsScreen() fyne.CanvasObject {
	names := container.NewVBox()
	var entries []*widget.Entry
	applyNames := func() {
		out := make([]string, len(entries))
		for i, e := range entries {
			out[i] = strings.TrimSpace(e.Text)
		}
		d.settings.setDesktopNames(out)
	}
	populateNames := func() {
		entries = entries[:0]
		items := make([]*widget.FormItem, 0, d.settings.DesktopCount())
		for i := 0; i < d.settings.DesktopCount(); i++ {
			entry := widget.NewEntry()
			entry.PlaceHolder = strconv.Itoa(i + 1)
			if i < len(d.settings.DesktopNames()) {
				entry.Text = d.settings.DesktopNames()[i]
			}
			entry.OnChanged = func(string) { applyNames() }
			entries = append(entries, entry)
			items = append(items, widget.NewFormItem("Desktop "+strconv.Itoa(i+1), entry))
		}
		names.Objects = []fyne.CanvasObject{widget.NewForm(items...)}
		names.Refresh()
	}

	options := make([]string, 0, maxDesktopCount)
	for i := 1; i <= maxDesktopCount; i++ {
		options = append(options, strconv.Itoa(i))
	}
	count := widget.NewSelect(options, func(s string) {
		n, err := strconv.Atoi(s)
		if err != nil || n == d.settings.DesktopCount() {
			return
		}
		d.settings.setDesktopCount(n)
		populateNames()
	})
	count.SetSelected(strconv.Itoa(d.settings.DesktopCount()))
	populateNames()

	return container.NewBorder(
		container.NewVBox(widget.NewRichTextFromMarkdown("## Desktop Spaces"),
			widget.NewForm(widget.NewFormItem("Number of spaces", count)),
			widget.NewSeparator(), widget.NewRichTextFromMarkdown("## Names\n\nLeave blank to show the number.")),
		nil, nil, nil, container.NewVScroll(names),
	)
}

func (d *settingsUI) loadKeyboardScreen() fyne.CanvasObject {
	var names, mods, keys []fyne.CanvasObject
	shortcuts := tyde.Instance().(wm.ShortcutManager).Shortcuts()
	sort.Slice(shortcuts, func(i, j int) bool {
		return strings.Compare(shortcuts[i].ShortcutName(), shortcuts[j].ShortcutName()) < 0
	})

	for _, shortcut := range shortcuts {
		names = append(names, widget.NewLabel(shortcut.ShortcutName()))
		mods = append(mods, widget.NewLabel(modifierToString(shortcut.Modifier, d.settings.modifier)))
		keys = append(keys, widget.NewLabel(string(shortcut.KeyName)))
	}
	modVBox := container.NewVBox(mods...)
	rows := container.NewHBox(
		container.NewBorder(widget.NewRichTextFromMarkdown("## Action"), nil, nil, nil, container.NewVBox(names...)),
		container.NewBorder(widget.NewRichTextFromMarkdown("## Modifier"), nil, nil, nil, modVBox),
		container.NewBorder(widget.NewRichTextFromMarkdown("## Key Name"), nil, nil, nil, container.NewVBox(keys...)),
	)
	grid := container.NewScroll(rows)

	userMod := d.settings.modifier
	modType := widget.NewRadioGroup([]string{"Super", "Alt"}, func(mod string) {
		if mod == "Alt" {
			userMod = fyne.KeyModifierAlt
		} else {
			userMod = fyne.KeyModifierSuper
		}

		var mods []fyne.CanvasObject
		for _, shortcut := range shortcuts {
			mods = append(mods, widget.NewLabel(modifierToString(shortcut.Modifier, userMod)))
		}
		modVBox.Objects = mods
		modVBox.Refresh()

		d.settings.setKeyboardModifier(userMod)
	})
	modType.Horizontal = true
	if d.settings.modifier == fyne.KeyModifierAlt {
		modType.Selected = "Alt"
	} else {
		modType.Selected = "Super"
	}

	top := container.NewVBox(
		container.NewHBox(widget.NewLabel("Preferred modifier key: "), modType),
		widget.NewSeparator(),
	)
	return container.NewBorder(top, nil, nil, nil, grid)
}

// themeListEntry returns the title and description to show for a theme directory,
// falling back to a tidied up version of the name for themes we do not know.
func themeListEntry(name string) themeInfo {
	if info, ok := bundledThemeInfo[name]; ok {
		return info
	}

	return themeInfo{
		title:       cases.Title(language.Make("en")).String(name),
		description: "Custom colours and fonts",
	}
}

// themeMarkdown lays out one entry in the theme list: the name of the theme
// over a line saying how it looks.
func themeMarkdown(info themeInfo) string {
	return fmt.Sprintf("## %s\n\n%s", info.title, info.description)
}

// writeTheme installs the named theme into configDir, over any existing theme.
// Bundled themes are preferred over ones the user has added in customDir.
func writeTheme(name, configDir, customDir string) error {
	in, err := openTheme(name, customDir)
	if err != nil {
		return err
	}
	defer in.Close()

	// Atomically write theme file with a write-then-rename to save multiple change notifications.
	out, err := os.CreateTemp(configDir, "theme-*.json.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name()) // no-op once renamed

	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}

	return os.Rename(out.Name(), filepath.Join(configDir, "theme.json"))
}

// openTheme finds the JSON for a theme by name, preferring the bundled copy
// over one the user has added in customDir.
func openTheme(name, customDir string) (io.ReadCloser, error) {
	// The system entry has no theme.json of its own, just this empty json.
	if name == themeNameSystem {
		return io.NopCloser(strings.NewReader("{}")), nil
	}

	if builtin, err := bundledThemes.Open(filepath.Join("themes", name, "theme.json")); err == nil {
		return builtin, nil
	}

	custom, err := os.Open(filepath.Join(customDir, name, "theme.json"))
	if err != nil {
		return nil, err
	}

	return custom, nil
}

func (d *settingsUI) loadThemeScreen() fyne.CanvasObject {
	var themeList []string

	embedList, _ := bundledThemes.ReadDir("themes")
	currentTheme := fyne.CurrentApp().Preferences().StringWithFallback("currentTheme", themeNameDefault)
	for _, dir := range embedList {
		themeList = append(themeList, dir.Name())
	}

	storageRoot := fyne.CurrentApp().Storage().RootURI()
	themes, _ := storage.Child(storageRoot, "themes")
	list, err := storage.List(themes)
	if err != nil {
		fyne.LogError("Unable to list themes - missing?", err)
	} else {
		for _, l := range list {
			if false { // TODO with 1.21 } !slices.Contains(themeList, l.Name()) {
				themeList = append(themeList, l.Name())
			}
		}
	}

	useTheme := func(name string) error {
		return writeTheme(name, filepath.Dir(storageRoot.Path()), themes.Path())
	}

	// Installing a theme is finished once this app has loaded it, which the
	// settings listener reports, so cover the list from the tap until then.
	var themesWidget *widget.List
	var applying string     // the theme being installed, empty when idle
	var written atomic.Bool // set once its file is in place, off the UI thread
	noticeBG := canvas.NewRectangle(color.Transparent)
	noticeBG.CornerRadius = theme.InputRadiusSize()
	notice := container.NewCenter(container.NewStack(noticeBG,
		container.NewPadded(widget.NewLabel("Applying theme…"))))
	notice.Hide()
	finish := func() {
		applying = ""
		notice.Hide()
		themesWidget.Refresh()
	}
	fyne.CurrentApp().Settings().AddListener(func(fyne.Settings) {
		if applying == "" || !written.Load() {
			return
		}

		currentTheme = applying
		finish()
	})

	themesWidget = widget.NewList(
		func() int {
			return len(themeList)
		},
		func() fyne.CanvasObject {
			install := widget.NewButtonWithIcon("Install", theme.ComputerIcon(), nil)
			preview := &canvas.Image{FillMode: canvas.ImageFillContain}
			preview.SetMinSize(fyne.NewSize(160, 90))
			return container.NewBorder(nil, nil, nil, preview,
				container.NewBorder(nil, install, nil, nil,
					widget.NewRichTextFromMarkdown(themeMarkdown(themeInfo{
						title:       "Theme Name",
						description: "The stock Fyne colours, light or dark",
					}))))
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			outer := o.(*fyne.Container)
			inner := outer.Objects[0].(*fyne.Container)
			b := inner.Objects[1].(*widget.Button)
			themeName := themeList[id]
			if themeName == currentTheme || applying != "" {
				b.Disable()
			} else {
				b.Enable()
			}

			b.OnTapped = func() {
				applying = themeName
				written.Store(false)
				// The wallpaper can come from the theme, so name it before the
				// desktop reloads for the new colours.
				prefs := fyne.CurrentApp().Preferences()
				prefs.SetString("currentTheme", themeName)
				noticeBG.FillColor = theme.Color(theme.ColorNameOverlayBackground)
				notice.Show()
				themesWidget.Refresh()

				runAsync(func() {
					// let the button finish its tap animation before the UI is held up
					time.Sleep(canvas.DurationStandard)
					if err := useTheme(themeName); err != nil {
						fyne.LogError("Unable to apply the "+themeName+" theme", err)
						fyne.Do(func() {
							prefs.SetString("currentTheme", currentTheme)
							finish()
						})
						return
					}
					written.Store(true)
				})
			}
			p := outer.Objects[1].(*canvas.Image)
			if builtin, err := bundledThemes.Open(filepath.Join("themes/", themeList[id], "preview.png")); err == nil {
				data, _ := io.ReadAll(builtin)
				p.Resource = fyne.NewStaticResource(themeList[id]+"/preview.json", data)
				p.File = ""
				_ = builtin.Close()
			} else {
				source := filepath.Join(themes.Path(), themeList[id], "preview.png")
				p.File = source
				p.Resource = nil
			}
			p.Refresh()

			l := inner.Objects[0].(*widget.RichText)
			l.ParseMarkdown(themeMarkdown(themeListEntry(themeList[id])))
		},
	)

	addNew := widget.NewButton("More themes...", func() {
		u, _ := url.Parse("https://fyshos.com/themes")
		_ = fyne.CurrentApp().OpenURL(u)
	})

	custom := container.NewHBox(layout.NewSpacer(), widget.NewButton("Customise...", d.showCustomise))
	return container.NewBorder(nil, custom, nil, nil,
		container.NewBorder(nil, addNew, nil, nil,
			container.NewStack(themesWidget, notice)))
}

// showSettings opens the settings window. A non-empty panel title opens that panel directly.
func (w *widgetPanel) showSettings(panel string) {
	if w.settings != nil {
		if panel != "" && w.settingsNav != nil {
			w.settingsNav.showPanel(panel)
		}
		w.settings.CenterOnScreen()
		w.settings.Show()
		w.settings.(deskDriver.Window).RequestAlwaysOnTop()
		return
	}

	deskSettings := w.desk.Settings().(*deskSettings)
	ui := &settingsUI{
		settings:      deskSettings,
		launcherIcons: deskSettings.LauncherIcons(),
		panel:         w,
	}

	win := fyne.CurrentApp().NewWindow("Tyde Settings")
	ui.win = win

	scale := ui.makeScaleGroup(win)
	screens := screenmanager.New(win)
	screens.OnConfigurationChanged = w.desk.Screens().RefreshScreens
	screenui := container.NewBorder(widget.NewRichTextFromMarkdown("## Screens"), nil, nil, nil, screens)

	groups := []settingsGroup{
		{title: "Appearance", panels: []*settingsPanel{
			{title: "Appearance", icon: (&settings.Settings{}).AppearanceIcon(), build: ui.loadAppearanceScreen},
			{title: "Background", icon: wmtheme.WallpaperIcon, build: ui.loadBackgroundScreen},
			{title: "Cursor", icon: wmtheme.CursorIcon, build: ui.loadCursorScreen},
			{title: "Theme", icon: theme.ColorPaletteIcon(), build: ui.loadThemeScreen},
		}},
		{title: "Desktop", panels: []*settingsPanel{
			{title: "Icons", icon: wmtheme.IconsIcon, build: ui.loadIconsScreen},
			{title: "Keyboard", icon: wmtheme.KeyboardIcon, build: ui.loadKeyboardScreen},
			{title: "Modules", icon: theme.SettingsIcon(), build: ui.loadModulesScreen},
			{title: "AI", icon: ai.Icon, build: ui.loadAIScreen},
		}},
		{title: "System", panels: []*settingsPanel{
			{title: "Account", icon: wmtheme.UserIcon, build: ui.loadAccountScreen},
			{title: "Display", icon: wmtheme.ScreensIcon, build: func() fyne.CanvasObject {
				return container.NewBorder(scale, nil, nil, nil, screenui)
			}},
			{title: "Network", icon: wmtheme.WifiIcon, build: ui.loadNetworkScreen},
			{title: "Time/Date", icon: wmtheme.ClockIcon, build: ui.loadTimeScreen},
		}},
	}

	// Modules with their own settings add a panel while they are enabled.
	for _, mod := range tyde.AvailableModules() {
		if !isModuleEnabled(mod.Name, w.desk.Settings()) {
			continue
		}

		switch mod.Name {
		case desktops.ModuleName:
			groups[1].panels = append(groups[1].panels,
				&settingsPanel{title: "Spaces", icon: theme.GridIcon(), build: ui.loadDesktopsScreen})
		case updates.ModuleName:
			groups[2].panels = append(groups[2].panels,
				&settingsPanel{title: "Updates", icon: wmtheme.UpdateIcon, build: updates.SettingsContent})
		}
	}

	settingsIcon := theme.SettingsIcon()
	win.SetIcon(settingsIcon)
	nav := newSettingsNav(groups, settingsIcon)
	w.settingsNav = nav
	if panel != "" {
		nav.showPanel(panel)
	}
	win.SetOnClosed(func() {
		nav.waveAnim.Stop()
		screens.Close()
		if ui.netConn != nil {
			_ = ui.netConn.Close()
			ui.netConn = nil
		}
		if ui.fprint != nil {
			ui.fprint.close()
			ui.fprint = nil
		}
	})

	win.SetPadded(false)
	win.SetContent(nav.root)
	win.Resize(fyne.NewSize(440, 530))
	nav.waveAnim.Start()

	win.SetCloseIntercept(func() {
		win.Hide()
	})
	w.settings = win
	win.Show()
}

func modifierToString(mods fyne.KeyModifier, userMod fyne.KeyModifier) string {
	var s []string
	if (mods & tyde.UserModifier) != 0 {
		mods |= userMod
	}

	if (mods & fyne.KeyModifierShift) != 0 {
		s = append(s, "Shift")
	}
	if (mods & fyne.KeyModifierControl) != 0 {
		s = append(s, "Control")
	}
	if (mods & fyne.KeyModifierAlt) != 0 {
		s = append(s, "Alt")
	}
	if (mods & fyne.KeyModifierSuper) != 0 {
		if runtime.GOOS == "darwin" {
			s = append(s, "Command")
		} else {
			s = append(s, "Super")
		}
	}
	return strings.Join(s, "+")
}

var (
	picturesDirOnce sync.Once
	picturesDirURI  fyne.ListableURI
	picturesDirErr  error
)

// getPicturesDir resolves the user's Pictures directory. It shells out to
// xdg-user-dir, so the result is cached (it does not change during a session)
// to avoid re-running that on the render thread each time Settings or the
// screenshot dialog is opened.
func getPicturesDir() (fyne.ListableURI, error) {
	picturesDirOnce.Do(func() {
		picturesDirURI, picturesDirErr = resolvePicturesDir()
	})
	return picturesDirURI, picturesDirErr
}

func resolvePicturesDir() (fyne.ListableURI, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	const xdg = "xdg-user-dir"
	if _, err := exec.LookPath(xdg); err == nil {
		cmd := exec.Command(xdg, "PICTURES")

		out, err := cmd.Output()
		location := string(out[:len(out)-1]) // Remove \n at the end
		if err == nil && location != home {
			uri := storage.NewFileURI(location)
			return storage.ListerForURI(uri)
		}
	}

	uri, err := storage.Child(storage.NewFileURI(home), "Pictures")
	if err != nil {
		return nil, err
	}

	return storage.ListerForURI(uri)
}

func (d *settingsUI) makeScaleGroup(w fyne.Window) fyne.CanvasObject {
	s := settings.NewSettings()
	fyneAppearance := s.LoadAppearanceScreen(w)

	preview := fyneAppearance.(*fyne.Container).Objects[0]
	preview.Hide()
	box := fyneAppearance.(*fyne.Container).Objects[1]
	box.(*fyne.Container).Objects[1].Hide() // appearance card

	applyRow := fyneAppearance.(*fyne.Container).Objects[2].(*fyne.Container)
	submit := applyRow.Objects[1].(*widget.Button)
	applyRow.Hide()

	scale := box.(*fyne.Container).Objects[0].(*widget.Card)
	buttons := scale.Content.(*fyne.Container).Objects[1].(*fyne.Container).Objects

	for _, b := range buttons {
		tap := b.(*widget.Button).OnTapped
		b.(*widget.Button).OnTapped = func() {
			tap()
			submit.OnTapped()
		}
	}
	return fyneAppearance
}

func (d *settingsUI) showCustomise() {
	s := settings.NewSettings()
	w := fyne.CurrentApp().NewWindow("Customise Theme")
	fyneAppearance := s.LoadAppearanceScreen(w)

	box := fyneAppearance.(*fyne.Container).Objects[1]
	box.(*fyne.Container).Objects[0].Hide() // scale card

	appearance := box.(*fyne.Container).Objects[1].(*widget.Card)
	appearance.SetTitle("Customise Theme")

	w.SetContent(fyneAppearance)
	w.Show()
}
