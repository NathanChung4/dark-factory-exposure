package version

import "strings"

// The bytes that order the characters of a crane non-digit run.
const (
	tilde    = 1 // older than the end of a run
	endOfRun = 2
	upper    = 3          // 'A' to 'Z'
	lower    = upper + 26 // 'a' to 'z'
	dot      = lower + 26
	plus     = dot + 1
)

// craneKey encodes [epoch:]upstream[-revision].
func craneKey(key []byte, text string) ([]byte, bool) {
	var epoch uint32
	if before, after, found := strings.Cut(text, ":"); found {
		n, ok := number(before)
		if !ok {
			return nil, false
		}
		epoch, text = n, after
	}
	upstream, revision, found := strings.Cut(text, "-")
	if !found {
		revision = "0"
	}
	if upstream == "" || !isDigit(upstream[0]) || revision == "" {
		return nil, false
	}
	key, ok := appendPart(appendNumber(key, epoch), upstream)
	if !ok {
		return nil, false
	}
	return appendPart(key, revision)
}

// appendPart appends the alternating non-digit and digit runs of an upstream
// part or a revision, then one empty pair: what a part that has ended compares
// as against a longer one.
func appendPart(key []byte, s string) ([]byte, bool) {
	for {
		i := 0
		for ; i < len(s) && !isDigit(s[i]); i++ {
			c, ok := rank(s[i])
			if !ok {
				return nil, false
			}
			key = append(key, c)
		}
		s = s[i:]
		for i = 0; i < len(s) && isDigit(s[i]); i++ {
		}
		var n uint32
		if i > 0 {
			var ok bool
			if n, ok = digits(s[:i]); !ok {
				return nil, false
			}
		}
		key = appendNumber(append(key, endOfRun), n)
		if s = s[i:]; s == "" {
			return appendNumber(append(key, endOfRun), 0), true
		}
	}
}

func rank(c byte) (byte, bool) {
	switch {
	case c == '~':
		return tilde, true
	case 'A' <= c && c <= 'Z':
		return upper + c - 'A', true
	case 'a' <= c && c <= 'z':
		return lower + c - 'a', true
	case c == '.':
		return dot, true
	case c == '+':
		return plus, true
	}
	return 0, false
}
