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
