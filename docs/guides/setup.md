# Setup

Build, configure and run Falcon Tunnel. To try it on one machine first, see
[the local test](../test/local.md). All settings are
in [configuration](../reference/configuration.md).

## Before you start

You need:

- an FTP server that supports **passive mode**,
- a machine that can reach it, to run the Falcon server,
- Go 1.24 or later, to build the programs.

The link between the Falcon server and the FTP server is **not** encrypted. Run
both on the same machine, or on a network you trust.

## Build

```sh
go build -o bin/ ./cmd/...
```

| Program | Runs on | Purpose |
|---|---|---|
| `bin/server` | the FTP side | Accepts tunnel connections and talks to the FTP server |
| `bin/client` | your machine | Listens for your FTP program |
| `bin/tlsgen` | anywhere | Makes a self-signed certificate |
| `bin/hashpw` | anywhere | Turns a password into the hash the server stores |
| `bin/admin` | next to a server or client | Lists and closes connections, reloads settings |

## Server

```yaml
# server.yaml
server:
  listen_addr: ":8080"
  ftp_server_addr: "127.0.0.1:21"
auth:
  enabled: true
  password_hash: "PASTE THE OUTPUT OF bin/hashpw"
tls:
  enabled: true
  cert_file: "cert.pem"
  key_file: "key.pem"
```

```sh
bin/tlsgen --host "tunnel.example.com"   # writes cert.pem and key.pem
bin/hashpw                               # type the password, press Enter
bin/server --config server.yaml
```

`hashpw` shows the password as you type it. Relative paths in the config are
read from the folder you start the program in.

Only the listen port (8080 here) needs to be open to clients. The FTP server's
port and passive ports only need to be reachable from the Falcon server.

## Client

Copy `cert.pem` from the server. Never copy `key.pem`.

```yaml
# client.yaml
client:
  tunnel_addr: "tunnel.example.com:8080"
  local_ftp_port: 2121
auth:
  enabled: true
tls:
  enabled: true
  ca_file: "cert.pem"
  server_name: "tunnel.example.com"
```

```sh
read -rs FALCON_PASSWORD && export FALCON_PASSWORD
bin/client --config client.yaml
```

`auth.enabled` and `tls.enabled` must be the same on both sides.

The password is taken from, in order: `--client-password`, the
`FALCON_PASSWORD` environment variable, then `client.password` in the file.
Prefer the variable: a flag shows up in the process list.

## Connecting your FTP program

| Setting | Value |
|---|---|
| Host | `127.0.0.1` |
| Port | `2121` |
| User name and password | your **FTP** account, not the tunnel password |
| Encryption | plain FTP |
| Transfer mode | passive |

In FileZilla these are in the Site Manager: set "Encryption" to "Only use plain
FTP" and, on the "Transfer Settings" tab, "Transfer mode" to "Passive".

With `curl`:

```sh
curl ftp://user:password@127.0.0.1:2121/                                  # list
curl -o file.zip ftp://user:password@127.0.0.1:2121/file.zip              # download
curl -T report.pdf ftp://user:password@127.0.0.1:2121/report.pdf          # upload
curl ftp://user:password@127.0.0.1:2121/ -Q "DELE report.pdf"             # delete
```
