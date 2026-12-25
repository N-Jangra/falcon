package tunnel

import (
	"compress/gzip"
	"errors"
	"io"
	"net"
)

// zipped compresses a data connection in both directions. Each write is
// flushed, so that data does not sit in a buffer, and the gzip checksum at the
// end shows up a transfer that was cut short.
type zipped struct {
	net.Conn
	w *gzip.Writer
	r *gzip.Reader
}

// newZipped wraps conn; level is 1 (fastest) to 9 (smallest).
func newZipped(conn net.Conn, level int) (*zipped, error) {
	w, err := gzip.NewWriterLevel(conn, level)
	if err != nil {
		return nil, err
	}
	return &zipped{Conn: conn, w: w}, nil
}

func (z *zipped) Write(p []byte) (int, error) {
	n, err := z.w.Write(p)
	if err == nil {
		err = z.w.Flush()
	}
	return n, err
}

func (z *zipped) Read(p []byte) (int, error) {
	if z.r == nil {
		// Reads the header, which arrives with the peer's first write.
		r, err := gzip.NewReader(z.Conn)
		if err != nil {
			return 0, err
		}
		z.r = r
	}
	return z.r.Read(p)
}

// CloseWrite ends the compressed stream, then the connection's sending side.
func (z *zipped) CloseWrite() error {
	err := z.w.Close()
	half, ok := z.Conn.(interface{ CloseWrite() error })
	if !ok {
		return errors.Join(err, errors.ErrUnsupported)
	}
	return errors.Join(err, half.CloseWrite())
}

var _ io.ReadWriter = (*zipped)(nil)
