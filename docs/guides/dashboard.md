# Web dashboard and monitoring

The web page, health checks, statistics and admin commands.

To try the page on your own machine, follow [the local test](../test/local.md).

## Dashboard and admin commands

Both need a password, separate from the tunnel password. Make its hash with
`bin/hashpw`:

```yaml
status:
  listen_addr: "127.0.0.1:9090"
  dashboard: true
  password_hash: "PASTE THE HASH HERE"
```

Open `http://127.0.0.1:9090/` and sign in as `admin`. It shows speeds and open
connections, closes a connection and reloads settings.

![Dashboard](../images/dashboard.png)

With a password set the address must be a loopback one, so that the password
never crosses the network unencrypted. From another machine, use SSH:

```sh
ssh -L 9090:127.0.0.1:9090 user@server
```

The same from a terminal:

```sh
export FALCON_ADMIN_PASSWORD=...
bin/admin list
bin/admin stats
bin/admin kill 42
bin/admin reload
bin/admin -addr 127.0.0.1:9091 list    # another address
```

| Path | Needs password | |
|---|---|---|
| `/healthz`, `/readyz` | no | checks |
| `/status`, `/stats`, `/connections` | if one is set | JSON |
| `/`, with `dashboard: true` | yes | web page |
| `POST /admin/kill/{id}`, `POST /admin/reload` | yes, and an `X-Falcon-Admin` header | actions |

## Health and statistics

Both programs can serve status pages. They are off until you set an address, and
are open to anyone who can reach them unless `status.password_hash` is set, so
keep them on `127.0.0.1`.

| YAML | Flag | Default | Meaning |
|---|---|---|---|
| `status.listen_addr` | `--status-listen` | none | Address of the pages |
| `status.log_interval` | `--stats-interval` | off | Log a summary this often |

```sh
bin/server --config server.yaml --status-listen 127.0.0.1:9090
curl http://127.0.0.1:9090/healthz   # ok: the program is running
curl http://127.0.0.1:9090/readyz    # ok, or 503 if the next hop is unreachable
curl http://127.0.0.1:9090/stats     # JSON
```

`/readyz` connects to the FTP server (on the client: to the Falcon server).

| `/stats` field | Meaning |
|---|---|
| `sessions`, `transfers` | `active`, `total`, `failed`, `average_seconds`. A listing counts as a transfer |
| `bytes_up`, `bytes_down` | Transfer bytes since start; commands are not counted |
| `bytes_up_per_second`, `bytes_down_per_second` | Average over the last 5 seconds |
| `login_failures` | Refused or broken logins |
| `rejected_connections` | Over `max_connections` (server) |
| `dial_failures` | The next hop could not be reached |
| `connections` | Each open one: `id`, `kind`, `remote`, `seconds`, bytes |

Counts start from zero when the program starts. Each session and transfer also
logs its `id`, duration and bytes when it ends.
