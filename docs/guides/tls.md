# TLS

TLS encrypts the link between the Falcon client and server, including the tunnel
password and your FTP password. It is off unless you turn it on.

## Make a self-signed certificate

```sh
bin/tlsgen --host "tunnel.example.com,203.0.113.10" --days 365
```

This writes `cert.pem` and `key.pem`. Name in `--host` every host name and IP
address clients will use. `--cert` and `--key` change the file names.

For a certificate from a public authority, use the full chain as `cert_file`.

## Server

```yaml
tls:
  enabled: true
  cert_file: "cert.pem"
  key_file: "key.pem"
```

Keep `key.pem` on the server, readable only by the user that runs it.

## Client

```yaml
tls:
  enabled: true
  ca_file: "cert.pem"                  # not needed for a public certificate
  server_name: "tunnel.example.com"    # must be a name in the certificate
```

`ca_file` adds to the system's trusted authorities; it does not replace them.

## Pinning

To accept exactly one certificate, give its SHA-256 fingerprint:

```sh
openssl x509 -in cert.pem -outform der | sha256sum
```

```yaml
tls:
  enabled: true
  cert_fingerprint: "PASTE THE 64 HEX DIGITS"
```

Colons are allowed. With a fingerprint set, the host name, the issuer and the
**expiry date** are not checked.

## `insecure_skip_verify`

Accepts any certificate, so someone in the middle can read the traffic. Use it
only for local testing.

## Renewing

Certificates from `tlsgen` expire after `--days`. The server warns at start-up
when its certificate has less than 30 days left. Make a new one, restart the
server, and give clients the new `cert.pem` or fingerprint.
