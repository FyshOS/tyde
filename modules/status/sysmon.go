package status

import (
	"fmt"
	"image"
	"image/color"
	"os/exec"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"fyshos.com/tyde"
)

// SystemMonitorModuleName is the name of the CPU and memory graph status module.
const SystemMonitorModuleName = "System Monitor"

const (
	// sysMonitorInterval is how often the load is sampled, each sample being one pixel of graph.
	sysMonitorInterval = time.Second * 2
	// sysMonitorHistory is the most samples kept, enough for the widest graph on a dense screen.
	sysMonitorHistory = 512

	sysMonitorTextSize = float32(9)

	// sysMonitorBorder is the thickness of the lines drawn above and below each graph
	sysMonitorBorder = float32(1)

	// usage from which a sample is drawn in the warning and the error colour
	sysMonitorHigh     = float32(0.75)
	sysMonitorVeryHigh = float32(0.9)

	// sysMonitorMinScale is the least a self scaling graph spans, in bytes per
	// second, so that background chatter is not drawn as a busy network.
	sysMonitorMinScale = float32(32 * 1024)
)

var sysMonitorMeta = tyde.ModuleMetadata{
	Name:        SystemMonitorModuleName,
	NewInstance: newSysMonitor,
}

type sysMonitor struct {
	cpu, mem, net *loadGraph
	done          chan struct{}
}

func (s *sysMonitor) Destroy() {
	close(s.done)
}

func (s *sysMonitor) Metadata() tyde.ModuleMetadata {
	return sysMonitorMeta
}

func (s *sysMonitor) StatusAreaWidget() fyne.CanvasObject {
	busy, total, err := readCPUTimes()
	if err != nil {
		return nil
	}

	s.cpu = newLoadGraph("CPU")
	s.cpu.onTapped = openFyshEye
	s.mem = newLoadGraph("RAM")
	s.mem.onTapped = openFyshEye
	s.net = newSplitGraph("NET")
	s.net.onTapped = openFyshEye

	go s.tick(busy, total)
	return container.New(&sysMonitorLayout{}, s.cpu, s.mem, s.net)
}

// tick samples the load until the module is destroyed, CPU use being the share of
// time all the cores together were busy since the previous sample.
func (s *sysMonitor) tick(lastBusy, lastTotal uint64) {
	tick := time.NewTicker(sysMonitorInterval)
	defer tick.Stop()
	lastDown, lastUp, _ := readNetBytes()
	lastTime := time.Now()

	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
		}

		cpu := float32(0)
		if busy, total, err := readCPUTimes(); err == nil {
			cpu = cpuUsage(busy-lastBusy, total-lastTotal)
			lastBusy, lastTotal = busy, total
		}
		mem, _ := readMemoryUsage()

		now := time.Now()
		rx, tx, _ := readNetBytes()
		down := netRate(rx, lastDown, now.Sub(lastTime))
		up := netRate(tx, lastUp, now.Sub(lastTime))
		lastDown, lastUp, lastTime = rx, tx, now

		fyne.Do(func() {
			s.cpu.add(cpu)
			s.mem.add(mem)
			s.net.addSplit(down, up)
		})
	}
}

// openFyshEye shows the resources of the FyshEye system monitor, if it is installed.
func openFyshEye() {
	path, err := lookPath("fysheye")
	if err != nil {
		return
	}

	cmd := exec.Command(path, "-tab", "resources")
	if err := startCommand(cmd); err != nil {
		fyne.LogError("Failed to open FyshEye", err)
		return
	}
	go cmd.Wait() // don't leave a zombie once it is closed
}

var (
	lookPath     = exec.LookPath
	startCommand = (*exec.Cmd).Start
)

func cpuUsage(busy, total uint64) float32 {
	if total == 0 {
		return 0
	}
	return float32(busy) / float32(total)
}

// netRate is the bytes per second transferred between two readings.
func netRate(bytes, last uint64, elapsed time.Duration) float32 {
	if bytes < last || elapsed <= 0 { // an interface went away, taking its count with it
		return 0
	}
	return float32(float64(bytes-last) / elapsed.Seconds())
}

// formatRate writes bytes per second in the few characters there is room for,
// in kilobytes at the least so a quiet network does not flicker through units.
func formatRate(rate float32) string {
	units := []string{"K", "M", "G"}
	unit := 0
	rate /= 1024
	for rate >= 999.5 && unit < len(units)-1 {
		rate /= 1024
		unit++
	}

	if rate < 9.95 {
		return fmt.Sprintf("%.1f%s", rate, units[unit])
	}
	return fmt.Sprintf("%d%s", int(rate+0.5), units[unit])
}

func formatPercent(val float32) string {
	return fmt.Sprintf("%d%%", int(val*100+0.5))
}

// newSysMonitor creates a new module that will graph CPU and memory use in the status area
func newSysMonitor() tyde.Module {
	return &sysMonitor{done: make(chan struct{})}
}

// loadGraph is a history of a value drawn one device pixel per sample,
// newest at the right, with its name and current value written over it.
// A split graph has a second history that hangs from the top, each taking half the height.
type loadGraph struct {
	widget.BaseWidget
	samples  []float32
	upper    []float32 // the second history of a split graph, as long as samples
	onTapped func()

	max    float32              // the value at the top of the graph, or 0 to fit the samples showing
	levels bool                 // colour the high and very high samples
	format func(float32) string // how the latest value is written

	top, bottom *canvas.Rectangle // the lines that bound the graph
	raster      *canvas.Raster
	name, value *canvas.Text
	upperValue  *canvas.Text // only in a split graph
}

func newLoadGraph(name string) *loadGraph {
	g := &loadGraph{max: 1, levels: true, format: formatPercent}
	g.ExtendBaseWidget(g)
	g.top = canvas.NewRectangle(color.Transparent)
	g.bottom = canvas.NewRectangle(color.Transparent)
	g.raster = canvas.NewRaster(g.draw)
	g.name = canvas.NewText(name, color.Transparent)
	g.name.TextSize = sysMonitorTextSize
	g.value = newGraphValue()
	g.applyTheme()
	return g
}

// newSplitGraph creates a graph of two rates that have no limit, so it scales to what is
// showing: the first rises from the bottom and the second hangs from the top.
func newSplitGraph(name string) *loadGraph {
	g := newLoadGraph(name)
	g.max = 0
	g.levels = false
	g.format = formatRate
	g.upperValue = newGraphValue()
	g.applyTheme()
	return g
}

func newGraphValue() *canvas.Text {
	value := canvas.NewText("", color.Transparent)
	value.TextSize = sysMonitorTextSize
	value.TextStyle.Bold = true
	return value
}

func (g *loadGraph) addSplit(lower, upper float32) {
	g.upper = trimHistory(append(g.upper, upper))
	g.upperValue.Text = g.format(upper)
	g.add(lower)
}

func trimHistory(samples []float32) []float32 {
	if len(samples) > sysMonitorHistory {
		return samples[len(samples)-sysMonitorHistory:]
	}
	return samples
}

func (g *loadGraph) add(val float32) {
	g.samples = trimHistory(append(g.samples, val))

	g.value.Text = g.format(val)
	g.Refresh()
}

// Tapped is called when the graph is tapped or clicked.
func (g *loadGraph) Tapped(*fyne.PointEvent) {
	if g.onTapped != nil {
		g.onTapped()
	}
}

func (g *loadGraph) applyTheme() {
	g.top.FillColor = borderColor()
	g.bottom.FillColor = borderColor()
	g.name.Color = theme.Color(theme.ColorNameForeground)
	g.value.Color = theme.Color(theme.ColorNameForeground)
	if g.upperValue != nil {
		g.upperValue.Color = theme.Color(theme.ColorNameForeground)
	}
}

func (g *loadGraph) CreateRenderer() fyne.WidgetRenderer {
	objects := []fyne.CanvasObject{g.top, g.bottom, g.raster, g.name, g.value}
	if g.upperValue != nil {
		objects = append(objects, g.upperValue)
	}
	return &loadGraphRenderer{graph: g, objects: objects}
}

type loadGraphRenderer struct {
	loadGraphLayout
	graph   *loadGraph
	objects []fyne.CanvasObject
}

func (r *loadGraphRenderer) Destroy() {}

func (r *loadGraphRenderer) Layout(size fyne.Size) {
	r.loadGraphLayout.Layout(r.objects, size)
}

func (r *loadGraphRenderer) MinSize() fyne.Size {
	return r.loadGraphLayout.MinSize(r.objects)
}

func (r *loadGraphRenderer) Objects() []fyne.CanvasObject {
	return r.objects
}

// Refresh runs for each sample and whenever the theme changes, so the colours follow it.
func (r *loadGraphRenderer) Refresh() {
	r.graph.applyTheme()
	r.Layout(r.graph.Size()) // the value changes width
	for _, o := range r.objects {
		o.Refresh()
	}
}

func (g *loadGraph) draw(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	normal := lineColor(theme.ColorNamePrimary)
	high := lineColor(theme.ColorNameWarning)
	veryHigh := lineColor(theme.ColorNameError)

	first := len(g.samples) - w
	if first < 0 {
		first = 0
	}
	max := g.max
	if max == 0 { // both halves of a split graph share the scale, so they compare
		max = sysMonitorMinScale
		for _, val := range g.samples[first:] {
			if val > max {
				max = val
			}
		}
		for _, val := range g.upper[first:] {
			if val > max {
				max = val
			}
		}
	}

	space := h
	if g.upper != nil {
		space = h / 2
	}
	x := w - 1
	for i := len(g.samples) - 1; i >= first; i, x = i-1, x-1 {
		val := g.samples[i] / max
		line := normal
		if g.levels && val >= sysMonitorVeryHigh {
			line = veryHigh
		} else if g.levels && val >= sysMonitorHigh {
			line = high
		}
		fill := line
		fill.A = 0x60

		top := h - columnHeight(val, space)
		img.SetNRGBA(x, top, line)
		for y := top + 1; y < h; y++ {
			img.SetNRGBA(x, y, fill)
		}

		if g.upper == nil {
			continue
		}
		bottom := columnHeight(g.upper[i]/max, space) - 1
		img.SetNRGBA(x, bottom, line)
		for y := 0; y < bottom; y++ {
			img.SetNRGBA(x, y, fill)
		}
	}
	return img
}

// columnHeight is how many of the pixels available a 0-1 value fills,
// which is always at least one to leave a trace even when idle.
func columnHeight(val float32, space int) int {
	height := int(val*float32(space) + 0.5)
	if height < 1 {
		return 1
	}
	if height > space {
		return space
	}
	return height
}

func lineColor(name fyne.ThemeColorName) color.NRGBA {
	r, g, b, _ := theme.Color(name).RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 0xff}
}

// borderColor is the foreground faded, so the lines around a graph are quieter than its text.
func borderColor() color.NRGBA {
	col := lineColor(theme.ColorNameForeground)
	col.A = 0x60
	return col
}

// loadGraphLayout draws a line along the top and bottom with the graph filling the space
// between them, and places the name and value over it: sharing the top line in a wide cell, stacked in a box.
// The upper value of a split graph, if there is one, takes the top and moves the
// name to the middle when stacked.
type loadGraphLayout struct{}

func (l *loadGraphLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	line := fyne.NewSize(size.Width, sysMonitorBorder)
	objects[0].Resize(line)
	objects[1].Resize(line)
	objects[1].Move(fyne.NewPos(0, size.Height-sysMonitorBorder))
	objects[2].Move(fyne.NewPos(0, sysMonitorBorder))
	objects[2].Resize(fyne.NewSize(size.Width, size.Height-sysMonitorBorder*2))

	name, value := objects[3], objects[4]
	nameSize, valueSize := name.MinSize(), value.MinSize()
	name.Resize(nameSize)
	value.Resize(valueSize)
	var upper fyne.CanvasObject
	var upperSize fyne.Size
	if len(objects) > 5 {
		upper = objects[5]
		upperSize = upper.MinSize()
		upper.Resize(upperSize)
	}

	inset := float32(2)
	top := sysMonitorBorder
	bottom := size.Height - valueSize.Height - sysMonitorBorder
	if size.Width >= size.Height*1.5 { // by shape, as fitting the text would flip with each value
		name.Move(fyne.NewPos(inset, top))
		if upper == nil {
			value.Move(fyne.NewPos(size.Width-valueSize.Width-inset, top))
			return
		}
		upper.Move(fyne.NewPos(size.Width-upperSize.Width-inset, top))
		value.Move(fyne.NewPos(size.Width-valueSize.Width-inset, bottom))
		return
	}

	value.Move(fyne.NewPos((size.Width-valueSize.Width)/2, bottom))
	if upper == nil {
		name.Move(fyne.NewPos((size.Width-nameSize.Width)/2, top))
		return
	}
	upper.Move(fyne.NewPos((size.Width-upperSize.Width)/2, top))
	name.Move(fyne.NewPos((size.Width-nameSize.Width)/2, (size.Height-nameSize.Height)/2))
}

func (l *loadGraphLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(36, 36)
}

// sysMonitorLayout shows the graphs as a row split evenly between them,
// or as a box each, one above the other, when the widget panel is narrow.
type sysMonitorLayout struct{}

func sysMonitorNarrow() bool {
	return tyde.Instance() != nil && tyde.Instance().Settings().NarrowWidgetPanel()
}

func (l *sysMonitorLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	pad := theme.Padding()
	count := float32(len(objects))
	if sysMonitorNarrow() {
		box := fyne.NewSize(size.Width, (size.Height-pad*(count-1))/count)
		for i, o := range objects {
			o.Resize(box)
			o.Move(fyne.NewPos(0, (box.Height+pad)*float32(i)))
		}
		return
	}

	cell := fyne.NewSize((size.Width-pad*(count-1))/count, size.Height)
	for i, o := range objects {
		o.Resize(cell)
		o.Move(fyne.NewPos((cell.Width+pad)*float32(i), 0))
	}
}

func (l *sysMonitorLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	count := float32(len(objects))
	all := 36*count + theme.Padding()*(count-1)
	if sysMonitorNarrow() {
		return fyne.NewSize(36, all)
	}
	return fyne.NewSize(all, 36)
}
