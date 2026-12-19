package store

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

// read asks fifty times at once for the summary of key(i) and returns how many
// counts were made and the most that ran together.
func read(c *summaries, key func(i int) summaryKey) (made, together int32) {
	var count, running, most atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			<-start
			k := key(i)
			sum := c.of(k, func() Summary {
				count.Add(1)
				now := running.Add(1)
				for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
				}
				runtime.Gosched()
				running.Add(-1)
				return Summary{Day: k.day}
			})
			if sum.Day != k.day {
				panic("the summary of another day")
			}
		})
	}
	close(start)
	wg.Wait()
	return count.Load(), most.Load()
}

func TestEqualReadsShareOneCount(t *testing.T) {
	var c summaries
	if made, _ := read(&c, func(int) summaryKey { return summaryKey{3, unasked} }); made != 1 {
		t.Errorf("%d counts", made)
	}
}

func TestOneCountRunsAtATime(t *testing.T) {
	var c summaries
	made, together := read(&c, func(i int) summaryKey { return summaryKey{int64(i), unasked} })
	if made != 50 || together != 1 {
		t.Errorf("%d counts, %d together", made, together)
	}
}

func TestSummariesKeptAreBoundedAndForgottenFromADay(t *testing.T) {
	var c summaries
	for i := range int64(maxSummaries + 100) {
		c.of(summaryKey{i, unasked}, func() Summary { return Summary{} })
	}
	if len(c.kept) != maxSummaries {
		t.Fatalf("%d kept", len(c.kept))
	}
	c.forget(1000)
	for key := range c.kept {
		if key.day >= 1000 {
			t.Fatalf("day %d was kept", key.day)
		}
	}
	if len(c.kept) == 0 {
		t.Fatal("the earlier days were forgotten too")
	}
}
