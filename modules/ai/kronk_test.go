package ai

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tmc/langchaingo/llms"
)

// TestReadPull covers the ways kronk's download stream can end.
func TestReadPull(t *testing.T) {
	var cur, total int64
	progress := func(c, t int64) { cur, total = c, t }

	ok := "data: {\"status\":\"download-model: ...\",\"meta\":{\"model_id\":\"m\"}}\n" +
		"data: {\"status\":\"x\",\"progress\":{\"current_bytes\":300000000,\"total_bytes\":639000000}}\n" +
		"data: {\"status\":\"downloaded\",\"downloaded\":true}\n"
	if err := readPull(strings.NewReader(ok), progress); err != nil {
		t.Errorf("successful stream returned %v", err)
	}
	if cur != 300000000 || total != 639000000 {
		t.Errorf("progress = %d of %d", cur, total)
	}

	failed := "data: {\"status\":\"resolving\"}\ndata: {\"status\":\"resolve: model not in catalog\"}\n"
	if err := readPull(strings.NewReader(failed), progress); err == nil || err.Error() != "resolve: model not in catalog" {
		t.Errorf("failed stream returned %v, want its last status", err)
	}

	if err := readPull(strings.NewReader(""), progress); err == nil {
		t.Error("a stream cut short was reported as a success")
	}
}

// TestKronkAlive checks only a kronk health reply counts as a running server,
// not just something answering on the port.
func TestKronkAlive(t *testing.T) {
	reply := `{"status":"up"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/liveness" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()

	if !kronkAlive(srv.URL + "/v1") {
		t.Error("a healthy server was not recognised")
	}
	reply = `<html>some other service</html>`
	if kronkAlive(srv.URL + "/v1") {
		t.Error("a non-kronk server was taken for kronk")
	}
	srv.Close()
	if kronkAlive(srv.URL + "/v1") {
		t.Error("a closed port was taken for kronk")
	}
}

// TestLogReason checks the server's last words are found whether it logged
// them as JSON or died with plain text.
func TestLogReason(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kronk.log")
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(`{"level":"INFO","msg":"startup","status":"installing/updating libraries"}` + "\n")
	if got := logStartupStatus(path); got != "installing/updating libraries" {
		t.Errorf("logStartupStatus() = %q", got)
	}

	write(`{"level":"INFO","msg":"startup","status":"initializing kronk"}` + "\n" +
		"run: listen tcp 127.0.0.1:11435: bind: address already in use\n")
	if got := logReason(path); got != "run: listen tcp 127.0.0.1:11435: bind: address already in use" {
		t.Errorf("logReason() = %q", got)
	}

	write(`{"level":"ERROR","msg":"startup","ERROR":"unable to load libraries"}` + "\n")
	if got := logReason(path); got != "unable to load libraries" {
		t.Errorf("logReason() = %q", got)
	}

	if got := logReason(filepath.Join(t.TempDir(), "missing.log")); got == "" {
		t.Error("a missing log gave no reason at all")
	}
}

// TestKronkPanelDescribe walks the panel through first-time setup: the action
// on offer should always be the next step.
func TestKronkPanelDescribe(t *testing.T) {
	k := &kronkPanel{model: func() string { return "unsloth/Qwen3-0.6B-Q8_0" }, relayout: func() {}}

	action := func(st serverStatus) string {
		_, _, a, _, _, _ := k.describe(st)
		return a
	}

	if a := action(serverStatus{phase: phaseStarting}); a != "" {
		t.Errorf("starting offers %q", a)
	}
	if a := action(serverStatus{phase: phaseFailed, detail: "boom"}); a != "Try again" {
		t.Errorf("failed offers %q", a)
	}

	k.listed = true
	if a := action(serverStatus{phase: phaseReady}); a != "Download model" {
		t.Errorf("missing model offers %q", a)
	}

	pull := pullState{model: "unsloth/Qwen3-0.6B-Q8_0", active: true, cur: 50, total: 200}
	_, _, a, _, _, fraction := k.describe(serverStatus{phase: phaseReady, pull: pull})
	if a != "Cancel" || fraction != 0.25 {
		t.Errorf("downloading offers %q at %v", a, fraction)
	}

	k.have = []string{"unsloth/Qwen3-0.6B-Q8_0"}
	if a := action(serverStatus{phase: phaseReady}); a != "" {
		t.Errorf("ready model still offers %q", a)
	}
}

// TestLogLastError checks the error kronk logged for a failed chat is found
// among the routine lines around it, in the shape kronk really writes it.
func TestLogLastError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kronk.log")
	log := `{"level":"INFO","msg":"chat-completion","status":"ERROR","msg":"start-slot: invalid memory handle","id":"x"}` + "\n" +
		`{"level":"INFO","msg":"request completed","statuscode":"ok"}` + "\n"
	if err := os.WriteFile(path, []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := logLastError(path); got != "start-slot: invalid memory handle" {
		t.Errorf("logLastError() = %q", got)
	}
}

// TestEmptyReply checks a reply with nothing in it is told apart from words or
// a command call, since only the former should be reported as a failure.
func TestEmptyReply(t *testing.T) {
	if !emptyReply(&llms.ContentResponse{Choices: []*llms.ContentChoice{{}}}) || !emptyReply(nil) {
		t.Error("an empty reply was not recognised")
	}
	if emptyReply(&llms.ContentResponse{Choices: []*llms.ContentChoice{{Content: "hi"}}}) {
		t.Error("words were taken for an empty reply")
	}
	if emptyReply(&llms.ContentResponse{Choices: []*llms.ContentChoice{{ToolCalls: []llms.ToolCall{{ID: "1"}}}}}) {
		t.Error("a command call was taken for an empty reply")
	}
}

// TestPullTimeLeft checks the estimate is measured from where the download was
// first seen (a resumed one starts part-way) and stays quiet until it can be
// trusted.
func TestPullTimeLeft(t *testing.T) {
	start := time.Now()
	p := pullState{from: 100e6, since: start, cur: 200e6, total: 800e6} // 100 MB so far, 600 MB to go

	if got := pullTimeLeft(p, start.Add(time.Second)); got != "" {
		t.Errorf("estimated %q from a second of data", got)
	}
	if got := pullTimeLeft(p, start.Add(30*time.Second)); got != "about 3 min left" {
		t.Errorf("pullTimeLeft() = %q, want about 3 min left", got)
	}
	p.cur = 790e6
	if got := pullTimeLeft(p, start.Add(3*time.Minute)); got != "less than a minute left" {
		t.Errorf("pullTimeLeft() = %q near the end", got)
	}
	if got := pullTimeLeft(pullState{total: 800e6}, start); got != "" {
		t.Errorf("estimated %q before any progress", got)
	}
}
