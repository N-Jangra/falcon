<p align="center">
  <img src="icon.svg" alt="Falcon Tunnel icon" width="160">
</p>

<h1 align="center">Falcon Tunnel</h1>

Reach an FTP server from anywhere, encrypted and without opening the FTP server
to the internet.

## The problem

Plain FTP is old and still widely used, by appliances, cameras, hosting accounts
and file-exchange scripts. It has two difficulties:

- **It is not encrypted.** User names, passwords and files can be read by anyone
  on the way.
- **It is awkward to expose.** Besides port 21, every listing and transfer opens
  another connection on a different port, which firewalls and NAT often break.

Changing the FTP server to fix this is not always possible.

## What Falcon does

Falcon puts one program next to the FTP server and one on your computer, with an
encrypted link between them.

```
your computer                                  where the files are
FTP program ──► falcon client ══ TLS ══► falcon server ──► FTP server
                127.0.0.1:2121            one open port      unchanged
```

- Passwords and files are encrypted between the two Falcon programs.
- Only **one port** needs to be open, however many transfers are running. The FTP
  server can stay private.
- Your FTP program and the FTP server need no changes. You keep your usual FTP
  user name and password.

The link from the Falcon server to the FTP server is **not** encrypted, so run
them on the same machine or on a network you trust.

### Also included

- A tunnel password, with a limit on wrong guesses
- A web dashboard: speeds, open connections, close a connection
- IP allow and deny lists, bandwidth and connection limits
- An audit log of logins, file commands and transfers
- Gzip compression for slow links, and reload without restart

### When to use something else

If you can switch to **SFTP** or **FTPS**, do: they need no extra programs.
Falcon is for when the FTP server or the programs using it have to stay as they
are. It is a young project whose security has not been reviewed by anyone
outside it.

## How to use it

You need Go 1.24 or later to build, and an FTP server that supports passive mode.
Below, `tunnel.example.com` is the machine with the FTP server.

### 1. Build

```sh
git clone https://github.com/N-Jangra/falcon.git
cd falcon
CGO_ENABLED=0 go build -o bin/ ./cmd/...
```

The programs in `bin/` can be copied to another Linux machine of the same type.

### 2. Server, next to the FTP server

```sh
bin/tlsgen --host tunnel.example.com   # makes cert.pem and key.pem
bin/hashpw                             # type a tunnel password, copy the line it prints
```

Save as `server.yaml`:

```yaml
server:
  listen_addr: ":8080"
  ftp_server_addr: "127.0.0.1:21"
auth:
  enabled: true
  password_hash: "PASTE THE LINE FROM hashpw"
tls:
  enabled: true
  cert_file: "cert.pem"
  key_file: "key.pem"
```

```sh
bin/server --config server.yaml
```

Open port 8080 in the firewall.

### 3. Client, on your computer

Copy `cert.pem` from the server (never `key.pem`). Save as `client.yaml`:

```yaml
client:
  tunnel_addr: "tunnel.example.com:8080"
  local_ftp_port: 2121
auth:
  enabled: true
tls:
  enabled: true
  ca_file: "cert.pem"
```

```sh
read -rs FALCON_PASSWORD && export FALCON_PASSWORD   # type the tunnel password
bin/client --config client.yaml
```

### 4. Connect

In your FTP program:

| Setting | Value |
|---|---|
| Host, port | `127.0.0.1`, `2121` |
| User, password | your FTP account |
| Encryption | plain FTP (Falcon does the encrypting) |
| Transfer mode | passive |

Or from a terminal:

```sh
curl ftp://user:password@127.0.0.1:2121/                          # list
curl -o file.zip ftp://user:password@127.0.0.1:2121/file.zip      # download
curl -T report.pdf ftp://user:password@127.0.0.1:2121/report.pdf  # upload
```

### Try it first

Step-by-step tests [on one machine](docs/test/local.md),
[with a VM](docs/test/vm.md) or [with a VPS](docs/test/vps.md). For the web page,
see [the dashboard guide](docs/guides/dashboard.md).

## If something goes wrong

| What you see | Cause |
|---|---|
| `421 The tunnel is not available` (`curl` calls this a timeout) | Wrong password, certificate or server address. The client's log says which |
| `502 Use passive mode` | Turn on passive mode in your FTP program |
| A listing or transfer hangs | The Falcon server cannot reach the FTP server's passive ports |

Not supported: active mode, FTPS from your FTP program, and SFTP.

## Documentation

| Document | Contents |
|---|---|
| **Guides** | |
| [Setup](docs/guides/setup.md) | Build, server, client, FTP programs |
| [Dashboard](docs/guides/dashboard.md) | Local walk-through, web page, admin commands, statistics |
| [TLS](docs/guides/tls.md) | Certificates and pinning |
| [Running it](docs/guides/operations.md) | Service, reload, compression, audit log |
| [Troubleshooting](docs/guides/troubleshooting.md) | Problems and limits |
| **Testing** | |
| [On one machine](docs/test/local.md) | Everything local, with the web page |
| [With a VM](docs/test/vm.md) | Across a local network |
| [With a VPS](docs/test/vps.md) | Over the internet |
| **Reference** | |
| [Configuration](docs/reference/configuration.md) | Every setting and flag |
| [Architecture](docs/reference/architecture.md) | How it works, code layout |
| [Protocol](docs/reference/protocol.md) | Wire format |
| **Reports** | |
| [Security](docs/reports/security.md) | Review, fixes, remaining risks |
| [Performance](docs/reports/performance.md) | Measurements and profile |
| **Project** | |
| [Development](docs/project/development.md) | Building and testing |
| [Requirements](docs/project/requirements.md) | What is built and what is not |
| [Sprints](docs/project/sprints.md) | Plan and progress |
