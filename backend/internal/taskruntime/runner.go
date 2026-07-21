// Package taskruntime provides the polling and lease lifecycle shared by pipeline
// workers. Claiming and processing remain stage-specific through Tick.
package taskruntime

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

type Options struct {
	Name         string
	PollInterval time.Duration
	Log          *zap.Logger
	Tick         func(context.Context) (bool, error)
}

type Runner struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func Start(opts Options) *Runner {
	if opts.PollInterval <= 0 {
		opts.PollInterval = time.Second
	}
	if opts.Log == nil {
		opts.Log = zap.NewNop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{cancel: cancel, done: make(chan struct{})}
	go r.run(ctx, opts)
	return r
}

func (r *Runner) Stop() {
	r.once.Do(r.cancel)
	<-r.done
}

func (r *Runner) run(ctx context.Context, opts Options) {
	defer close(r.done)
	ticker := time.NewTicker(opts.PollInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		worked, err := opts.Tick(ctx)
		if err != nil {
			opts.Log.Warn(opts.Name+" tick error", zap.Error(err))
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// KeepAlive calls renew periodically until the returned stop function is
// invoked or ctx is cancelled. stop waits for the heartbeat goroutine, making
// it safe to complete/fail the task immediately afterwards.
func KeepAlive(ctx context.Context, interval time.Duration, renew func() error, log *zap.Logger) func() {
	if interval <= 0 {
		interval = 20 * time.Second
	}
	if log == nil {
		log = zap.NewNop()
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
				if err := renew(); err != nil {
					log.Warn("task lease renewal failed", zap.Error(err))
				}
			}
		}
	}()
	return func() {
		once.Do(func() { close(stop) })
		<-done
	}
}
