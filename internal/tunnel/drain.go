package tunnel

import (
	"sync/atomic"
	"time"
)

// transfers counts the data connections in progress, so that a shutdown can
// let them finish.
type transfers struct{ n atomic.Int32 }

func (t *transfers) start() (done func()) {
	t.n.Add(1)
	return func() { t.n.Add(-1) }
}

// The FTP server's "transfer complete" reply follows the data.
const replyGrace = 500 * time.Millisecond

// wait returns when no transfer is left, or after limit.
func (t *transfers) wait(limit time.Duration) {
	if limit <= 0 || t.n.Load() == 0 {
		return
	}
	deadline := time.Now().Add(limit)
	for t.n.Load() > 0 {
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(replyGrace)
}
