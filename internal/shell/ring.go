package shell

import "sync"

// Ring keeps the last Cap bytes of a session's raw output and numbers every byte
// with an absolute offset, so a reader can say "everything since offset N" and
// learn whether older output was dropped before it got there.
type Ring struct {
	mu    sync.Mutex
	buf   []byte
	cap   int
	start int64 // absolute offset of buf[0]
}

// NewRing makes a ring that keeps at most capacity bytes.
func NewRing(capacity int) *Ring { return &Ring{cap: capacity} }

// Write appends p, dropping the oldest bytes when the ring is full.
func (r *Ring) Write(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(p) >= r.cap {
		r.start += int64(len(r.buf)) + int64(len(p)-r.cap)
		r.buf = append(r.buf[:0], p[len(p)-r.cap:]...)
		return
	}
	r.buf = append(r.buf, p...)
	if over := len(r.buf) - r.cap; over > 0 {
		r.start += int64(over)
		r.buf = append(r.buf[:0], r.buf[over:]...)
	}
}

// End is the absolute offset one past the last byte written.
func (r *Ring) End() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.start + int64(len(r.buf))
}

// Since returns the bytes from absolute offset off to the end and the new end
// offset. When off is older than the oldest byte kept, the result starts at the
// oldest byte and truncated is true.
func (r *Ring) Since(off int64) (data []byte, end int64, truncated bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	end = r.start + int64(len(r.buf))
	if off < r.start {
		off, truncated = r.start, true
	}
	if off > end {
		off = end
	}
	return append([]byte(nil), r.buf[off-r.start:]...), end, truncated
}
