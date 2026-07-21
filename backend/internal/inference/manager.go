// Package inference manages the lifecycle of the local Python
// inference servers (`audiobook-tts-server`, `audiobook-asr-server`).
//
// The Go Controller owns these processes when `inference.manage_locally`
// is true (the default for local dev). On startup the Manager reads
// the active tts/asr dispatch mode, decides which Python servers are
// required, spawns them as children, waits for their `/health` probe
// to return 200, and exposes their state to the /api/health endpoint.
// On a non-zero exit the child is restarted with exponential backoff
// (capped). On Controller shutdown the Manager SIGTERMs each child and
// waits for clean exit before the HTTP server returns.
//
// In production deployments where the Python services are managed by
// an external process supervisor (e.g. supervisord with the three
// program entries), set `inference.manage_locally: false`. The Go
// side then skips the child management entirely and just calls the
// configured URLs.
package inference

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// Kind identifies which Python service a Spec describes.
type Kind string

const (
	KindTTS Kind = "tts"
	KindASR Kind = "asr"
)

// State is the lifecycle state of a single managed process, surfaced
// to /api/health.
type State string

const (
	StateDisabled State = "disabled" // not configured (e.g. backend == online)
	StateStarting State = "starting" // process spawned, not yet healthy
	StateOK       State = "ok"       // /health returned ok
	StateCrashed  State = "crashed"  // exited unexpectedly; awaiting restart
	StateStopped  State = "stopped"  // Manager is shutting it down
)

// Spec describes one Python inference server. The Manager only
// spawns specs whose Enabled() returns true.
type Spec struct {
	Kind        Kind
	DisplayName string
	Command     string        // absolute path to the Python interpreter
	Args        []string      // e.g. ["-m", "audiobook_inference", "tts"]
	Env         []string      // KEY=VALUE pairs (PYTHONPATH, AUDIOBOOK_TTS_PORT, ...)
	WorkingDir  string        // project root; child inherits CWD
	HealthURL   string        // http://127.0.0.1:8791/health
	StartupHint time.Duration // how long to keep trying /health before declaring "starting"
}

// Status is a point-in-time snapshot of one managed process.
type Status struct {
	Kind        Kind
	DisplayName string
	State       State
	PID         int
	StartedAt   time.Time
	Restarts    int
	LastError   string
	HealthURL   string
}

// Manager owns N managed child processes. Construct with New, add
// specs with Add, then call Start. Stop must be called before the
// process exits.
type Manager struct {
	log *zap.Logger

	mu    sync.Mutex
	specs map[Kind]*managed
}

type managed struct {
	spec     Spec
	cancel   context.CancelFunc
	done     chan struct{}
	status   Status
	cmd      *ManagedProcess
	healthCh chan struct{} // closed once the first /health returns ok
}

// New constructs a Manager. log is used for lifecycle events
// ("starting TTS service", "TTS service is ready on :8791", ...).
func New(log *zap.Logger) *Manager {
	return &Manager{
		log:   log,
		specs: make(map[Kind]*managed),
	}
}

// Add registers a spec but does not start it. Call Start to spawn.
func (m *Manager) Add(s Spec) {
	if !needsSpawn(s) {
		m.log.Info("skip inference server (not required by current backend)",
			zap.String("kind", string(s.Kind)),
			zap.String("display", s.DisplayName),
		)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.specs[s.Kind]; exists {
		return
	}
	m.specs[s.Kind] = &managed{
		spec:     s,
		done:     make(chan struct{}),
		status:   Status{Kind: s.Kind, DisplayName: s.DisplayName, State: StateStarting, HealthURL: s.HealthURL},
		healthCh: make(chan struct{}),
	}
}

// Start spawns each registered spec on its own goroutine. It returns
// immediately; callers should WaitReady before opening the HTTP
// listener (or, more commonly, use StartAndWait).
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for kind, entry := range m.specs {
		childCtx, cancel := context.WithCancel(ctx)
		entry.cancel = cancel
		entry.cmd = NewManagedProcess(entry.spec, m.log)
		go m.runLoop(childCtx, entry)
		m.log.Info("正在启动 "+entry.spec.DisplayName,
			zap.String("kind", string(kind)),
			zap.String("command", entry.spec.Command),
			zap.Strings("args", entry.spec.Args),
			zap.String("health_url", entry.spec.HealthURL),
		)
	}
}

// StartAndWait spawns every spec and blocks until either all of
// them report /health = ok, or perSpecTimeout elapses for any one
// spec. On timeout the Manager keeps running; the HTTP server will
// still come up, and the affected spec stays in StateStarting.
func (m *Manager) StartAndWait(ctx context.Context, perSpecTimeout time.Duration) {
	m.Start(ctx)
	m.mu.Lock()
	targets := make([]*managed, 0, len(m.specs))
	for _, entry := range m.specs {
		targets = append(targets, entry)
	}
	m.mu.Unlock()

	for _, entry := range targets {
		select {
		case <-entry.healthCh:
			m.log.Info("本地推理服务已就绪",
				zap.String("kind", string(entry.spec.Kind)),
				zap.String("display", entry.spec.DisplayName),
				zap.String("url", entry.spec.HealthURL),
			)
		case <-time.After(perSpecTimeout):
			m.log.Warn("本地推理服务未在规定时间内就绪，Controller 仍会启动；任务执行可能需要等待模型加载",
				zap.String("kind", string(entry.spec.Kind)),
				zap.String("display", entry.spec.DisplayName),
				zap.String("url", entry.spec.HealthURL),
				zap.Duration("timeout", perSpecTimeout),
			)
		case <-ctx.Done():
			return
		}
	}
}

// WaitReady blocks until every spec reports ok or ctx is cancelled.
// Intended for callers that want to gate on a single deadline.
func (m *Manager) WaitReady(ctx context.Context) {
	m.mu.Lock()
	targets := make([]*managed, 0, len(m.specs))
	for _, entry := range m.specs {
		targets = append(targets, entry)
	}
	m.mu.Unlock()
	for _, entry := range targets {
		select {
		case <-entry.healthCh:
		case <-ctx.Done():
			return
		}
	}
}

// Stop signals every running child to exit and waits for the
// lifecycle goroutines to return. Safe to call multiple times.
func (m *Manager) Stop() {
	m.mu.Lock()
	targets := make([]*managed, 0, len(m.specs))
	for _, entry := range m.specs {
		if entry.cancel != nil {
			entry.cancel()
			targets = append(targets, entry)
		}
	}
	m.mu.Unlock()
	for _, entry := range targets {
		<-entry.done
	}
}

// Status returns a snapshot of every managed process.
func (m *Manager) Status() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.specs))
	for _, entry := range m.specs {
		if entry.cmd != nil {
			entry.status.PID = entry.cmd.PID()
		}
		out = append(out, entry.status)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

// runLoop is the per-spec goroutine. It repeatedly spawns the child,
// waits for it to exit, and reschedules with backoff on crashes.
func (m *Manager) runLoop(ctx context.Context, entry *managed) {
	defer close(entry.done)
	backoff := time.Second
	const maxBackoff = 30 * time.Second
	for {
		if ctx.Err() != nil {
			m.setState(entry, StateStopped, "")
			return
		}
		m.setState(entry, StateStarting, "")
		var becameHealthy atomic.Bool
		err := entry.cmd.Run(ctx, func(ready bool, errMsg string) {
			if ready {
				becameHealthy.Store(true)
				m.markHealthy(entry)
			} else if errMsg != "" {
				m.setState(entry, StateCrashed, errMsg)
			}
		})
		if ctx.Err() != nil {
			m.setState(entry, StateStopped, "")
			return
		}
		m.setState(entry, StateCrashed, errString(err))
		if becameHealthy.Load() {
			backoff = time.Second
		}
		restarts := m.incrementRestarts(entry)
		m.log.Warn("本地推理服务异常退出，将在 backoff 后重启",
			zap.String("kind", string(entry.spec.Kind)),
			zap.String("display", entry.spec.DisplayName),
			zap.Int("restarts", restarts),
			zap.Duration("backoff", backoff),
			zap.Error(err),
		)
		select {
		case <-ctx.Done():
			m.setState(entry, StateStopped, "")
			return
		case <-time.After(backoff):
		}
		if !becameHealthy.Load() {
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

// markHealthy is called by the ManagedProcess once /health returns
// ok for the first time after a (re)start. The first transition
// also closes healthCh so WaitReady unblocks.
func (m *Manager) markHealthy(entry *managed) {
	m.mu.Lock()
	prev := entry.status.State
	entry.status.State = StateOK
	entry.status.LastError = ""
	entry.status.PID = entry.cmd.PID()
	entry.status.StartedAt = time.Now()
	ch := entry.healthCh
	m.mu.Unlock()
	if prev != StateOK {
		// Close the channel exactly once.
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
}

func (m *Manager) incrementRestarts(entry *managed) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry.status.Restarts++
	return entry.status.Restarts
}

func (m *Manager) setState(entry *managed, state State, errMsg string) {
	m.mu.Lock()
	entry.status.State = state
	entry.status.LastError = errMsg
	entry.status.PID = entry.cmd.PID()
	m.mu.Unlock()
}

// HealthClient is a small HTTP client used by ManagedProcess to
// probe /health. Exposed at package level so tests can stub it.
var HealthClient = &http.Client{Timeout: 2 * time.Second}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// needsSpawn decides whether the spec should actually be spawned.
// A spec is "needed" when its Command is non-empty and at least one
// of its Args is non-empty — i.e. the caller actually wired it up.
// Specs that were added but not configured (e.g. TTS in online-only
// mode) have empty Command and are silently skipped.
func needsSpawn(s Spec) bool {
	if s.Command == "" {
		return false
	}
	if len(s.Args) == 0 {
		return false
	}
	return true
}

// ServiceURLFor returns the HTTP origin dispatchers use as their base URL.
func ServiceURLFor(host string, port int) string {
	return fmt.Sprintf("http://%s:%d", host, port)
}

// HealthURLFor returns the dedicated readiness endpoint.
func HealthURLFor(host string, port int) string {
	return ServiceURLFor(host, port) + "/health"
}
