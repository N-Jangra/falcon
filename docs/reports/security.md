# Security review

Reviewed on 26 December 2026 by testing and reading the code. This is not an
independent penetration test.

## Found and fixed

| Problem | Effect | Fix |
|---|---|---|
| A connection that failed login or sent a bad request was never closed, and no longer counted towards `max_connections` | Anyone able to reach the port could exhaust the server's file handles | Every connection is closed when its handler returns |
| Up to 1 MiB was read from a peer that had not logged in | Memory use by strangers | 1 KiB for the password, 64 bytes for the request that follows |
| `PORT` and `EPRT` were refused by the client only | A modified client could make the FTP server connect to other hosts | The server refuses them too |
| Any logged-in client could claim another session's passive port | Reading or writing someone else's transfer | A port is tied to the address it was announced to |
| No limit on password guesses | Brute force | 10 failures a minute from an address, then it is refused (`login_failures_per_minute`) |

## Tested

Automated, in `internal/tunnel/security_test.go`, `internal/web/web_test.go` and
`internal/guard`:

- Nothing reaches the FTP server without login: data or open requests first,
  empty or oversized passwords, oversized frames, plain FTP.
- Bad ports and compression levels are refused.
- Address lists, rate limits and password changes on reload.
- TLS 1.1 and plain text are refused by a TLS server.
- The audit log has user and file names, never the FTP password, and only its
  owner can read it.
- Admin pages need the password and a header that other web sites cannot send;
  guessing is throttled; a content security policy is set.

Between two machines: 100 malformed connections were all closed and left no file
handles open; a correct password was refused while the address was blocked.

## Remaining risks

- The link between the Falcon server and the FTP server is not encrypted.
- One tunnel password is shared by all clients. Clients behind the same NAT
  address share the rate limits, and could claim each other's passive ports.
- One wrong-password client blocks every other client at its address for a
  minute.
- `max_connections` can be filled by connections that have not logged in yet,
  each for up to `server.timeout`. Use `access.allow` or a firewall.
- After a password passes, a keyed hash of it stays in memory so that bcrypt is
  not repeated for every transfer.
- Compressing data inside TLS can leak something about its content through its
  size, if an attacker can put chosen data into the same transfer. Compression
  is off by default.
