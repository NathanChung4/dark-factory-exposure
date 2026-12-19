package api

import (
	"sync/atomic"
	"time"
)

// A plan is one computation among however many reads are in flight, and with
// both processors serving them it gets a fraction of one. While it is worked out
// the reads take turns, which leaves it a processor to itself.
const (
	readsBesideAPlan = 1
	longestWait      = 100 * time.Millisecond // a read waits no longer for its turn
)

type turns struct {
	planning atomic.Bool
	free     chan struct{}
}

func newTurns() *turns { return &turns{free: make(chan struct{}, readsBesideAPlan)} }

// take waits for a read's turn and returns what gives it up.
func (t *turns) take() (done func()) {
	if !t.planning.Load() {
		return func() {}
	}
	wait := time.NewTimer(longestWait)
	defer wait.Stop()
	select {
	case t.free <- struct{}{}:
		return func() { <-t.free }
	case <-wait.C:
		return func() {}
	}
}
