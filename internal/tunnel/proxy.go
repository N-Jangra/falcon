package tunnel

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// relay copies data both ways between two connections and closes both when
// done. An end of stream in one direction is passed on while the other goes on,
// which uploads need. With idle > 0 it gives up after that long without data.
func relay(a, b net.Conn, idle time.Duration) error {
	touch := func() {
		if idle > 0 {
			deadline := time.Now().Add(idle)
			_ = a.SetDeadline(deadline)
			_ = b.SetDeadline(deadline)
		}
	}
	touch()

	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
	)
	pipe := func(dst, src net.Conn) {
		defer wg.Done()
		_, err := io.Copy(dst, &activeReader{src, touch})
		if err == nil {
			if half, ok := dst.(interface{ CloseWrite() error }); ok && half.CloseWrite() == nil {
				return
			}
		} else if !errors.Is(err, net.ErrClosed) {
			once.Do(func() { first = err })
		}
		_ = a.Close()
		_ = b.Close()
	}
	wg.Add(2)
	go pipe(a, b)
	go pipe(b, a)
	wg.Wait()
	_ = a.Close()
	_ = b.Close()
	return first
}

type activeReader struct {
	r     io.Reader
	touch func()
}

func (a *activeReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if n > 0 {
		a.touch()
	}
	return n, err
}
