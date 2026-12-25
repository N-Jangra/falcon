// Package guard decides who may connect, how often and how fast.
package guard

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Rules are the access and rate settings. They can be changed while running.
type Rules struct {
	Allow []string // addresses or CIDR blocks; empty allows all
	Deny  []string // checked first

	ConnectionsPerMinute   int // per address; 0 is no limit
	LoginFailuresPerMinute int // per address; 0 is no limit
}

// Guard applies Rules. It is safe for concurrent use.
type Guard struct {
	mu          sync.Mutex
	allow, deny []netip.Prefix
	connMax     int
	failMax     int
	seen        map[netip.Addr]*window
	now         func() time.Time
}

// window counts one address's events in the current minute.
type window struct {
	began        time.Time
	conns, fails int
}

// ParsePrefixes reads addresses and CIDR blocks.
func ParsePrefixes(list []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, text := range list {
		text = strings.TrimSpace(text)
		if addr, err := netip.ParseAddr(text); err == nil {
			addr = addr.Unmap()
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			return nil, fmt.Errorf("%q is not an address or CIDR block", text)
		}
		out = append(out, prefix.Masked())
	}
	return out, nil
}

// New returns a Guard with the given rules.
func New(rules Rules) (*Guard, error) {
	g := &Guard{seen: make(map[netip.Addr]*window), now: time.Now}
	return g, g.Set(rules)
}

// Set replaces the rules. On error the old ones stay.
func (g *Guard) Set(rules Rules) error {
	allow, err := ParsePrefixes(rules.Allow)
	if err != nil {
		return err
	}
	deny, err := ParsePrefixes(rules.Deny)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.allow, g.deny = allow, deny
	g.connMax, g.failMax = rules.ConnectionsPerMinute, rules.LoginFailuresPerMinute
	return nil
}

func addrOf(a net.Addr) netip.Addr {
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap().WithZone("")
}

func contains(list []netip.Prefix, a netip.Addr) bool {
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// window returns the address's count for this minute. g.mu must be held.
func (g *Guard) window(a netip.Addr) *window {
	now := g.now()
	w := g.seen[a]
	if w == nil || now.Sub(w.began) >= time.Minute {
		if len(g.seen) > 10000 { // forget old ones rather than grow for ever
			for k, v := range g.seen {
				if now.Sub(v.began) >= time.Minute {
					delete(g.seen, k)
				}
			}
		}
		w = &window{began: now}
		g.seen[a] = w
	}
	return w
}

// Admit is called for each new connection. It returns why it is refused, or "".
func (g *Guard) Admit(remote net.Addr) string {
	a := addrOf(remote)
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case contains(g.deny, a):
		return "address is denied"
	case len(g.allow) > 0 && !contains(g.allow, a):
		return "address is not allowed"
	}
	if g.connMax == 0 && g.failMax == 0 {
		return ""
	}
	w := g.window(a)
	if g.failMax > 0 && w.fails >= g.failMax {
		return "too many failed logins"
	}
	w.conns++
	if g.connMax > 0 && w.conns > g.connMax {
		return "too many connections"
	}
	return ""
}

// LoginFailed counts a wrong password.
func (g *Guard) LoginFailed(remote net.Addr) {
	a := addrOf(remote)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failMax > 0 {
		g.window(a).fails++
	}
}

// Blocked reports whether the address has used up its failed logins.
func (g *Guard) Blocked(remote net.Addr) bool {
	a := addrOf(remote)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.failMax > 0 && g.window(a).fails >= g.failMax
}
