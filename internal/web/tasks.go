package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
)

// Tasks are the short jobs the page waits for (the AI writing a prompt, splitting a story, naming a card):
// they run here in the web process, kept for an hour, and the page polls GET /api/tasks/{id}.
type Tasks struct {
	mu    sync.Mutex
	items map[string]*task
	ctx   context.Context
	TTL   time.Duration
}

type task struct {
	ID      string  `json:"id"`
	Status  string  `json:"status"` // running | done | failed
	Result  any     `json:"result"`
	Error   string  `json:"error"`
	Created float64 `json:"created"`
}

// NewTasks makes a task list whose work stops when ctx ends.
func NewTasks(ctx context.Context) *Tasks {
	return &Tasks{items: map[string]*task{}, ctx: ctx, TTL: time.Hour}
}

func taskID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Spawn starts fn in the background and returns its id.
func (t *Tasks) Spawn(fn func(ctx context.Context) (any, error)) string {
	now := time.Now()
	tk := &task{ID: taskID(), Status: "running", Created: float64(now.UnixNano()) / 1e9}
	t.mu.Lock()
	t.items[tk.ID] = tk
	for id, old := range t.items {
		if now.Sub(time.Unix(0, int64(old.Created*1e9))) > t.TTL {
			delete(t.items, id)
		}
	}
	t.mu.Unlock()
	go func() {
		var res any
		var err error
		func() {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("出错了：%v", p)
				}
			}()
			res, err = fn(t.ctx)
		}()
		t.mu.Lock()
		defer t.mu.Unlock()
		if err != nil {
			tk.Status, tk.Error = "failed", apperr.Message(err)
		} else {
			tk.Status, tk.Result = "done", res
		}
	}()
	return tk.ID
}

// Get is a copy of a task, or nil when it is unknown or expired.
func (t *Tasks) Get(id string) *task {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, ok := t.items[id]
	if !ok {
		return nil
	}
	c := *tk
	return &c
}
