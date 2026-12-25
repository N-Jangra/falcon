package guard

import (
	"sync"
	"time"
)

// Bucket limits a byte rate. The zero value, and a rate of 0, do not limit.
type Bucket struct {
	mu   sync.Mutex
	rate int64
	free time.Time // when the bytes already taken will have been paid for
}

// NewBucket returns a Bucket for bytesPerSecond.
func NewBucket(bytesPerSecond int64) *Bucket { return &Bucket{rate: bytesPerSecond} }

// SetRate changes the limit.
func (b *Bucket) SetRate(bytesPerSecond int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rate, b.free = bytesPerSecond, time.Time{}
}

// Chunk caps a read so that the flow stays smooth at low rates.
func (b *Bucket) Chunk(n int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rate <= 0 {
		return n
	}
	return int(min(int64(n), max(b.rate/10, 512)))
}

// delay books n bytes and returns how long to wait for them.
func (b *Bucket) delay(n int, now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rate <= 0 || n <= 0 {
		return 0
	}
	// Time lost between reads is made up for, but only briefly, so that a
	// quiet spell does not turn into a burst.
	const catchUp = 50 * time.Millisecond
	switch {
	case b.free.IsZero():
		b.free = now
	case now.Sub(b.free) > catchUp:
		b.free = now.Add(-catchUp)
	}
	b.free = b.free.Add(time.Duration(float64(n) / float64(b.rate) * float64(time.Second)))
	return b.free.Sub(now)
}

// Take waits until n more bytes are within the limit, or until stop closes.
func (b *Bucket) Take(n int, stop <-chan struct{}) {
	if d := b.delay(n, time.Now()); d > 0 {
		select {
		case <-time.After(d):
		case <-stop:
		}
	}
}
