package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"fyne.io/fyne/v2"
)

// kronk.go runs the kronk model server on the user's behalf. kronk is always a
// separate process started from its own binary - never linked in - so model
// memory stays out of the desktop; tyde only talks to it over its local HTTP
// port to check health, list models and follow a download.
//
// The manager keeps an observable status so the settings panel can show what is
// happening (starting, running, failed and why, downloading a model) instead of
// leaving the user to guess.

// serverPhase is where the managed server is in its life.
type serverPhase int

const (
	phaseStopped  serverPhase = iota // not running
	phaseStarting                    // spawned, not answering yet
	phaseReady                       // answering health checks
	phaseFailed                      // exited without being asked to
)

// pullState follows a model download.
type pullState struct {
	model      string
	active     bool
	cur, total int64 // bytes; total is 0 until kronk reports a size
	err        error // why the last download of model failed, if it did

	// Where and when progress was first seen, to estimate the time left. A
	// resumed download starts part-way, so the rate is measured from there.
	from  int64
	since time.Time
}

// serverStatus is a snapshot of the managed server for the UI.
type serverStatus struct {
	phase    serverPhase
	detail   string // starting: what kronk is doing; failed: why
	external bool   // ready, but it is a server tyde did not start (and won't stop)
	pull     pullState
}

// serverManager owns the kronk server process tyde may start.
type serverManager struct {
	op sync.Mutex // serialises start and stop, which can each take a while

	mu         sync.Mutex // guards everything below
	st         serverStatus
	pid        int // the server we own (started, or adopted from a previous run), or 0
	gen        int // bumped whenever pid changes hands, to retire stale watchers
	pullCancel context.CancelFunc
	listeners  map[int]func(serverStatus)
	nextID     int
}

var serverMgr serverManager

// status returns the current snapshot.
func (m *serverManager) status() serverStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st
}

// subscribe calls fn (on an arbitrary goroutine) after every status change,
// until the returned function is called.
func (m *serverManager) subscribe(fn func(serverStatus)) (unsubscribe func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listeners == nil {
		m.listeners = make(map[int]func(serverStatus))
	}
	id := m.nextID
	m.nextID++
	m.listeners[id] = fn
	return func() {
		m.mu.Lock()
		delete(m.listeners, id)
		m.mu.Unlock()
	}
}

// change applies fn to the manager under its lock, then tells the listeners.
func (m *serverManager) change(fn func()) {
	m.mu.Lock()
	fn()
	st := m.st
	fns := make([]func(serverStatus), 0, len(m.listeners))
	for _, l := range m.listeners {
		fns = append(fns, l)
	}
	m.mu.Unlock()

	for _, l := range fns {
		l(st)
	}
}

// ensure brings the managed server in line with the user's setting - running
// when "manage with Kronk" is on, stopped when it is off - without blocking the
// caller. It reads the setting when it runs, so rapid toggling settles on the
// final choice whatever order the calls land in.
func (m *serverManager) ensure() {
	go m.reconcile()
}

// stop ends the server tyde owns regardless of the setting, for when the
// assistant itself is switched off.
func (m *serverManager) stop() {
	go func() {
		defer recoverAI("kronk server stop")
		m.op.Lock()
		defer m.op.Unlock()
		m.halt()
	}()
}

func (m *serverManager) reconcile() {
	defer recoverAI("kronk server")
	m.op.Lock()
	defer m.op.Unlock()

	if kronkManaged() {
		m.start()
	} else {
		m.halt()
	}
}

// start makes sure a server is running or on its way up. Called with op held.
func (m *serverManager) start() {
	m.mu.Lock()
	pid := m.pid
	m.mu.Unlock()
	if pid == 0 {
		// A server started by an earlier tyde outlives it; pick it back up so
		// it can still be stopped from here.
		pid = savedPid()
	}

	alive := kronkAlive(kronkEndpoint)
	if alive && pid == 0 {
		// Someone else's server: use it, and leave its running to them.
		m.change(func() { m.st.phase, m.st.detail, m.st.external = phaseReady, "", true })
		return
	}
	if alive || (pid != 0 && processRunning(pid)) {
		// Ours, up or still coming up (the first start downloads its runtime).
		// Follow it, unless a watcher already is.
		m.mu.Lock()
		watched := m.pid == pid
		m.mu.Unlock()
		if !watched {
			var gen int
			m.change(func() {
				m.gen++
				gen = m.gen
				m.pid = pid
				m.st.phase, m.st.detail, m.st.external = phaseStarting, "", false
				if alive {
					m.st.phase = phaseReady
				}
			})
			go m.watch(gen, pid, nil)
		}
		return
	}

	// Left in tyde's process group (no Setpgid) so the server goes down with
	// the session. Its output is kept so a failure can be explained.
	cmd := exec.Command(kronkBinaryName, "server", "start", "--api-host", endpointHost(kronkEndpoint))
	logFile, _ := os.Create(kronkLogPath())
	if logFile != nil {
		cmd.Stdout, cmd.Stderr = logFile, logFile
	}

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		m.change(func() {
			m.pid = 0
			m.st.phase, m.st.detail, m.st.external = phaseFailed, err.Error(), false
		})
		return
	}

	pid = cmd.Process.Pid
	_ = os.WriteFile(kronkPidPath(), []byte(strconv.Itoa(pid)), 0o644)

	var gen int
	m.change(func() {
		m.gen++
		gen = m.gen
		m.pid = pid
		m.st.phase, m.st.detail, m.st.external = phaseStarting, "", false
	})

	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reap, so it never lingers as a zombie
		if logFile != nil {
			_ = logFile.Close()
		}
		close(exited)
	}()
	go m.watch(gen, pid, exited)
}

// watch follows one server process: it reports the server ready once it answers
// and failed if it exits without being asked to. exited is nil for a process
// adopted from an earlier run, which can only be polled. A stop (or a newer
// start) bumps gen, retiring the watcher.
func (m *serverManager) watch(gen, pid int, exited <-chan struct{}) {
	defer recoverAI("kronk server watch")

	current := func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.gen == gen
	}

	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		gone := false
		select {
		case <-exited:
			gone = true
		case <-tick.C:
			gone = exited == nil && !processRunning(pid)
		}
		if !current() {
			return
		}

		if gone {
			reason := logReason(kronkLogPath())
			if m.status().phase == phaseReady {
				reason = "it stopped unexpectedly"
			}
			m.change(func() {
				if m.gen != gen {
					return
				}
				m.gen++
				m.pid = 0
				m.st.phase, m.st.detail = phaseFailed, reason
			})
			return
		}

		if m.status().phase == phaseReady {
			continue // keep watching for it to exit
		}
		if kronkAlive(kronkEndpoint) {
			m.change(func() {
				if m.gen == gen {
					m.st.phase, m.st.detail = phaseReady, ""
				}
			})
			continue
		}
		if doing := logStartupStatus(kronkLogPath()); doing != m.status().detail {
			m.change(func() {
				if m.gen == gen && m.st.phase == phaseStarting {
					m.st.detail = doing
				}
			})
		}
	}
}

// halt stops the server tyde owns and waits for it to go, so a start that
// follows never mistakes the dying server for a live one. A server the user
// started themselves is left alone. Called with op held.
func (m *serverManager) halt() {
	var pid int
	var cancel context.CancelFunc
	m.change(func() {
		pid = m.pid
		cancel, m.pullCancel = m.pullCancel, nil
		m.gen++
		m.pid = 0
		m.st = serverStatus{}
	})
	if cancel != nil {
		cancel()
	}
	if pid == 0 {
		pid = savedPid()
	}
	if pid == 0 {
		return
	}

	_ = syscall.Kill(pid, syscall.SIGTERM)
	if !waitGone(pid, 10*time.Second) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		waitGone(pid, 2*time.Second)
	}
	_ = os.Remove(kronkPidPath())
}

// waitGone waits up to limit for a process to exit.
func waitGone(pid int, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for processRunning(pid) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true
}

// waitReady starts the managed server if need be and blocks until it answers,
// returning why it could not if it fails or ctx ends first.
func (m *serverManager) waitReady(ctx context.Context) error {
	m.reconcile()
	for {
		switch st := m.status(); st.phase {
		case phaseReady:
			return nil
		case phaseFailed:
			return fmt.Errorf("the Kronk server couldn't start: %s (full log: %s)", st.detail, kronkLogPath())
		case phaseStopped:
			return errors.New("the Kronk server is stopped")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// requireModel is the pre-flight for a chat with the managed server: it waits
// for the server, then makes sure the model is actually there, so the user gets
// a next step rather than a bare "model not found".
func (m *serverManager) requireModel(ctx context.Context, model string) error {
	if err := m.waitReady(ctx); err != nil {
		return err
	}
	if p := m.status().pull; p.active && normalModel(p.model) == normalModel(model) {
		return fmt.Errorf("'%s' is still downloading (%s) - try again once it finishes", model, pullProgressText(p))
	}

	res := probeEndpoint(ctx, kronkEndpoint)
	if res.err != nil {
		return nil // let the request itself report it
	}
	if _, ok := res.has(model); !ok {
		return fmt.Errorf("the model '%s' hasn't been downloaded yet - open Settings > AI and press Download", model)
	}
	return nil
}

// pull downloads a model through the managed server, publishing progress in the
// status. It returns at once; a download already running is left to finish.
func (m *serverManager) pull(model string) {
	ctx, cancel := context.WithCancel(context.Background())

	busy := false
	m.change(func() {
		if busy = m.st.pull.active; busy {
			return
		}
		m.pullCancel = cancel
		m.st.pull = pullState{model: model, active: true}
	})
	if busy {
		cancel()
		return
	}

	go func() {
		defer recoverAI("kronk model pull")
		defer cancel()

		err := m.waitReady(ctx)
		if err == nil {
			err = pullModel(ctx, kronkEndpoint, model, func(cur, total int64) {
				if p := m.status().pull; p.cur == cur && p.total == total {
					return
				}
				m.change(func() {
					if m.st.pull.since.IsZero() || cur < m.st.pull.from {
						// First word, or kronk has moved on to another file.
						m.st.pull.from, m.st.pull.since = cur, time.Now()
					}
					m.st.pull.cur, m.st.pull.total = cur, total
				})
			})
		}
		cancelled := ctx.Err() != nil
		if cancelled {
			err = nil // cancelled by the user: not a failure
		}
		if !cancelled {
			// The download outlives the settings window, so say how it ended
			// to someone who has since moved on.
			notifyPull(model, err)
		}
		m.change(func() {
			m.pullCancel = nil
			m.st.pull = pullState{model: model, err: err}
		})
	}()
}

// cancelPull abandons the download in progress, if any.
func (m *serverManager) cancelPull() {
	m.mu.Lock()
	cancel := m.pullCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// notifyPull tells the user a model download has ended, by desktop notification.
var notifyPull = func(model string, err error) {
	n := fyne.NewNotification("Fathom is ready", "'"+model+"' has finished downloading. Ask away!")
	if err != nil {
		n = fyne.NewNotification("Model download failed", "'"+model+"' could not be downloaded: "+err.Error())
	}
	fyne.CurrentApp().SendNotification(n)
}

// pullProgressText renders a download's progress, e.g. "312 of 639 MB, about 2
// minutes left".
func pullProgressText(p pullState) string {
	if p.total <= 0 {
		return "getting ready"
	}

	if left := pullTimeLeft(p, time.Now()); left != "" {
		return left
	}
	return fmt.Sprintf("%d of %d MB", p.cur/1e6, p.total/1e6)
}

// pullTimeLeft estimates the time a download still needs from its average rate
// so far, or "" while there is too little to go on.
func pullTimeLeft(p pullState, now time.Time) string {
	elapsed := now.Sub(p.since)
	done := p.cur - p.from
	if p.since.IsZero() || elapsed < 3*time.Second || done <= 0 || p.cur >= p.total {
		return ""
	}
	left := time.Duration(float64(p.total-p.cur) / float64(done) * float64(elapsed))
	switch {
	case left < time.Minute:
		return "less than a minute left"
	case left < 90*time.Minute:
		return fmt.Sprintf("about %d min left", int(left.Minutes()+0.5))
	default:
		return fmt.Sprintf("about %d hours left", int(left.Hours()+0.5))
	}
}

// kronkAlive reports whether a kronk server answers at the endpoint. It asks
// kronk's own health check, so some other program on the port doesn't count.
func kronkAlive(endpoint string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(endpoint, "/")+"/liveness", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	var body struct {
		Status string `json:"status"`
	}
	return resp.StatusCode == http.StatusOK &&
		json.NewDecoder(resp.Body).Decode(&body) == nil && body.Status == "up"
}

// pullModel asks the kronk server at endpoint to download a model and follows
// the progress events it streams back until the download ends.
func pullModel(ctx context.Context, endpoint, model string, progress func(cur, total int64)) error {
	payload, _ := json.Marshal(map[string]string{"model_url": model})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimSuffix(endpoint, "/")+"/kronk/models/pull", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("server responded %s %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return readPull(resp.Body, progress)
}

// readPull consumes kronk's download event stream ("data: {json}" lines). The
// stream ends with a "downloaded" status on success; anything else as the last
// word is the reason it failed.
func readPull(r io.Reader, progress func(cur, total int64)) error {
	last := ""
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		var ev struct {
			Status   string `json:"status"`
			Progress *struct {
				Current int64 `json:"current_bytes"`
				Total   int64 `json:"total_bytes"`
			} `json:"progress"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if ev.Status == "downloaded" {
			return nil
		}
		last = ev.Status
		if ev.Progress != nil {
			progress(ev.Progress.Current, ev.Progress.Total)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if last == "" {
		last = "the server closed the download without finishing"
	}
	return errors.New(last)
}

// kronkPidPath records the server tyde started, so a later tyde can stop it.
func kronkPidPath() string {
	return cachePath("kronk.pid")
}

// savedPid returns the recorded server pid if that process is still a kronk
// server, or 0. The command-line check guards against the pid being reused.
func savedPid() int {
	data, err := os.ReadFile(kronkPidPath())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0
	}
	cmdline, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || !strings.Contains(string(cmdline), kronkBinaryName) {
		return 0
	}
	return pid
}

// processRunning reports whether a process with the pid exists.
func processRunning(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// logLines returns the non-empty lines at the end of the server log.
func logLines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	const tail = 16 * 1024
	if info, err := f.Stat(); err == nil && info.Size() > tail {
		_, _ = f.Seek(-tail, io.SeekEnd)
	}
	data, _ := io.ReadAll(f)

	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// logStartupStatus picks out what a starting server last said it was doing
// (e.g. "installing/updating libraries"), or "".
func logStartupStatus(path string) string {
	lines := logLines(path)
	for i := len(lines) - 1; i >= 0; i-- {
		var entry struct {
			Msg    string `json:"msg"`
			Status string `json:"status"`
		}
		if json.Unmarshal([]byte(lines[i]), &entry) == nil && entry.Msg == "startup" && entry.Status != "" {
			return entry.Status
		}
	}
	return ""
}

// logReason gives the server's last words as the reason it exited. kronk logs
// JSON but reports a fatal error (or a crash) as plain text, so both are read.
func logReason(path string) string {
	lines := logLines(path)
	if len(lines) == 0 {
		return "it exited without saying why"
	}

	reason := lines[len(lines)-1]
	var entry map[string]any
	if json.Unmarshal([]byte(reason), &entry) == nil {
		for _, key := range []string{"ERROR", "error", "status", "msg"} {
			if s, ok := entry[key].(string); ok && s != "" {
				reason = s
				break
			}
		}
	}
	if len(reason) > 200 {
		reason = reason[:200] + "…"
	}
	return reason
}

// logLastError finds the most recent error the server logged, for explaining a
// request that failed without saying why. kronk marks these with an "ERROR"
// status (or level) rather than a consistent field, so the likely ones are tried.
func logLastError(path string) string {
	lines := logLines(path)
	for i := len(lines) - 1; i >= 0; i-- {
		var entry map[string]any
		if json.Unmarshal([]byte(lines[i]), &entry) != nil {
			continue
		}
		status, _ := entry["status"].(string)
		level, _ := entry["level"].(string)
		if !strings.EqualFold(status, "error") && level != "ERROR" {
			continue
		}
		for _, key := range []string{"err", "ERROR", "error", "msg"} {
			if s, ok := entry[key].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}
