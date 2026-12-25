# Architecture

## Overview

```
                    your machine                      FTP side
  ┌─────────────┐     ┌───────────────┐          ┌───────────────┐     ┌────────────┐
  │ FTP program │────►│ falcon client │═══ TLS ═►│ falcon server │────►│ FTP server │
  └─────────────┘     └───────────────┘          └───────────────┘     └────────────┘
                  plain                                            plain
```

The client looks like an FTP server to your FTP program. The server looks like
an FTP client to the FTP server. Your FTP user name and password pass through to
the FTP server unchanged.

## Code layout

| Path | Contents |
|---|---|
| `cmd/server`, `cmd/client` | Read the configuration, set up logging and TLS, start the tunnel |
| `cmd/tlsgen`, `cmd/hashpw` | Certificate and password-hash tools |
| `internal/tunnel/client.go` | Local listener, command handling, data listeners, retries |
| `internal/tunnel/server.go` | Accept loop, login, command and data connections, port allowlist |
| `internal/tunnel/ftp.go` | Reading and rewriting passive replies, line splitting |
| `internal/tunnel/proxy.go` | Two-way copy with idle timeout and half-close |
| `internal/tunnel/pool.go` | Limit on FTP sessions, spare connections |
| `internal/tunnel/framed.go` | Framing and heartbeat on command connections |
| `internal/tunnel/compress.go` | Gzip on data connections |
| `internal/stats` | Counters |
| `internal/guard` | Address lists, rate and bandwidth limits |
| `internal/web` | Health pages, statistics, dashboard, admin actions |
| `internal/app` | What each command does; `cmd/` only calls it |
| `internal/tunnel/drain.go` | Waiting for transfers on shutdown |
| `internal/auth` | bcrypt check and the login handshake |
| `internal/config` | YAML, flags, defaults, validation, TLS settings |
| `internal/logger` | logrus setup |
| `pkg/protocol` | Frame encoding, see [protocol.md](protocol.md) |

## Connections

FTP uses one long-lived **command connection**, plus a new **data connection**
for every listing and transfer. Falcon gives each of them its own tunnel
connection. There is no multiplexing.

Each tunnel connection starts the same way:

1. TCP, then TLS if enabled.
2. `MsgAuth` and `MsgAuthResponse`, if authentication is enabled.
3. `MsgOpen`: empty for a command connection, or a port number for data.
4. On a command connection, `MsgData` and `MsgHeartbeat` frames; on a data
   connection, raw bytes.

## A transfer, step by step

```
FTP program        client                    server                   FTP server
    │── connect ────►│── tunnel, MsgOpen "" ──►│── connect ──────────────►│
    │── PASV ───────►│────────────────────────►│─────────────────────────►│
    │                │                         │◄── 227 port P ───────────│
    │                │                         │ note P as allowed
    │                │◄── 227 port P ──────────│
    │                │ listen on port Q
    │◄── 227 port Q ─│
    │── connect Q ──►│── tunnel, MsgOpen "P" ─►│ claim P
    │                │                         │── connect P ────────────►│
    │── RETR file ──►│────────────────────────►│─────────────────────────►│
    │◄══ file data ══│◄═══════ tunnel ═════════│◄═════════════════════════│
```

`EPSV` and its `229` reply work the same way.

## Command handling

The client reads the command connection line by line.

- From the FTP program: `PORT`, `EPRT` and `AUTH` are answered with `502` and
  not forwarded. Everything else is forwarded unchanged.
- From the FTP server: `227` and `229` replies are rewritten to point at the
  client's local listener. Everything else is forwarded unchanged.

The server only reads replies, to learn the passive ports.

## Lifetimes and timeouts

| Connection | Ends when |
|---|---|
| Command | Either end closes it, or three heartbeats are missed. Quiet FTP sessions stay open, so it survives long transfers |
| Data | The transfer finishes, or nothing moves for `idle_timeout` |
| Data listener on the client | One connection arrives, or `client.timeout` passes |
| Allowed port on the server | It is used once, or one minute passes |

For uploads the end of the file is signalled by closing one direction of the
connection. `relay` passes that half-close on and keeps the other direction open.

On shutdown each program stops listening, waits up to `shutdown_timeout` for
data connections to finish, allows half a second for the FTP server's final
reply, then closes everything.

## Limits

- `server.max_connections` counts every tunnel connection, command and data. A
  connection over the limit is closed.
- `server.pool_size` counts command connections. A session over the limit waits
  up to `server.timeout` for a place.
- Spare FTP connections (`spare_connections`) are read up to the greeting and
  handed to one session only. A used connection is logged in as its user, so it
  is closed, never reused.

## Security

- TLS 1.2 or later between client and server, when enabled.
- A bcrypt-checked password on every tunnel connection, when enabled. Both are
  **off** unless the configuration turns them on.
- The server connects only to `ftp_server_addr`, or to a port it has just
  announced to that same client address. Active mode is refused.
- Address lists and limits are applied before TLS and login.
- The client listens on `127.0.0.1` by default.

The [security review](../reports/security.md) lists the remaining risks.
