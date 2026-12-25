# Test with a virtual machine

The VM is the server side: it runs the Falcon server and an FTP server. Your
computer runs the Falcon client.

```
your computer                         the VM
FTP program ► client :2121 ══ TLS ══► server :18080 ► FTP server :12121
```

## Before you start

- A Linux VM with SSH. The commands assume Ubuntu or Debian and a `root` login;
  with another user, add `sudo` to `apt` and use that user's home folder.
- The VM's address must be reachable from your computer. Use a **bridged**
  network, not NAT. Inside the VM, `ip -4 addr` shows the address.

Every block below that runs on **your computer** uses `$VM`. Set it in each new
terminal, with your VM's address:

```sh
VM=192.168.1.50
ping -c 1 $VM
```

## 1. Your computer: build and copy

From the project folder:

```sh
CGO_ENABLED=0 go build -o bin/ ./cmd/...
mkdir -p ~/falcon-test
bin/tlsgen --host $VM --cert ~/falcon-test/cert.pem --key ~/falcon-test/key.pem
ssh root@$VM mkdir -p falcon-test/files
scp bin/server bin/hashpw bin/admin ~/falcon-test/cert.pem ~/falcon-test/key.pem root@$VM:falcon-test/
```

`CGO_ENABLED=0` makes programs that run on any Linux, so the VM does not need Go.
For an ARM machine add `GOARCH=arm64`. If the VM's address changes, make the
certificate again.

## 2. VM, terminal 1: a test FTP server

```sh
ssh root@192.168.1.50        # your VM's address
apt install -y python3-pyftpdlib
cd ~/falcon-test
echo "hello from the VM" > files/hello.txt
python3 -m pyftpdlib -i 127.0.0.1 -p 12121 -u test -P test -w -d ~/falcon-test/files
```

It listens on `127.0.0.1`, so only the VM itself can reach it.

## 3. VM, terminal 2: the Falcon server

```sh
ssh root@192.168.1.50
cd ~/falcon-test
./server --listen 0.0.0.0:18080 --ftp 127.0.0.1:12121 \
  --auth true --password tunnel123 \
  --tls true --tls-cert cert.pem --tls-key key.pem \
  --status-listen 127.0.0.1:9090 --dashboard true \
  --admin-password-hash "$(echo admin123 | ./hashpw 2>/dev/null)"
```

You should see `listening on [::]:18080`. If the VM has a firewall turned on,
allow the port: `ufw allow 18080/tcp`.

## 4. Your computer, terminal 1: the Falcon client

```sh
VM=192.168.1.50
cd ~/falcon-test
cat > client.yaml <<EOF
client: {tunnel_addr: "$VM:18080", local_ftp_port: 2121}
auth: {enabled: true}
tls: {enabled: true, ca_file: "cert.pem"}
EOF
FALCON_PASSWORD=tunnel123 /path/to/falcon/bin/client --config client.yaml
```

Replace `/path/to/falcon` with the project folder.

## 5. Your computer, terminal 2: the web page

```sh
VM=192.168.1.50
ssh -N -L 9090:127.0.0.1:9090 root@$VM
```

It prints nothing while it works. Open <http://127.0.0.1:9090/> and sign in as
`admin` / `admin123`.

## 6. Your computer, terminal 3: check it

```sh
curl ftp://test:test@127.0.0.1:2121/hello.txt      # hello from the VM
head -c 100000000 /dev/urandom > ~/falcon-test/big.bin
curl -T ~/falcon-test/big.bin ftp://test:test@127.0.0.1:2121/big.bin
curl -o ~/falcon-test/back.bin ftp://test:test@127.0.0.1:2121/big.bin
cmp ~/falcon-test/big.bin ~/falcon-test/back.bin && echo same
```

In FileZilla: host `127.0.0.1`, port `2121`, user and password `test`,
"Only use plain FTP", transfer mode "Passive".

## More things to try

| Test | How | Expected |
|---|---|---|
| Many at once | `for i in $(seq 20); do curl -s -o /dev/null -w "%{http_code} " ftp://test:test@127.0.0.1:2121/big.bin & done; wait; echo` | twenty times `226` |
| Wrong password | restart the client with `FALCON_PASSWORD=wrong` | `421`; `curl` reports a timeout |
| Server stops | Ctrl-C the server, then start it again | transfers fail while it is down, then work without restarting the client |
| Quiet session | log in with FileZilla, wait two minutes, refresh | still connected |
| Encrypted | on the VM: `tcpdump -A -i any port 18080` | no readable `USER` or file names |
| Speed limit | add `--bandwidth 2000000` to the server | about 2 MB/s |

## Clean up

Stop everything with Ctrl-C. Then, on your computer:

```sh
ssh root@$VM rm -r falcon-test
rm -r ~/falcon-test
```
