# Test with a VPS

The same as [with a VM](vm.md), but over the internet. That changes three things:
strangers can reach the port, so the passwords and firewall matter; the link is
slower; and the server should keep running after you log out.

> These steps have not been run on a real VPS. The commands for the programs are
> the ones used on a VM; the firewall and service parts are untested.

## Before you start

- A VPS with a public address, running Ubuntu or Debian, with SSH.
- Its address or domain name. In each terminal on your computer:

```sh
VPS=203.0.113.10          # or tunnel.example.com
```

- Two new passwords, one for the tunnel and one for the web page. Do not use the
  examples from the other guides. `openssl rand -base64 18` makes one.

## 1. Your computer: build, certificate, copy

From the project folder:

```sh
CGO_ENABLED=0 go build -o bin/ ./cmd/...        # ARM VPS: add GOARCH=arm64
mkdir -p ~/falcon-vps
bin/tlsgen --host $VPS --cert ~/falcon-vps/cert.pem --key ~/falcon-vps/key.pem
ssh root@$VPS mkdir -p /opt/falcon/files
scp bin/server bin/hashpw bin/admin ~/falcon-vps/cert.pem ~/falcon-vps/key.pem root@$VPS:/opt/falcon/
```

## 2. VPS: settings

```sh
ssh root@203.0.113.10                 # your VPS
cd /opt/falcon
./hashpw                              # type the tunnel password; copy the line
./hashpw                              # type the web page password; copy the line
nano server.yaml
```

```yaml
server:
  listen_addr: "0.0.0.0:18080"
  ftp_server_addr: "127.0.0.1:12121"
auth:
  enabled: true
  password_hash: "FIRST HASH"
tls:
  enabled: true
  cert_file: "cert.pem"
  key_file: "key.pem"
status:
  listen_addr: "127.0.0.1:9090"
  dashboard: true
  password_hash: "SECOND HASH"
log:
  access_file: "audit.log"
access:
  allow: []          # best: your own public address, e.g. ["198.51.100.7/32"]
```

`hashpw` shows what you type. To find your public address, run
`curl https://ifconfig.me` on your computer.

```sh
useradd --system --no-create-home falcon
chown -R falcon: /opt/falcon
chmod 600 key.pem server.yaml
```

## 3. VPS: firewall

Open only SSH and the Falcon port. **Allow SSH first**, or you lock yourself out.

```sh
ufw allow OpenSSH
ufw allow 18080/tcp
ufw enable
ufw status
```

Many providers have a second firewall in their control panel. Open TCP 18080
there too. Do not open 12121 or 9090.

## 4. VPS: a test FTP server

```sh
apt install -y python3-pyftpdlib
echo "hello from the VPS" > /opt/falcon/files/hello.txt
systemd-run --unit=ftp-test --uid=falcon python3 -m pyftpdlib -i 127.0.0.1 -p 12121 -u test -P test -w -d /opt/falcon/files
```

It listens on `127.0.0.1` only. `systemctl stop ftp-test` removes it.

To use a real FTP server instead, install one (for example `apt install vsftpd`),
set `ftp_server_addr` to `127.0.0.1:21`, and log in with a system account.
`vsftpd` allows no uploads until `write_enable=YES` is set in `/etc/vsftpd.conf`.
Its ports stay closed in the firewall, as only Falcon connects to it.

## 5. VPS: the Falcon server as a service

```sh
cat > /etc/systemd/system/falcon.service <<'EOF'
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
EOF
systemctl daemon-reload
systemctl enable --now falcon
journalctl -u falcon -n 20
```

## 6. Your computer: client and web page

Terminal 1:

```sh
VPS=203.0.113.10
cd ~/falcon-vps
cat > client.yaml <<EOF
client: {tunnel_addr: "$VPS:18080", local_ftp_port: 2121}
auth: {enabled: true}
tls: {enabled: true, ca_file: "cert.pem"}
EOF
read -rs FALCON_PASSWORD && export FALCON_PASSWORD     # type the tunnel password
/path/to/falcon/bin/client --config client.yaml
```

Terminal 2, then open <http://127.0.0.1:9090/> and sign in as `admin`:

```sh
ssh -N -L 9090:127.0.0.1:9090 root@203.0.113.10
```

## 7. Check it

| Test | Command (on your computer) | Expected |
|---|---|---|
| Port is open | `nc -vz $VPS 18080` | succeeded |
| Others are closed | `nc -vz -w 5 $VPS 9090` | refused or timed out |
| Certificate | `openssl s_client -connect $VPS:18080 -CAfile ~/falcon-vps/cert.pem </dev/null 2>/dev/null \| grep "Verify return"` | `0 (ok)` |
| Download | `curl ftp://test:test@127.0.0.1:2121/hello.txt` | the greeting |
| Upload and back | as in [the VM guide](vm.md#6-your-computer-terminal-3-check-it) | `same` |
| Speed | upload and download a 100 MB file; compare with `scp` of the same file | close to `scp` |
| Compression | add `--compression 6` to the client, send a large text file | faster on a slow link |
| Bad network | switch your computer to another network during a session | the session ends within 90 s; a new one works |

## If it does not work

| Problem | Look at |
|---|---|
| `421` | the client's log line says why |
| `connection refused` or a timeout | `systemctl status falcon`, `ufw status`, the provider's firewall |
| `certificate is valid for X, not Y` | make the certificate again with the address you connect to |
| Listing hangs | `journalctl -u falcon`: can it reach the FTP server's passive ports? |
| Blocked after wrong passwords | wait a minute |

## Remove everything (VPS)

```sh
systemctl disable --now falcon
systemctl stop ftp-test
rm /etc/systemd/system/falcon.service && systemctl daemon-reload
rm -r /opt/falcon
userdel falcon
ufw delete allow 18080/tcp
```
