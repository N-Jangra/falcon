# Falcon Tunnel

Use a remote FTP server through one authenticated, encrypted connection. Your
FTP program connects to Falcon on your own computer; Falcon carries the whole
session, including listings, downloads and uploads, to the server side.

```
FTP program ──► falcon client ══ TLS ══► falcon server ──► FTP server
 (your machine)   127.0.0.1:2121            :8080           (private network)
```

Only the middle link is encrypted. Run the Falcon server on the FTP server's
machine or on a network you trust.

## Build

Needs Go 1.24 or later.

```sh
go build -o bin/ ./cmd/...
```

This makes `server`, `client`, `hashpw` and `tlsgen` in `bin/`.

## Set up the server

1. Make a certificate, naming the address clients will use:

   ```sh
   bin/tlsgen --host "tunnel.example.com" --days 365
   ```

2. Make a password hash:

   ```sh
   bin/hashpw
   ```

3. Write `server.yaml`:

   ```yaml
   server:
     listen_addr: ":8080"
     ftp_server_addr: "127.0.0.1:21"
   auth:
     enabled: true
     password_hash: "PASTE THE HASH HERE"
   tls:
     enabled: true
     cert_file: "cert.pem"
     key_file: "key.pem"
   ```

4. Run it: `bin/server --config server.yaml`

Open only port 8080 in the firewall.

## Set up the client

1. Copy `cert.pem` (never `key.pem`) from the server.
2. Write `client.yaml`:

   ```yaml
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

3. Run it, giving the password in the environment:

   ```sh
   read -rs FALCON_PASSWORD && export FALCON_PASSWORD
   bin/client --config client.yaml
   ```

## Use it

Point your FTP program at `127.0.0.1`, port `2121`, with your usual FTP user name
and password. Choose **plain FTP** and **passive mode**.

```sh
curl ftp://user:password@127.0.0.1:2121/
curl -o file.zip ftp://user:password@127.0.0.1:2121/file.zip
curl -T report.pdf ftp://user:password@127.0.0.1:2121/report.pdf
```

## What is not supported

- **Active mode** (`PORT`, `EPRT`): refused with a `502` reply.
- **FTPS** from your FTP program (`AUTH TLS`, or implicit FTPS): the tunnel
  provides the encryption, and has to read the server's passive replies.
- **SFTP**: a different protocol, which runs over SSH.

## Settings

| Setting | Meaning | Default |
|---|---|---|
| `client.listen_host` | Address the client listens on | `127.0.0.1` |
| `client.local_ftp_port` | Port for your FTP program | 2121 |
| `client.idle_timeout`, `server.idle_timeout` | Ends a listing or transfer that stops moving | 60s |
| `server.pool_size` | FTP sessions at once | 50 |
| `server.max_connections` | Tunnel connections at once; each transfer uses one more | 100 |

Command connections have no tunnel time limit, so that they survive long
transfers. Your FTP server's own limit applies.

Setting `client.listen_host` to another address lets other machines use your
tunnel. Their link to the client is not encrypted.

## Problems

| What you see | Cause |
|---|---|
| `421 The tunnel is not available` (`curl` calls this a timeout) | Wrong password, certificate or server address. The client log says which |
| `502 Use passive mode` | Turn on passive mode in your FTP program |
| A listing or transfer hangs | The server must be able to reach the FTP server's passive ports |

## Project layout

- `cmd/` - the four programs
- `internal/tunnel` - client, server and FTP handling
- `internal/auth`, `internal/config`, `internal/logger`
- `pkg/protocol` - message framing, described in [docs/protocol.md](docs/protocol.md)
- `sprints.md` - ideas not built yet, such as metrics and a dashboard

Run the tests with `go test ./...`.
