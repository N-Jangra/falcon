# Development

## Requirements

- Go 1.24 or later
- Git

## Build and test

`make help` lists the targets. The usual ones:

```sh
make build   # the four programs, into bin/
make test    # unit and integration tests
make cover   # coverage by package, HTML report in coverage/
make profile # CPU and memory profiles
make check   # formatting, vet, race detector, build
make e2e     # the built programs against a real FTP server
make load    # 60 sessions at once, checking for leaks
make bench   # download speed through the tunnel
```

The Go tests run a small FTP server of their own, so need nothing else. `make
e2e` needs Python 3, `curl` and `openssl`; the first run installs pyftpdlib into
`.e2e/`. It checks transfers, shutdown during a transfer, passwords and
certificates.

Code layout is described in [architecture](../reference/architecture.md).

## End-to-end test by hand

This checks the built programs against a real FTP server, here
[pyftpdlib](https://github.com/giampaolo/pyftpdlib). It needs Python 3 and
`curl`. Run everything from the project root.

Build, and start a test FTP server:

```sh
go build -o bin/ ./cmd/...
python3 -m venv /tmp/ftpenv && /tmp/ftpenv/bin/pip install pyftpdlib
mkdir -p /tmp/ftproot && echo hello > /tmp/ftproot/hello.txt
/tmp/ftpenv/bin/python -m pyftpdlib -i 127.0.0.1 -p 12121 -u test -P test -w -d /tmp/ftproot
```

In a second terminal, start the Falcon server. `config.example.yaml` uses the
tunnel password `changeme`.

```sh
bin/server --config config.example.yaml --listen 127.0.0.1:8080 --ftp 127.0.0.1:12121
```

In a third, the client:

```sh
bin/client --config config.example.yaml --server 127.0.0.1:8080
```

In a fourth:

```sh
curl ftp://test:test@127.0.0.1:2121/
curl ftp://test:test@127.0.0.1:2121/hello.txt
curl -T readme.md ftp://test:test@127.0.0.1:2121/readme.md
curl --disable-epsv ftp://test:test@127.0.0.1:2121/     # PASV instead of EPSV
curl -P - ftp://test:test@127.0.0.1:2121/               # active mode, must fail
```

To test TLS as well, make a certificate with `bin/tlsgen --host localhost` and
add `--tls true` to both the server and the client.

## Conventions

- Run `gofmt` before committing.
- Log with logrus fields. Never log passwords.
- A new setting needs a YAML field, a default, a flag where useful, and a row in
  [configuration](../reference/configuration.md).
- A change to the wire format needs an update to [protocol](../reference/protocol.md).
  Client and server must be upgraded together, as the protocol has no version.
