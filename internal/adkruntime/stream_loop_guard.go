package adkruntime

import "strings"

// textLoopSentinel detects degenerate repetition loops in streamed assistant text
// (e.g. a small model endlessly repeating the same phrase until max_tokens).
type textLoopSentinel struct {
	buf []rune
}

func newTextLoopSentinel() *textLoopSentinel {
	return &textLoopSentinel{buf: make([]rune, 0, 512)}
}

func (s *textLoopSentinel) Observe(delta string) bool {
	s.buf = append(s.buf, []rune(delta)...)
	const maxWindow = 512
	if len(s.buf) > maxWindow {
		s.buf = s.buf[len(s.buf)-maxWindow:]
	}
	const minPeriod = 12
	const maxPeriod = 64
	const minRepeats = 6

	n := len(s.buf)
	if n < minPeriod*minRepeats {
		return false
	}
	for period := minPeriod; period <= maxPeriod && period*minRepeats <= n; period++ {
		unit := string(s.buf[n-period:])
		if strings.TrimSpace(unit) == "" {
			continue
		}
		matched := 1
		for k := 2; k <= minRepeats; k++ {
			seg := string(s.buf[n-k*period : n-(k-1)*period])
			if seg != unit {
				break
			}
			matched++
		}
		if matched >= minRepeats {
			return true
		}
	}
	return false
}
