package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"benchplatform/internal/model"
)

var ErrBusy = errors.New("a benchmark run is already in progress; runs are serialised so they cannot interfere with each other")

// Manager owns the single active run.
type Manager struct {
	R      *Runner
	base   context.Context
	mu     sync.Mutex
	curID  string
	cancel context.CancelFunc
	done   chan struct{} // closed when the active run has finished
}

func NewManager(ctx context.Context, r *Runner) *Manager { return &Manager{R: r, base: ctx} }

func newRunID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// Current returns the id of the running benchmark, or "".
func (m *Manager) Current() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.curID
}

// Start validates cfg, creates the run and executes it in the background.
func (m *Manager) Start(cfg model.RunConfig) (*model.Run, error) {
	if cfg.InheritSettings {
		inherited, err := m.R.InheritSettings(cfg)
		if err != nil {
			return nil, err
		}
		inherited.InheritSettings = cfg.InheritSettings
		cfg = inherited
	}
	if err := cfg.Normalize(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.curID != "" {
		return nil, ErrBusy
	}
	if _, err := m.R.resolve(cfg); err != nil {
		return nil, err
	}
	run := &model.Run{ID: newRunID(), Status: "queued", CreatedAt: time.Now().UTC(), Config: cfg,
		Integrations: []*model.IntegrationResult{}}
	m.R.save(run)
	view := *run // returned to the caller; the goroutine below keeps mutating run
	ctx, cancel := context.WithCancel(m.base)
	done := make(chan struct{})
	m.curID, m.cancel, m.done = run.ID, cancel, done
	go func() {
		defer func() {
			if p := recover(); p != nil {
				run.Status, run.Error = "failed", fmt.Sprintf("engine panic: %v", p)
				m.R.save(run)
			}
			cancel()
			m.mu.Lock()
			m.curID, m.cancel = "", nil
			m.mu.Unlock()
			close(done)
		}()
		m.R.Execute(ctx, run)
	}()
	return &view, nil
}

// Wait blocks until the active run has finished (it returns at once when no run is active).
func (m *Manager) Wait() {
	m.mu.Lock()
	d := m.done
	m.mu.Unlock()
	if d != nil {
		<-d
	}
}

// Cancel stops the active run; the SUT container is removed and partial results are kept.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.curID == "" || m.curID != id {
		return fmt.Errorf("run %q is not the active run", id)
	}
	m.cancel()
	return nil
}
