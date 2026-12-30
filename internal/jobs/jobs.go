// Package jobs runs long operations in the background, so closing the browser
// does not interrupt an installation or a system upgrade.
package jobs

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"slices"
	"sync"
	"time"
)

const (
	maxOutput = 512 * 1024
	keepJobs  = 20
	timeLimit = time.Hour
)

var ErrBusy = errors.New("another operation of this kind is still running")

type Status string

const (
	Running Status = "running"
	Done    Status = "done"
	Failed  Status = "failed"
)

type View struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Status   Status    `json:"status"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
}

type Job struct {
	mu      sync.Mutex
	view    View
	out     []byte
	dropped int
	changed chan struct{}
}

// Write appends output and wakes up everyone who follows the job.
func (j *Job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.out = append(j.out, p...)
	if extra := len(j.out) - maxOutput; extra > 0 {
		j.out = append([]byte{}, j.out[extra:]...)
		j.dropped += extra
	}
	j.notify()
	return len(p), nil
}

func (j *Job) notify() {
	close(j.changed)
	j.changed = make(chan struct{})
}

func (j *Job) View() View {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.view
}

// Follow emits output from the beginning, then live until the job finishes.
func (j *Job) Follow(ctx context.Context, emit func(chunk string) error) error {
	pos := 0
	for {
		j.mu.Lock()
		pos = max(pos, j.dropped)
		chunk := string(j.out[pos-j.dropped:])
		pos += len(chunk)
		wait, finished := j.changed, j.view.Status != Running
		j.mu.Unlock()
		if chunk != "" {
			if err := emit(chunk); err != nil {
				return err
			}
		}
		if finished {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wait:
		}
	}
}

type Manager struct {
	mu   sync.Mutex
	jobs []*Job
	wg   sync.WaitGroup
}

// Start launches fn. Only one job per kind runs at a time, because both apt and
// Compose projects dislike concurrent changes.
func (m *Manager) Start(kind, title string, fn func(ctx context.Context, out io.Writer) error) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if v := j.View(); v.Kind == kind && v.Status == Running {
			return nil, ErrBusy
		}
	}
	j := &Job{
		view:    View{ID: rand.Text(), Kind: kind, Title: title, Status: Running, Started: time.Now()},
		changed: make(chan struct{}),
	}
	m.jobs = append(m.jobs, j)
	if len(m.jobs) > keepJobs {
		if i := slices.IndexFunc(m.jobs, func(j *Job) bool { return j.View().Status != Running }); i >= 0 {
			m.jobs = slices.Delete(m.jobs, i, i+1)
		}
	}
	m.wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeLimit)
		defer cancel()
		err := fn(ctx, j)
		j.mu.Lock()
		defer j.mu.Unlock()
		j.view.Status, j.view.Finished = Done, time.Now()
		if err != nil {
			j.view.Status, j.view.Error = Failed, err.Error()
		}
		j.notify()
	})
	return j, nil
}

func (m *Manager) Get(id string) (*Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.view.ID == id { // the ID never changes, so no job lock is needed
			return j, true
		}
	}
	return nil, false
}

func (m *Manager) List() []View {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []View{}
	for _, j := range slices.Backward(m.jobs) {
		out = append(out, j.View())
	}
	return out
}

// Busy reports whether an operation is running.
func (m *Manager) Busy() bool {
	return slices.ContainsFunc(m.List(), func(v View) bool { return v.Status == Running })
}

// Wait blocks until all jobs finish. Stopping apt halfway could leave the
// system with half-configured packages.
func (m *Manager) Wait() { m.wg.Wait() }
