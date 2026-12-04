package session

import "sync"

// Ring is a fixed-size byte buffer that keeps the most recent writes,
// remembering the total number of bytes ever written.
type Ring struct {
	mu sync.Mutex
	b  []byte
	// pos is the write offset in b; total is the number of bytes written.
	pos   int
	total int64
}

// NewRing returns a ring with the given capacity in bytes.
func NewRing(capacity int) *Ring {
	return &Ring{b: make([]byte, capacity)}
}

// Write appends p, dropping the oldest bytes when over capacity.
func (r *Ring) Write(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(p) >= len(r.b) {
		copy(r.b, p[len(p)-len(r.b):])
		r.pos = 0
		r.total += int64(len(p))
		return
	}
	n := copy(r.b[r.pos:], p)
	if n < len(p) {
		copy(r.b, p[n:])
	}
	r.pos = (r.pos + len(p)) % len(r.b)
	r.total += int64(len(p))
}

// Total returns the number of bytes ever written, including dropped ones.
func (r *Ring) Total() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.total
}

// Capacity returns the ring size in bytes.
func (r *Ring) Capacity() int {
	return len(r.b)
}

// Snapshot returns the current content in order, trimmed to a safe Replay
// boundary. Once the ring has rotated, its start is an arbitrary byte inside
// whatever was written, so the snapshot starts at the next escape sequence (or
// the next UTF-8 rune) instead of in the middle of one.
func (r *Ring) Snapshot() []byte {
	r.mu.Lock()
	rotated := r.total >= int64(len(r.b))
	data := make([]byte, 0, len(r.b))
	if rotated {
		data = append(data, r.b[r.pos:]...)
		data = append(data, r.b[:r.pos]...)
	} else {
		data = append(data, r.b[:r.total]...)
	}
	r.mu.Unlock()
	if rotated {
		data = trimLeadingBoundary(data)
	}
	return TrimToEscapeBoundary(data)
}
