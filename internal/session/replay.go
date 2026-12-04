package session

import (
	"bytes"
	"slices"
)

// TrimToEscapeBoundary drops the leading bytes of b so that feeding only the
// remainder to a fresh terminal leaves the most recently drawn screen intact.
//
// It removes a trailing partial sequence (UTF-8, CSI, or OSC) so the caller
// never replays half a sequence that the tail of the buffer carries. Then, when
// the buffer contains a clear-screen sequence, playback starts at the last one:
// the screen is fully redrawn after a clear, so the older bytes cannot change
// what the user sees.
func TrimToEscapeBoundary(b []byte) []byte {
	b = trimPartialSequence(b)
	if len(b) == 0 {
		return b
	}

	// Only erase-display sequences count: cursor-home alone often comes from
	// plain newlines, and cutting there would drop ordinary output. The cut
	// keeps the tail of a redrawn screen even when it is short: showing only the
	// redrawn part is correct, while the full history would duplicate it.
	clearIdx := -1
	for _, seq := range [][]byte{[]byte("\x1b[2J"), []byte("\x1b[3J")} {
		if i := bytes.LastIndex(b, seq); i > clearIdx {
			clearIdx = i
		}
	}
	if clearIdx < 0 {
		return b
	}
	// Replay from the clear sequence itself: everything before it is invisible
	// once the screen is cleared, and the redraw that follows is exactly what a
	// fresh terminal needs.
	return b[clearIdx:]
}

// trimPartialSequence strips a trailing partial UTF-8 sequence and a trailing
// CSI or OSC sequence that has no final byte yet.
func trimPartialSequence(b []byte) []byte {
	if n := partialUTF8Len(b); n > 0 {
		b = b[:len(b)-n]
	}
	if i := lastIncompleteCSI(b); i >= 0 {
		b = b[:i]
	}
	if i, ok := lastUnterminatedOSC(b); ok {
		b = b[:i]
	}
	return b
}

// partialUTF8Len returns the length of an incomplete UTF-8 sequence at the end
// of b, or 0.
func partialUTF8Len(b []byte) int {
	for i := 1; i <= 3 && i <= len(b); i++ {
		c := b[len(b)-i]
		if c < 0x80 {
			return 0
		}
		if c >= 0xC0 {
			need := 2
			switch {
			case c >= 0xF0:
				need = 4
			case c >= 0xE0:
				need = 3
			}
			if i < need {
				return i
			}
			return 0
		}
	}
	return 0
}

// lastIncompleteCSI returns the index of a trailing ESC[ that has no final
// byte, or -1.
func lastIncompleteCSI(b []byte) int {
	i := bytes.LastIndexByte(b, 0x1b)
	if i < 0 {
		return -1
	}
	rest := b[i+1:]
	if len(rest) == 0 || rest[0] != '[' {
		return -1
	}
	for _, c := range rest[1:] {
		if c >= 0x40 && c <= 0x7e {
			return -1
		}
	}
	return i
}

// lastUnterminatedOSC returns the index of a trailing ESC] without BEL or ST
// terminator, and whether one exists.
func lastUnterminatedOSC(b []byte) (int, bool) {
	idx := bytes.LastIndex(b, []byte("\x1b]"))
	if idx < 0 {
		return 0, false
	}
	rest := b[idx+2:]
	if bytes.ContainsRune(rest, '\a') || bytes.Contains(rest, []byte("\x1b\\")) {
		return 0, false
	}
	return idx, true
}

// leadingScan is how far past a rotated ring boundary an escape sequence is
// searched for.
const leadingScan = 8192

// trimLeadingBoundary makes the start of a rotated ring snapshot parseable:
// skip UTF-8 continuation bytes, and when an escape sequence starts within the
// first few KiB, start there (the bytes before it can be its middle).
func trimLeadingBoundary(b []byte) []byte {
	for len(b) > 0 && b[0]&0xC0 == 0x80 {
		b = b[1:]
	}
	if i := bytes.IndexByte(b, 0x1b); i > 0 && i <= leadingScan {
		return b[i:]
	}
	return b
}

// Clone returns a copy of b.
func Clone(b []byte) []byte {
	return slices.Clone(b)
}
