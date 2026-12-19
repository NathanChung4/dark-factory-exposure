package store

import (
	"maps"
	"sync"
)

// Counting a summary walks every exposure, and many reads ask for it, some
// beside a plan. So each one counted is kept until a change can alter it, equal
// reads that arrive together share one count, and one count runs at a time,
// which leaves a plan the other processors.

// maxSummaries bounds the summaries kept: there can be one for every pair of a
// day and a day of knowledge.
const maxSummaries = 4096

// unasked is the day of knowledge of a read that names none.
const unasked = -1

// summaryKey is what a read of the summary asks for.
type summaryKey struct{ day, known int64 }

// summaries is filled by reads while they share the store's lock. A change takes
// that lock for itself, so every count under way is over before one is made.
type summaries struct {
	mu       sync.Mutex // guards kept
	kept     map[summaryKey]func() Summary
	counting sync.Mutex // held by the count under way
}

// of returns the summary of the key, which count works out unless it is kept.
func (c *summaries) of(key summaryKey, count func() Summary) Summary {
	c.mu.Lock()
	summary, ok := c.kept[key]
	if !ok {
		summary = sync.OnceValue(func() Summary {
			c.counting.Lock()
			defer c.counting.Unlock()
			return count()
		})
		if c.kept == nil {
			c.kept = map[summaryKey]func() Summary{}
		}
		if len(c.kept) >= maxSummaries {
			for other := range c.kept { // any one of them
				delete(c.kept, other)
				break
			}
		}
		c.kept[key] = summary
	}
	c.mu.Unlock()
	return summary()
}

// forget drops the summaries of day and of later days.
func (c *summaries) forget(day int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.kept, func(key summaryKey, _ func() Summary) bool { return key.day >= day })
}
