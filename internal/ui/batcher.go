package ui

import (
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// frameInterval is the shortest time between two batches of events, and so
// between two renders caused by the steps: a step printing thousands of
// lines per second must not cause thousands of renders.
const frameInterval = 50 * time.Millisecond

// eventBatch carries the engine events received since the previous batch.
type eventBatch []any

// batcher collects engine events as they come, so the engine never waits
// for the UI, and hands them over in batches, at most once per frame.
type batcher struct {
	mu      sync.Mutex
	pending []any
	ready   chan struct{}
	last    time.Time
}

func newBatcher() *batcher {
	return &batcher{ready: make(chan struct{}, 1)}
}

// push queues an event; it never blocks.
func (b *batcher) push(ev any) {
	b.mu.Lock()
	b.pending = append(b.pending, ev)
	b.mu.Unlock()
	select {
	case b.ready <- struct{}{}:
	default:
	}
}

// next waits for events and returns them as one batch, no sooner than a
// frame after the previous batch.
func (b *batcher) next() tea.Cmd {
	return func() tea.Msg {
		for {
			<-b.ready
			time.Sleep(time.Until(b.last.Add(frameInterval)))
			b.mu.Lock()
			batch := b.pending
			b.pending = nil
			b.mu.Unlock()
			if len(batch) > 0 {
				b.last = time.Now()
				return eventBatch(batch)
			}
		}
	}
}
