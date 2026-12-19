package api

import (
	"testing"
	"time"
)

func TestReadsTakeTurnsOnlyBesideAPlanAndNeverWaitLong(t *testing.T) {
	turns := newTurns()
	started := time.Now()
	for range readsBesideAPlan + 1 {
		defer turns.take()()
	}
	if waited := time.Since(started); waited >= longestWait {
		t.Errorf("without a plan, reads waited %v", waited)
	}

	turns.planning.Store(true)
	first := turns.take()
	second := make(chan func())
	go func() { second <- turns.take() }()
	select {
	case <-second:
		t.Error("a second read did not wait beside a plan")
	case <-time.After(longestWait / 4):
	}
	first()
	(<-second)()

	defer turns.take()()
	started = time.Now()
	turns.take()()
	if waited := time.Since(started); waited < longestWait || waited > 5*longestWait {
		t.Errorf("behind a read that did not end, another waited %v", waited)
	}
}
