package planner

import (
	"iter"
	"math/bits"
)

// bitset is a set of small non-negative integers.
type bitset []uint64

func newBitset(size int) bitset { return make(bitset, (size+63)/64) }

func (s bitset) add(i int) { s[i/64] |= 1 << (i % 64) }

func (s bitset) remove(i int) { s[i/64] &^= 1 << (i % 64) }

func (s bitset) has(i int) bool { return s[i/64]&(1<<(i%64)) != 0 }

// meets reports whether s and o have a member in common; o may be nil.
func (s bitset) meets(o bitset) bool {
	for i, word := range o {
		if s[i]&word != 0 {
			return true
		}
	}
	return false
}

func (s bitset) empty() bool {
	for _, word := range s {
		if word != 0 {
			return false
		}
	}
	return true
}

func (s bitset) count() int {
	n := 0
	for _, word := range s {
		n += bits.OnesCount64(word)
	}
	return n
}

// has reports whether s, which may be nil, has the member.
func has(s bitset, i int) bool { return s != nil && s.has(i) }

// keep drops the members o lacks, o being nil or of the same size, and reports
// whether it dropped any.
func (s bitset) keep(o bitset) bool {
	dropped := false
	for i, word := range s {
		var allowed uint64
		if o != nil {
			allowed = o[i]
		}
		if word&^allowed != 0 {
			s[i], dropped = word&allowed, true
		}
	}
	return dropped
}

// join adds the members of o, of the same size.
func (s bitset) join(o bitset) {
	for i, word := range o {
		s[i] |= word
	}
}

// common counts the members s and o share, both of the same size.
func (s bitset) common(o bitset) int {
	n := 0
	for i, word := range o {
		n += bits.OnesCount64(s[i] & word)
	}
	return n
}

// exceeds reports whether s has a member that o, of the same size, lacks.
func (s bitset) exceeds(o bitset) bool {
	for i, word := range s {
		if word&^o[i] != 0 {
			return true
		}
	}
	return false
}

// all yields the members in increasing order.
func (s bitset) all() iter.Seq[int] {
	return func(yield func(int) bool) {
		for i, word := range s {
			for ; word != 0; word &= word - 1 {
				if !yield(i*64 + bits.TrailingZeros64(word)) {
					return
				}
			}
		}
	}
}
