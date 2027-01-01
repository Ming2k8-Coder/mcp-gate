package server

import (
	"context"
	"sync"
	"time"

	"swarm-gate/internal/tools"
)

type boardSupervisorState struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
}

func (s *Server) boardSupervisor() *boardSupervisorState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.supervisor == nil {
		s.supervisor = &boardSupervisorState{}
	}
	return s.supervisor
}

// StartCrashRecoverySupervisor starts a cancellable background loop that scans
// claimed board tasks across all registered workspaces for stale heartbeats.
func (s *Server) StartCrashRecoverySupervisor(parent context.Context, interval time.Duration, sup tools.CrashRecoverySupervisor) {
	if interval <= 0 {
		interval = 2 * time.Minute
	}
	st := s.boardSupervisor()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.running {
		return
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	st.cancel = cancel
	st.done = done
	st.running = true

	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if s.cfg == nil {
					continue
				}
				for _, ws := range s.cfg.ListWorkspaces() {
					_, _ = tools.ReclaimStaleBoardTasks(ws.Name, sup, now)
				}
			}
		}
	}()
}

// StopCrashRecoverySupervisor stops the running supervisor loop and waits for it to exit.
func (s *Server) StopCrashRecoverySupervisor() {
	st := s.boardSupervisor()
	st.mu.Lock()
	cancel := st.cancel
	done := st.done
	st.cancel = nil
	st.done = nil
	st.running = false
	st.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
