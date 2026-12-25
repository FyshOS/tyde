package ai

import (
	"context"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// kronkPanel is the live part of the managed Local AI settings: it shows what
// the kronk server is doing and whether the chosen model is ready, and offers
// the one action that moves setup forward (download the model, or retry).
//
// It follows the server only while it is on screen: it subscribes when Fyne
// builds its renderer and lets go when the renderer is destroyed.
type kronkPanel struct {
	widget.BaseWidget

	model    func() string  // the model currently chosen
	onModels func([]string) // told which models the server already has
	relayout func()         // told when the panel's height may have changed

	server, modelLine *widget.Label
	progress          *widget.ProgressBar
	action            *widget.Button

	have    []string // models on the server
	listed  bool     // have is known
	listing bool     // a listing is in flight
	pulling bool     // a download was running at the last status
}

func newKronkPanel(model func() string, onModels func([]string), relayout func()) *kronkPanel {
	k := &kronkPanel{
		model: model, onModels: onModels, relayout: relayout,
		server: widget.NewLabel(""), modelLine: widget.NewLabel(""),
		progress: widget.NewProgressBar(), action: widget.NewButton("", nil),
	}
	k.server.Wrapping = fyne.TextWrapWord
	k.modelLine.Wrapping = fyne.TextWrapWord
	k.ExtendBaseWidget(k)
	k.show(serverMgr.status())
	return k
}

func (k *kronkPanel) CreateRenderer() fyne.WidgetRenderer {
	unsubscribe := serverMgr.subscribe(func(st serverStatus) {
		fyne.Do(func() { k.show(st) })
	})
	serverMgr.ensure() // opening the panel is reason enough to have it running

	return &kronkPanelRenderer{
		WidgetRenderer: widget.NewSimpleRenderer(container.NewVBox(
			k.server, k.modelLine, k.progress, container.NewHBox(k.action),
		)),
		unsubscribe: unsubscribe,
	}
}

type kronkPanelRenderer struct {
	fyne.WidgetRenderer
	unsubscribe func()
}

func (r *kronkPanelRenderer) Destroy() {
	r.unsubscribe()
	r.WidgetRenderer.Destroy()
}

// refreshModel re-evaluates the model line after the chosen model changed.
func (k *kronkPanel) refreshModel() {
	k.show(serverMgr.status())
}

// show lays the status out. Called on the UI goroutine.
func (k *kronkPanel) show(st serverStatus) {
	server, model, action, run, important, fraction := k.describe(st)

	k.server.SetText(server)
	k.modelLine.SetText(model)
	setVisible(k.modelLine, model != "")

	setVisible(k.progress, fraction >= 0)
	if fraction >= 0 {
		k.progress.SetValue(fraction)
	}

	setVisible(k.action, action != "")
	if action != "" {
		k.action.Text, k.action.OnTapped = action, run
		k.action.Importance = widget.MediumImportance
		if important {
			k.action.Importance = widget.HighImportance
		}
		k.action.Refresh()
	}

	k.Refresh()
	k.relayout()

	if k.pulling && !st.pull.active {
		k.listed = false // the download ended: see what the server has now
	}
	k.pulling = st.pull.active

	if st.phase != phaseReady {
		k.listed = false
	} else if !k.listed && !st.pull.active {
		k.list()
	}
}

// describe turns a status into the panel's words: the server line, the model
// line, the action on offer (if any) and download progress (-1 for none).
func (k *kronkPanel) describe(st serverStatus) (server, model, action string, run func(), important bool, fraction float64) {
	fraction = -1
	want := k.model()

	switch st.phase {
	case phaseStarting:
		server = "⏳ Starting Kronk …"
		if strings.Contains(st.detail, "libraries") {
			// What kronk logs while it checks, and on first start fetches, its runtime.
			// It logs the same on every start, so don't claim a download.
			server = "⏳ Starting Kronk … checking its runtime. The first start downloads it, which can take a minute."
		}
		return
	case phaseFailed:
		server = failMark + " Kronk isn't running: " + st.detail + "\nFull log: " + kronkLogPath()
		return server, "", "Try again", serverMgr.ensure, false, fraction
	case phaseStopped:
		return "Kronk is stopped.", "", "", nil, false, fraction
	}

	server = passMark + " Kronk is running."
	if st.external {
		server = passMark + " Using the Kronk server that was already running."
	}

	switch p := st.pull; {
	case p.active:
		model = "Downloading '" + p.model + "' … " + pullProgressText(p) +
			"\nThis only happens once and you can close this window.\n" +
			"You' will be notified when the assistant is ready."
		fraction = 0
		if p.total > 0 {
			fraction = float64(p.cur) / float64(p.total)
		}
		return server, model, "Cancel", serverMgr.cancelPull, false, fraction
	case !k.listed:
		return server, "Checking models …", "", nil, false, fraction
	}

	if _, ok := (probeResult{models: k.have}).has(want); ok {
		return server, passMark + " '" + want + "' is ready to use.", "", nil, false, fraction
	}

	model = "One step left: Fathom runs on this computer using the model '" + want + "', which needs a one-time download" + sizeNote(want) + "."
	if p := st.pull; p.err != nil && p.model == want {
		model = failMark + " Couldn't download '" + want + "': " + p.err.Error()
	}
	if len(k.have) > 0 {
		model += " Or choose a model you already have from the list above."
	}
	return server, model, "Download model", func() { serverMgr.pull(want) }, true, fraction
}

// list asks the server which models it has, then shows the result.
func (k *kronkPanel) list() {
	if k.listing {
		return
	}
	k.listing = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		res := probeEndpoint(ctx, kronkEndpoint)
		fyne.Do(func() {
			k.listing = false
			k.have, k.listed = res.models, true
			if k.onModels != nil {
				k.onModels(res.models)
			}
			k.show(serverMgr.status())
		})
	}()
}

func setVisible(o fyne.CanvasObject, visible bool) {
	if visible {
		o.Show()
	} else {
		o.Hide()
	}
}

// sizeNote warns how big a download will be, for the one model we know.
func sizeNote(model string) string {
	if normalModel(model) == normalModel(kronkModel) {
		return " (" + kronkModelSize + ")"
	}
	return ""
}
