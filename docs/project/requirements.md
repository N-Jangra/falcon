# Requirements

## Goal

Let an FTP program use a remote FTP server through an authenticated, encrypted
connection, without changing the FTP server.

## Users

- **Operations**: offers an internal FTP server to remote users.
- **Developers**: test transfers against a staging FTP server.
- **Scheduled jobs**: move files and need clear logs and predictable retries.

## Built

- Passive-mode FTP: commands, listings, downloads and uploads.
- Tunnel password, stored as a bcrypt hash.
- Optional TLS, with self-signed certificates and pinning.
- YAML configuration with command-line overrides.
- Text or JSON logs, to the console and optionally a file.
- Connection and session limits, idle timeouts, connect retries, heartbeat.
- At least 50 sessions transferring at once, checked by a load and leak test.
- Health checks, statistics, a dashboard and admin commands.
- Address lists, rate and bandwidth limits, compression, audit log, reload.
- Waiting for transfers to finish on shutdown.

## Not built yet

- Per-user accounts.
- Release builds, containers and CI.

The detailed plan is in [sprints.md](sprints.md).

## Out of scope

- Being an FTP server.
- Active-mode FTP, FTPS from the FTP program, and SFTP.
- Managing several tenants, or storing long-term statistics.
