package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/njangra/falcon-tunnel/internal/web"
)

// HashPassword reads a password from in and writes its bcrypt hash to out.
func HashPassword(in io.Reader, out, prompt io.Writer) error {
	fmt.Fprint(prompt, "Password (shown as you type): ")
	line, err := bufio.NewReader(in).ReadString('\n')
	password := strings.TrimRight(line, "\r\n")
	if password == "" {
		return fmt.Errorf("no password given: %v", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	_, err = fmt.Fprintln(out, hash)
	return err
}

// Certificate writes a self-signed certificate and its key.
func Certificate(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("tlsgen", flag.ContinueOnError)
	host := fs.String("host", "localhost", "Comma-separated hostnames or IPs for the certificate")
	days := fs.Int("days", 365, "Certificate validity in days")
	certPath := fs.String("cert", "cert.pem", "Output certificate path")
	keyPath := fs.String("key", "key.pem", "Output private key path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cert, key, err := config.GenerateSelfSigned(*host, time.Duration(*days)*24*time.Hour)
	if err != nil {
		return fmt.Errorf("generate self-signed cert: %w", err)
	}
	if err := os.WriteFile(*certPath, cert, 0o644); err != nil {
		return fmt.Errorf("write cert: %w", err)
	}
	// Removed first, so that an old file's permissions are not kept.
	_ = os.Remove(*keyPath)
	if err := os.WriteFile(*keyPath, key, 0o600); err != nil {
		return fmt.Errorf("write key: %w", err)
	}
	_, err = fmt.Fprintf(out, "Wrote cert: %s\nWrote key: %s\nHosts: %s\nValid: %d days\n", *certPath, *keyPath, *host, *days)
	return err
}

const adminUsage = "usage: admin [-addr host:port] list | stats | kill ID | reload"

// Admin asks a running server or client, through its status pages.
func Admin(args []string, password string, out io.Writer) error {
	fs := flag.NewFlagSet("admin", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:9090", "status.listen_addr of the program")
	if err := fs.Parse(args); err != nil {
		return err
	}
	call := func(method, path string) ([]byte, error) {
		req, err := http.NewRequest(method, "http://"+*addr+path, nil)
		if err != nil {
			return nil, err
		}
		if password != "" {
			req.SetBasicAuth(web.User, password)
		}
		req.Header.Set(web.AdminHeader, "1")
		res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusUnauthorized {
			return nil, errors.New("wrong or missing password: set FALCON_ADMIN_PASSWORD")
		}
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(body)))
		}
		return body, nil
	}
	simple := func(method, path string) error {
		body, err := call(method, path)
		if err == nil {
			_, err = out.Write(body)
		}
		return err
	}

	switch command := fs.Arg(0); {
	case command == "list" && fs.NArg() == 1:
		body, err := call("GET", "/connections")
		if err != nil {
			return err
		}
		var list []stats.Connection
		if err := json.Unmarshal(body, &list); err != nil {
			return err
		}
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tKIND\tFROM\tSECONDS\tUP\tDOWN")
		for _, c := range list {
			fmt.Fprintf(w, "%d\t%s\t%s\t%.0f\t%d\t%d\n", c.ID, c.Kind, c.Remote, c.Seconds, c.BytesUp, c.BytesDown)
		}
		return w.Flush()
	case command == "stats" && fs.NArg() == 1:
		return simple("GET", "/stats")
	case command == "kill" && fs.NArg() == 2:
		return simple("POST", "/admin/kill/"+fs.Arg(1))
	case command == "reload" && fs.NArg() == 1:
		return simple("POST", "/admin/reload")
	}
	return errors.New(adminUsage)
}
