# Falcon Tunnel Protocol

## Framing
- Each frame: 1-byte message type + 4-byte big-endian payload length + payload.
- Max payload size: 1 MiB; larger frames are rejected.

## Message Types
- `0` - `MsgAuth`: plaintext password from client to server (protected only by TLS).
- `1` - `MsgAuthResponse`: server reply; `"ok"` on success, otherwise error text.
- `2` - `MsgData`: FTP bytes on a command connection.
- `3` - `MsgClose`: reserved, not sent.
- `4` - `MsgHeartbeat`: see below.
- `5` - `MsgOpen`: what the connection is for. Empty payload: an FTP command connection. A port number as text: the data connection for that passive port, optionally followed by ` z1` to ` z9` to gzip it. Before login, `MsgAuth` is limited to 1 KiB and `MsgOpen` to 64 bytes.

## After `MsgOpen`

A **command connection** stays framed: FTP bytes travel in `MsgData`.

A **data connection** carries raw bytes without framing, so that the end of an
upload can be signalled by closing one direction. With compression, each
direction is one gzip stream, flushed after every write.

## Heartbeat

On a command connection the client sends `MsgHeartbeat` at once and then every
interval, with the interval as text (for example `30s`, at most one hour). The
server replies with an empty `MsgHeartbeat`. Either end that receives no frame
for three intervals closes the connection. With the interval set to 0 the client
sends none and neither end has a limit.

## Passive mode

The server notes the port in each `227` or `229` reply and accepts one data
connection for it, within a minute, to the FTP server's own host only. The
client rewrites the reply to a port it listens on for the FTP program.

## Authentication Handshake
Skipped when authentication is off.

1. Client sends `MsgAuth` with password.
2. Server validates using bcrypt hash from config.
3. Server replies with `MsgAuthResponse` containing `"ok"` or an error string.
4. On non-`"ok"` responses both sides should close the connection.

## Error Handling Guidelines
- Treat `ErrFrameTooLarge` and `ErrIncompleteFrame` as fatal for the connection.
- Set a deadline on the connection while reading and writing frames.

## Compatibility Notes
- There is no version field. Upgrade the client and server together.

See [architecture.md](architecture.md) for how connections are used.
