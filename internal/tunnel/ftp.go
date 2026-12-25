package tunnel

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// FTP uses a second TCP connection for every listing and transfer. In passive
// mode the server announces its port in a reply on the command connection; the
// tunnel reads those replies so that the second connection can follow it.

var (
	pasvReply = regexp.MustCompile(`^227 .*?\d+,\d+,\d+,\d+,(\d+),(\d+)`)
	epsvReply = regexp.MustCompile(`^229 .*?\((.)(.)(.)(\d+)(.)\)`)
)

// passivePort returns the port announced by a 227 or 229 reply.
func passivePort(line string) (port int, extended, ok bool) {
	if m := pasvReply.FindStringSubmatch(line); m != nil {
		hi, _ := strconv.Atoi(m[1])
		lo, _ := strconv.Atoi(m[2])
		if hi > 255 || lo > 255 || hi*256+lo == 0 {
			return 0, false, false
		}
		return hi*256 + lo, false, true
	}
	if m := epsvReply.FindStringSubmatch(line); m != nil {
		n, _ := strconv.Atoi(m[4])
		if n < 1 || n > 65535 {
			return 0, false, false
		}
		return n, true, true
	}
	return 0, false, false
}

// passiveText builds the reply that sends the FTP program to addr instead.
func passiveText(addr *net.TCPAddr, extended bool) string {
	if extended {
		return fmt.Sprintf("229 Entering Extended Passive Mode (|||%d|)\r\n", addr.Port)
	}
	ip := addr.IP.To4()
	if ip == nil {
		return "425 Use EPSV over IPv6.\r\n"
	}
	return fmt.Sprintf("227 Entering Passive Mode (%s,%d,%d).\r\n",
		strings.ReplaceAll(ip.String(), ".", ","), addr.Port>>8, addr.Port&0xff)
}

// command splits an FTP command line into its verb and argument.
func command(line []byte) (verb, argument string) {
	// Telnet control bytes may come first (RFC 959, used with ABOR).
	text := strings.TrimLeftFunc(strings.TrimRight(string(line), "\r\n"), func(r rune) bool {
		return r < 'A' || r > 'z'
	})
	verb, argument, _ = strings.Cut(text, " ")
	return strings.ToUpper(verb), argument
}

// eachLine passes src to fn a line at a time, until src ends or fn fails.
// A line longer than the buffer is passed on in pieces.
func eachLine(src io.Reader, fn func(line []byte) error) error {
	r := bufio.NewReaderSize(src, 8192)
	for {
		line, err := r.ReadSlice('\n')
		if len(line) > 0 {
			if werr := fn(line); werr != nil {
				return werr
			}
		}
		switch {
		case err == nil, errors.Is(err, bufio.ErrBufferFull):
		case errors.Is(err, io.EOF), errors.Is(err, net.ErrClosed):
			return nil
		default:
			return err
		}
	}
}
