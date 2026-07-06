package model

import (
	"fmt"
	"sync"
	"time"

	"github.com/rdsslab/whisper-local/internal/logger"
	"github.com/rdsslab/whisper-local/pkg/whisper"
)

// Manager coordinates the in-RAM lifecycle of the Whisper model context
type Manager struct {
	mu           sync.Mutex
	ctx          *whisper.Context
	modelPath    string
	activeTasks  int
	lastAccessed time.Time
	idleTimeout  time.Duration
	loaded       bool
}

// GlobalManager is the shared model manager instance
var GlobalManager *Manager

// Init sets up the model manager and starts the idle check loop
func Init(modelPath string, idleTimeoutSeconds int) {
	GlobalManager = &Manager{
		modelPath:    modelPath,
		idleTimeout:  time.Duration(idleTimeoutSeconds) * time.Second,
		lastAccessed: time.Now(),
	}
	go GlobalManager.idleUnloadLoop()
}

// AcquireContext increments active tasks, lazy-loads the model if needed, and returns the context
func (m *Manager) AcquireContext() (*whisper.Context, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.activeTasks++
	m.lastAccessed = time.Now()

	if m.ctx == nil {
		logger.Log.Info("Lazy loading whisper model", "path", m.modelPath)
		ctx, err := whisper.NewContext(m.modelPath)
		if err != nil {
			m.activeTasks-- // Rollback reference count on error
			return nil, fmt.Errorf("failed to lazy-load model: %w", err)
		}
		m.ctx = ctx
		m.loaded = true
		logger.Log.Info("Whisper model loaded successfully")
	}

	return m.ctx, nil
}

// ReleaseContext decrements the active task count and updates the last access time
func (m *Manager) ReleaseContext() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.activeTasks > 0 {
		m.activeTasks--
	}
	m.lastAccessed = time.Now()
}

// IsLoaded returns whether the model is currently in memory
func (m *Manager) IsLoaded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded
}

// GetStats returns (loaded, last_accessed_time, time_to_idle_seconds)
func (m *Manager) GetStats() (bool, time.Time, float64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	timeToIdle := float64(0)
	if m.loaded && m.activeTasks == 0 {
		elapsed := time.Since(m.lastAccessed)
		if elapsed < m.idleTimeout {
			timeToIdle = (m.idleTimeout - elapsed).Seconds()
		}
	}

	return m.loaded, m.lastAccessed, timeToIdle
}

func (m *Manager) idleUnloadLoop() {
	ticker := time.NewTicker(10 * time.Second)
	for range ticker.C {
		m.checkIdleUnload()
	}
}

func (m *Manager) checkIdleUnload() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.loaded || m.ctx == nil {
		return
	}

	if m.activeTasks == 0 && time.Since(m.lastAccessed) > m.idleTimeout {
		logger.Log.Info("Unloading whisper model due to idle timeout", "timeout", m.idleTimeout)
		m.ctx.Free()
		m.ctx = nil
		m.loaded = false
		logger.Log.Info("Whisper model unloaded from RAM")
	}
}
