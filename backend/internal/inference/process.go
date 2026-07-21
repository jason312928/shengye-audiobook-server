package inference

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

// ManagedProcess owns a single Python child. It spawns the process,
// streams its stdout/stderr to the zap logger, and probes /health
// in a background goroutine. The callback is invoked from the
// health goroutine on every state transition:
//
//	ready=true  -> /health returned status=ok
//	ready=false, errMsg=... -> the health goroutine noticed the
//	                           process exited
type ManagedProcess struct {
	spec Spec
	log  *zap.Logger

	mu        sync.Mutex
	cmd       *exec.Cmd
	pid       int
	exited    bool
	exitError error
}

// NewManagedProcess constructs a process wrapper. It does not spawn
// anything until Run is called.
func NewManagedProcess(spec Spec, log *zap.Logger) *ManagedProcess {
	return &ManagedProcess{spec: spec, log: log.Named(string(spec.Kind))}
}

// PID returns the OS PID of the child, or 0 if it hasn't been
// spawned yet (or has already exited).
func (p *ManagedProcess) PID() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pid
}

// Run spawns the child, blocks until it exits, and returns the
// exit error. The callback fires from a separate goroutine on
// health state changes — the caller is responsible for serialising
// access to any shared state. Run never returns nil unless the
// child exits with code 0.
func (p *ManagedProcess) Run(ctx context.Context, onHealth func(ready bool, errMsg string)) error {
	cmd := exec.CommandContext(ctx, p.spec.Command, p.spec.Args...)
	cmd.Dir = p.spec.WorkingDir
	cmd.Env = append(os.Environ(), p.spec.Env...)
	// Put the child in its own process group so the Manager can
	// SIGTERM the whole tree on shutdown.
	cmd.SysProcAttr = processGroupAttr()
	cmd.Stdin = nil
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	p.mu.Lock()
	p.cmd = cmd
	p.pid = cmd.Process.Pid
	p.exited = false
	p.exitError = nil
	p.mu.Unlock()

	// Stream child output to the logger. We deliberately do not
	// block on read; the goroutines return when the pipe closes
	// (i.e. when the child exits).
	go p.pump(stdout, "stdout")
	go p.pump(stderr, "stderr")

	// Health probe loop. It exits as soon as the child's /health
	// returns ok and reports the readiness via the callback.
	healthCtx, healthCancel := context.WithCancel(ctx)
	defer healthCancel()
	go p.probeHealth(healthCtx, onHealth)

	// Block on child exit.
	waitErr := cmd.Wait()
	p.mu.Lock()
	p.exited = true
	p.exitError = waitErr
	p.pid = 0
	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	p.mu.Unlock()
	// Always notify the health goroutine of the exit so the
	// supervisor can transition to StateCrashed even if the
	// process died before ever being healthy.
	if onHealth != nil {
		onHealth(false, fmt.Sprintf("进程退出 (code=%d, err=%v)", exitCode, waitErr))
	}
	if exitCode == 0 && ctx.Err() == nil {
		return nil
	}
	if waitErr != nil {
		return waitErr
	}
	return fmt.Errorf("process exited with code %d", exitCode)
}

// probeHealth polls /health once a second until it returns
// status=ok, or the process exits, or the context is cancelled.
func (p *ManagedProcess) probeHealth(ctx context.Context, onHealth func(ready bool, errMsg string)) {
	// Give the child a moment to bind the port before we start
	// polling. Cold-starting a Whisper model can take ~10s.
	initial := time.NewTimer(500 * time.Millisecond)
	defer initial.Stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	firstAttempt := true
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if !firstAttempt {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		} else {
			firstAttempt = false
			select {
			case <-ctx.Done():
				return
			case <-initial.C:
			}
		}
		if p.isExited() {
			return
		}
		if p.checkHealth(ctx) {
			if onHealth != nil {
				onHealth(true, "")
			}
			return
		}
	}
}

func (p *ManagedProcess) checkHealth(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.spec.HealthURL, nil)
	if err != nil {
		return false
	}
	resp, err := HealthClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	// The inference servers return {"status":"ok",...}. Accept any
	// 200 — the dispatcher will surface detailed errors on the
	// actual synthesis / transcribe call.
	return true
}

func (p *ManagedProcess) isExited() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exited
}

// pump copies child output line-by-line into the zap logger. It
// stops when the pipe is closed (i.e. the child exited).
func (p *ManagedProcess) pump(rd io.Reader, stream string) {
	scanner := bufio.NewScanner(rd)
	// Whisper can spit out long model-loading lines; bump the
	// buffer so we never drop data.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		lower := strings.ToLower(line)
		switch {
		case strings.Contains(lower, "error"), strings.Contains(lower, "exception"), strings.Contains(lower, "traceback"):
			p.log.Warn("子进程输出", zap.String("stream", stream), zap.String("line", line))
		case strings.Contains(lower, "application startup complete"), strings.Contains(lower, "running on"), strings.Contains(lower, "model loaded"):
			p.log.Info("子进程就绪", zap.String("stream", stream), zap.String("line", line))
		default:
			p.log.Debug("子进程输出", zap.String("stream", stream), zap.String("line", line))
		}
	}
}
