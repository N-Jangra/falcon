# Configuration

Every setting goes in the YAML file. A flag overrides the file. Without
`--config`, the defaults below apply, with authentication and TLS **off**.

Boolean flags need a value: `--tls true`, not `--tls`. A key or argument the
program does not know is an error, so that typos are noticed.

### Server

| YAML | Flag | Default | Meaning |
|---|---|---|---|
| `server.listen_addr` | `--listen` | `:8080` | Where clients connect |
| `server.ftp_server_addr` | `--ftp` | none, required | The FTP server, `host:port` |
| `server.max_connections` | `--max-conns` | 250 | Tunnel connections at once |
| `server.pool_size` | `--ftp-pool-size` | 100 | FTP sessions at once |
| `server.spare_connections` | `--ftp-spares` | 0 | FTP connections opened in advance, so new sessions start sooner |
| `server.timeout` | `--server-timeout` | 30s | Limit for login and for reaching the FTP server |
| `server.idle_timeout` | `--server-idle-timeout` | 60s | Ends a listing or transfer that stops moving |
| `server.shutdown_timeout` | `--shutdown-timeout` | 10s | On exit, how long to let transfers finish |
| `auth.enabled` | `--auth` | false | Require the tunnel password |
| `auth.password_hash` | `--password-hash` | none | bcrypt hash of that password |
| | `--password` | none | Plain password, hashed at start-up |
| `tls.enabled` | `--tls` | false | Encrypt the tunnel |
| `tls.cert_file` | `--tls-cert` | none | Server certificate |
| `tls.key_file` | `--tls-key` | none | Its private key |

Each FTP session holds one connection, and each listing or transfer adds one
while it runs. Size `max_connections` for both.

Spare connections add to `pool_size` on the FTP server, and are replaced every
30 seconds while unused, which shows in its log. A used connection is never
given to another session.

### Client

| YAML | Flag | Default | Meaning |
|---|---|---|---|
| `client.tunnel_addr` | `--server` | none, required | The Falcon server, `host:port` |
| `client.local_ftp_port` | `--local-port` | 2121 | Port for your FTP program |
| `client.listen_host` | | `127.0.0.1` | Address to listen on |
| `client.password` | `--client-password` | none | Tunnel password |
| `client.timeout` | `--client-timeout` | 30s | Limit for connecting and login |
| `client.idle_timeout` | `--client-idle-timeout` | 60s | Ends a listing or transfer that stops moving |
| `client.keepalive` | `--client-keepalive` | 30s | TCP keepalive interval, `0s` for none |
| `client.heartbeat` | `--client-heartbeat` | 30s | Keeps quiet command connections open and notices dead ones, `0s` for none |
| `client.shutdown_timeout` | `--shutdown-timeout` | 10s | On exit, how long to let transfers finish |
| `client.max_retries` | `--client-retries` | 3 | Attempts to reach the server, in total |
| `client.backoff_initial` | `--client-backoff-initial` | 500ms | Wait after the first failed attempt |
| `client.backoff_max` | `--client-backoff-max` | 5s | Longest wait between attempts |
| `auth.enabled` | `--auth` | false | Send the tunnel password |
| `tls.enabled` | `--tls` | false | Encrypt the tunnel |
| `tls.ca_file`, `tls.server_name`, `tls.cert_fingerprint`, `tls.insecure_skip_verify` | | | See [TLS](../guides/tls.md) |

Setting `client.listen_host` to another address lets other machines use your
tunnel. Their link to the client is not encrypted.

### Logging (both)

| YAML | Flag | Default | Meaning |
|---|---|---|---|
| `log.level` | `--log-level` | `info` | `debug`, `info`, `warn`, `error` |
| `log.format` | `--log-format` | `text` | `text` or `json` |
| `log.file_path` | `--log-file` | none | Also append the log to this file |

Logs always go to standard output.

## Access rules and limits

```yaml
access:
  allow: ["203.0.113.0/24"]     # empty allows everyone
  deny: ["203.0.113.66"]        # checked first
limits:
  connections_per_minute: 0     # per address; each transfer is a connection
  login_failures_per_minute: 10 # per address (server)
  bytes_per_second: 0           # all transfers together (server)
  bytes_per_second_per_transfer: 0
```

`0` means no limit. On the client, `access` and `connections_per_minute` apply to
programs connecting to its local port.

Flags: `--allow-ips`, `--deny-ips` (comma separated), `--conn-limit`,
`--login-limit`, `--bandwidth`, `--transfer-bandwidth`.
