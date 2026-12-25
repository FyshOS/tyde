package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"github.com/tmc/langchaingo/llms"
)

// server.go holds what Local AI needs of any local server. When the kronk
// binary is installed tyde runs the server itself (see kronk.go); without it
// the user runs their own (e.g. ollama) and the settings panel helps them
// point at it.

// kronkBinaryName is the model-server binary tyde can manage on the user's behalf.
const kronkBinaryName = "kronk"

// kronkAvailable reports whether the kronk binary is on PATH.
func kronkAvailable() bool {
	_, err := exec.LookPath(kronkBinaryName)
	return err == nil
}

// kronkManaged reports whether tyde should run the local server itself: kronk
// is installed and the user has left "Automatically manage with Kronk" on.
func kronkManaged() bool {
	if !kronkAvailable() {
		return false
	}
	return fyne.CurrentApp().Preferences().BoolWithFallback(prefLocalManaged, true)
}

// endpointHost extracts host:port from an endpoint URL
// ("http://localhost:11435/v1" -> "localhost:11435"), or "" if it can't parse.
func endpointHost(endpoint string) string {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return ""
	}
	return u.Host
}

// kronkLogPath is where the managed server's stdout/stderr is written, so a
// crash can be inspected (it is otherwise a background process logging nowhere).
func kronkLogPath() string {
	return cachePath("kronk.log")
}

// aiPanicLogPath is where recovered panics from the AI module are appended.
func aiPanicLogPath() string {
	return cachePath("ai-panic.log")
}

// cachePath returns a path under tyde's own cache directory
// (<user cache>/fyne/com.fyshos.tyde/ - the same place tyde writes its logs),
// creating the directory if needed.
func cachePath(name string) string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, "fyne", "com.fyshos.tyde")
	_ = os.MkdirAll(dir, 0o700)
	return filepath.Join(dir, name)
}

// recoverAI turns a panic into a logged, survivable event so the AI module -
// which runs inside the compositor process - can never take the whole desktop
// down. The trace goes to the app log and to aiPanicLogPath so it can be read
// back after the fact. Use as the first line of a goroutine or handler:
//
//	defer recoverAI("chat stream render")
func recoverAI(where string) {
	r := recover()
	if r == nil {
		return
	}

	trace := fmt.Sprintf("%s: %v\n%s", where, r, debug.Stack())
	fyne.LogError("AI module recovered a panic", fmt.Errorf("%s", trace))

	if f, err := os.OpenFile(aiPanicLogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		_, _ = f.WriteString(trace + "\n\n")
		_ = f.Close()
	}
}

// injectDoer wraps an HTTP client to add extra top-level fields to the outgoing
// JSON chat request. langchaingo's OpenAI request struct is fixed, so this is
// how we pass server-specific params it doesn't know about - notably
// "enable_thinking": false, so a reasoning model (kronk defaults thinking ON)
// answers directly instead of running a slow hidden think pass before every
// reply. Existing fields are never overwritten. Used only for Local AI.
type injectDoer struct {
	fields map[string]any
	next   *http.Client
}

func (d injectDoer) Do(req *http.Request) (*http.Response, error) {
	if req.Body == nil {
		return d.next.Do(req)
	}

	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}

	var m map[string]any
	if json.Unmarshal(body, &m) == nil {
		for k, v := range d.fields {
			if _, exists := m[k]; !exists {
				m[k] = v
			}
		}
		if nb, err := json.Marshal(m); err == nil {
			body = nb
		}
	}

	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return d.next.Do(req)
}

// localModel wraps the OpenAI-compatible client used for Local AI so a bare
// transport failure (the server isn't up, or crashed mid-request) surfaces as
// an actionable hint instead of a cryptic `Post "...": EOF`.
type localModel struct {
	llms.Model
	managed string // the model to check for on tyde's own kronk server, or ""
}

func (m localModel) GenerateContent(ctx context.Context, messages []llms.MessageContent, options ...llms.CallOption) (*llms.ContentResponse, error) {
	if m.managed != "" {
		// Wait out a server that is still starting, and catch a model that was
		// never downloaded, rather than failing with a transport error.
		if err := serverMgr.requireModel(ctx, m.managed); err != nil {
			return nil, err
		}
	}
	resp, err := m.Model.GenerateContent(ctx, messages, options...)
	if err != nil {
		return resp, localError(err)
	}
	if emptyReply(resp) && ctx.Err() == nil {
		// A local server reports a model that failed to run inside an otherwise
		// successful stream, which arrives here as a reply with nothing in it.
		// Saying nothing back would look like the question was ignored.
		return nil, m.emptyError()
	}
	return resp, nil
}

// emptyReply reports whether the model neither said anything nor asked for a command.
func emptyReply(resp *llms.ContentResponse) bool {
	if resp == nil {
		return true
	}
	for _, c := range resp.Choices {
		if strings.TrimSpace(c.Content) != "" || len(c.ToolCalls) > 0 || c.FuncCall != nil {
			return false
		}
	}
	return true
}

// emptyError explains an empty reply, with the server's own account of what
// went wrong when it is ours and its log can be read.
func (m localModel) emptyError() error {
	if m.managed == "" {
		return errors.New("the local AI server sent back an empty reply - the model may have failed to run; check the server's log")
	}
	if reason := logLastError(kronkLogPath()); reason != "" {
		return fmt.Errorf("the Kronk server couldn't run '%s': %s. If this happens with every model, kronk and its "+
			"llama.cpp libraries may be out of step - updating kronk usually fixes it. Full log: %s",
			m.managed, reason, kronkLogPath())
	}
	return fmt.Errorf("the Kronk server sent back an empty reply from '%s' - see %s for details", m.managed, kronkLogPath())
}

// localError rewrites a connection-level failure from a local server into a
// message that points at the likely cause and next step, and leaves genuine
// model/API errors untouched.
func localError(err error) error {
	if err == nil {
		return nil
	}
	s := err.Error()
	transport := strings.Contains(s, "EOF") ||
		strings.Contains(s, "connection refused") ||
		strings.Contains(s, "connection reset") ||
		strings.Contains(s, "no such host")
	if !transport {
		return err
	}

	if kronkManaged() {
		// The most common cause we've seen: kronk segfaults loading a
		// multimodal (vision) model's projection, taking the server down.
		return fmt.Errorf("the Kronk server stopped responding - it may have crashed loading the model. "+
			"Vision/multimodal models can crash kronk; try a text-only model. See %s for details",
			kronkLogPath())
	}
	return fmt.Errorf("couldn't reach the local AI server - is it running at the Base URL in AI settings? (%w)", err)
}

// probeResult is the outcome of a settings "Test connection" check.
type probeResult struct {
	models []string // model ids the server offers, when reachable
	err    error    // non-nil if the server could not be reached or read
}

// has reports whether the server offers the given model, returning the id the
// server itself uses for it.
func (r probeResult) has(model string) (string, bool) {
	want := normalModel(model)
	if want == "" {
		return "", false
	}
	for _, m := range r.models {
		if m == model || normalModel(m) == want {
			return m, true
		}
	}
	return "", false
}

// normalModel reduces a model id to the part different servers agree on: lower
// case, no "org/" prefix, no ".gguf" suffix, no implicit ":latest" tag.
func normalModel(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	m = strings.TrimSuffix(m, ".gguf")
	return strings.TrimSuffix(m, ":latest")
}

// probeEndpoint asks a local OpenAI-compatible server for its model list (GET
// <endpoint>/models). It backs the settings "Test connection" button, so it
// both confirms the server is up and lets us check the chosen model is present.
func probeEndpoint(ctx context.Context, endpoint string) probeResult {
	target := strings.TrimSuffix(strings.TrimSpace(endpoint), "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return probeResult{err: err}
	}
	req.Header.Set("Authorization", "Bearer local") // ignored by local servers

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return probeResult{err: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return probeResult{err: fmt.Errorf("server responded %s", resp.Status)}
	}

	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return probeResult{err: fmt.Errorf("unexpected response from server: %w", err)}
	}

	models := make([]string, 0, len(body.Data))
	for _, m := range body.Data {
		models = append(models, m.ID)
	}
	return probeResult{models: models}
}
