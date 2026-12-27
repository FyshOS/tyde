package status

import (
	"errors"
	"image/color"
	"os/exec"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"github.com/stretchr/testify/assert"
)

func TestCPUUsage(t *testing.T) {
	assert.Equal(t, float32(0.25), cpuUsage(50, 200))
	assert.Equal(t, float32(0), cpuUsage(0, 0))
}

func TestLoadGraph_Add(t *testing.T) {
	test.NewTempApp(t)
	g := newLoadGraph("CPU")
	g.add(0.424)
	assert.Equal(t, "42%", g.value.Text)

	for i := 0; i < sysMonitorHistory+10; i++ {
		g.add(1)
	}
	assert.Len(t, g.samples, sysMonitorHistory)
}

func TestLoadGraph_Draw(t *testing.T) {
	test.NewTempApp(t)
	g := newLoadGraph("CPU")
	g.add(1)
	g.add(0.5)
	g.add(0)

	img := g.draw(10, 10)
	clear := color.NRGBA{}
	assert.Equal(t, clear, img.At(6, 9)) // before the first sample
	assert.NotEqual(t, clear, img.At(7, 0))
	assert.Equal(t, clear, img.At(8, 4))
	assert.NotEqual(t, clear, img.At(8, 5))
	assert.Equal(t, clear, img.At(9, 8))
	assert.NotEqual(t, clear, img.At(9, 9)) // idle still leaves a trace
}

func TestLoadGraphLayout(t *testing.T) {
	test.NewTempApp(t)
	g := newLoadGraph("CPU")
	g.add(0.5)

	g.Resize(fyne.NewSize(96, 36))
	assert.Equal(t, g.name.Position().Y, g.value.Position().Y)
	assert.Greater(t, g.value.Position().X, g.name.Position().X)

	g.Resize(fyne.NewSize(36, 36))
	assert.Greater(t, g.value.Position().Y, g.name.Position().Y)
}

func TestLoadGraph_ThemeChange(t *testing.T) {
	a := test.NewTempApp(t)
	g := newLoadGraph("CPU")
	w := test.NewWindow(g)
	defer w.Close()
	g.add(0.5)

	a.Settings().SetTheme(test.NewTheme())
	assert.Equal(t, theme.Color(theme.ColorNameForeground), g.name.Color)
	assert.Equal(t, theme.Color(theme.ColorNameForeground), g.value.Color)
	assert.Equal(t, borderColor(), g.top.FillColor)
	assert.Equal(t, borderColor(), g.bottom.FillColor)
	assert.Equal(t, fyne.NewPos(0, sysMonitorBorder), g.raster.Position())
	assert.Equal(t, g.Size().Width, g.raster.Size().Width)
	line := g.draw(1, 10).At(0, 5)
	r, gr, b, _ := theme.Color(theme.ColorNamePrimary).RGBA()
	lr, lg, lb, _ := line.RGBA()
	assert.Equal(t, []uint32{r >> 8, gr >> 8, b >> 8}, []uint32{lr >> 8, lg >> 8, lb >> 8})
}

func TestLoadGraph_Draw_UsageColours(t *testing.T) {
	test.NewTempApp(t)
	g := newLoadGraph("CPU")
	g.add(0.5)
	g.add(0.8)
	g.add(0.95)

	img := g.draw(3, 10)
	assert.Equal(t, lineColor(theme.ColorNamePrimary), img.At(0, 5))
	assert.Equal(t, lineColor(theme.ColorNameWarning), img.At(1, 2))
	assert.Equal(t, lineColor(theme.ColorNameError), img.At(2, 0))
}

func TestLoadGraph_Tapped(t *testing.T) {
	test.NewTempApp(t)
	g := newLoadGraph("CPU")
	test.Tap(g) // nothing to do is fine

	taps := 0
	g.onTapped = func() { taps++ }
	test.Tap(g)
	assert.Equal(t, 1, taps)
}

func TestOpenFyshEye(t *testing.T) {
	origLook, origStart := lookPath, startCommand
	defer func() { lookPath, startCommand = origLook, origStart }()

	var args []string
	startCommand = func(cmd *exec.Cmd) error {
		args = cmd.Args
		return errors.New("not run in tests")
	}

	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	openFyshEye()
	assert.Nil(t, args) // not installed

	lookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	openFyshEye()
	assert.Equal(t, []string{"/usr/bin/fysheye", "-tab", "resources"}, args)
}

func TestNetRate(t *testing.T) {
	assert.Equal(t, float32(500), netRate(3000, 2000, time.Second*2))
	assert.Equal(t, float32(0), netRate(1000, 2000, time.Second*2)) // counter went backwards
}

func TestFormatRate(t *testing.T) {
	assert.Equal(t, "0.0K", formatRate(0))
	assert.Equal(t, "0.5K", formatRate(512))
	assert.Equal(t, "340K", formatRate(340*1024))
	assert.Equal(t, "1.5M", formatRate(1.5*1024*1024))
	assert.Equal(t, "25M", formatRate(25*1024*1024))
	assert.Equal(t, "1.0M", formatRate(1000*1024))
}

func TestSplitGraph_Draw(t *testing.T) {
	test.NewTempApp(t)
	g := newSplitGraph("NET")
	line := lineColor(theme.ColorNamePrimary)
	clear := color.NRGBA{}

	g.addSplit(sysMonitorMinScale/2, 0) // below the least scale, so half of its half
	img := g.draw(2, 20)
	assert.Equal(t, line, img.At(1, 15))
	assert.Equal(t, line, img.At(1, 0)) // idle upload still leaves a trace
	assert.Equal(t, clear, img.At(1, 1))

	g.addSplit(sysMonitorMinScale*4, sysMonitorMinScale*2) // the peak, never a warning
	img = g.draw(2, 20)
	assert.Equal(t, line, img.At(1, 10)) // download fills the bottom half
	assert.Equal(t, line, img.At(1, 4))  // upload hangs half way down the top
	assert.Equal(t, clear, img.At(1, 7))
	assert.Equal(t, line, img.At(0, 19)) // the first sample is now tiny
	assert.Equal(t, "128K", g.value.Text)
	assert.Equal(t, "64K", g.upperValue.Text)
}

func TestSplitGraph_Layout(t *testing.T) {
	test.NewTempApp(t)
	g := newSplitGraph("NET")
	g.addSplit(2048, 1024)

	g.Resize(fyne.NewSize(60, 36))
	assert.Equal(t, g.name.Position().Y, g.upperValue.Position().Y)
	assert.Greater(t, g.value.Position().Y, g.upperValue.Position().Y)

	g.Resize(fyne.NewSize(36, 36))
	assert.Greater(t, g.name.Position().Y, g.upperValue.Position().Y)
	assert.Greater(t, g.value.Position().Y, g.name.Position().Y)
}

func TestSysMonitorLayout(t *testing.T) {
	a, b, c := canvas.NewRectangle(nil), canvas.NewRectangle(nil), canvas.NewRectangle(nil)
	cells := container.New(&sysMonitorLayout{}, a, b, c)
	cells.Resize(fyne.NewSize(188, 36))

	assert.Equal(t, a.Size(), c.Size())
	assert.Equal(t, float32(36), a.Size().Height)
	assert.InDelta(t, 188, c.Position().X+c.Size().Width, 0.01)
	assert.Greater(t, b.Position().X, a.Size().Width)
}
