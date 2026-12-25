# Running it

Services, reloading, compression and the audit log.

## Running the server as a service

An example systemd unit, `/etc/systemd/system/falcon.service`, with the
programs and files in `/opt/falcon`. The `falcon` user must be able to read
`server.yaml` and `key.pem`.

```ini
[Unit]
Description=Falcon Tunnel server
After=network-online.target
Wants=network-online.target

[Service]
User=falcon
WorkingDirectory=/opt/falcon
ExecStart=/opt/falcon/server --config server.yaml
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now falcon
journalctl -u falcon -f
```

When stopped, either program takes no new connections and lets running
transfers finish, for up to `shutdown_timeout`. Interrupt it a second time to
quit at once.

## Reloading

`kill -HUP <pid>`, `bin/admin reload` or the dashboard button reads the config
file again. On the server it applies the tunnel password, `access`, `limits`, the
admin password and the log level; on the client, `access`, the connection limit,
the admin password and the log level. Anything else needs a restart. A file with
an error changes nothing. Flags given at start still override the file, and open
connections are not closed.

## Compression

`client.compression` (`--compression`) compresses listings and transfers with
gzip, level 1 (fastest) to 9 (smallest). `0`, the default, is off. See
[performance](../reports/performance.md) for when it helps.

## Audit log

`log.access_file` (`--access-log`) records refused connections, failed logins,
sessions, and on the server the FTP user name, file commands and each transfer's
size, one JSON object a line. It never records passwords. Falcon does not rotate
it; use `logrotate` with `copytruncate`.

```json
{"time":"...","level":"INFO","msg":"command","id":7,"remote":"198.51.100.7:51378","verb":"RETR","argument":"report.pdf"}
```
