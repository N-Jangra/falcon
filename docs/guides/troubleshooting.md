# Troubleshooting

What goes wrong, and what Falcon does not do.

## Problems

Look at the client log first, then the server log.

| What you see | Cause and fix |
|---|---|
| `421 The tunnel is not available` in the FTP program (`curl` reports a timeout) | The client could not set up the tunnel. The next rows say why |
| Client: `authentication failed` | Wrong tunnel password, or the server's hash is for a different one |
| Client: `certificate signed by unknown authority` | `ca_file` is not the server's current `cert.pem` |
| Client: `certificate is valid for X, not Y` | `server_name` must be a name given to `tlsgen --host` |
| Client: `connection refused` | The server is not running, or the address or port is wrong |
| Server: `remote error: tls: bad certificate` | The client rejected the server's certificate; see the client log |
| Server: `expected an open message` | The client has `auth.enabled: true` and the server does not |
| `421 The FTP server is not available`; server: `dial ftp server` | `ftp_server_addr` is wrong, or the FTP server is down |
| Server: `max connections reached` | Raise `server.max_connections` |
| `502 Use passive mode` | Turn on passive mode in your FTP program |
| `502 Use plain FTP` | Turn off FTPS in your FTP program |
| A listing or transfer hangs or fails | The Falcon server cannot reach the FTP server's passive ports |

## Limits

- Passive mode only. `PORT` and `EPRT` are refused.
- No FTPS from the FTP program, and no SFTP.
- The Falcon server refuses `PORT` and `EPRT` as well as the client.
- The FTP server must take data connections on the same host as `ftp_server_addr`.
- One tunnel password, shared by all clients.
- One FTP server for each Falcon server.
