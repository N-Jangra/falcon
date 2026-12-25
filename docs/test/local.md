# Test on one machine

Everything runs on your computer, without TLS. You need Go 1.24 or later,
Python 3 and `curl`, and four terminals. Start every terminal in the project
folder.

## 1. Build

```sh
make build
python3 -m venv .e2e/venv && .e2e/venv/bin/pip install pyftpdlib
mkdir -p ~/falcon-test/files
echo "hello through the tunnel" > ~/falcon-test/files/hello.txt
```

## 2. Terminal 1: a test FTP server

```sh
.e2e/venv/bin/python -m pyftpdlib -i 127.0.0.1 -p 12121 -u test -P test -w -d ~/falcon-test/files
```

## 3. Terminal 2: the Falcon server

```sh
bin/server --listen 127.0.0.1:18080 --ftp 127.0.0.1:12121 \
  --auth true --password tunnel123 \
  --status-listen 127.0.0.1:9090 --dashboard true \
  --admin-password-hash "$(echo admin123 | bin/hashpw 2>/dev/null)"
```

## 4. Terminal 3: the Falcon client

```sh
FALCON_PASSWORD=tunnel123 bin/client --server 127.0.0.1:18080 --auth true
```

## 5. Terminal 4: check it

| Run | You should see |
|---|---|
| `curl ftp://test:test@127.0.0.1:2121/` | a list with `hello.txt` |
| `curl ftp://test:test@127.0.0.1:2121/hello.txt` | `hello through the tunnel` |
| `curl -T readme.md ftp://test:test@127.0.0.1:2121/readme.md` | a progress bar, or nothing |
| `cmp readme.md ~/falcon-test/files/readme.md && echo same` | `same` |

Open <http://127.0.0.1:9090/> and sign in as `admin` / `admin123`. To have
something to watch, download a large file slowly:

```sh
head -c 100000000 /dev/urandom > ~/falcon-test/files/big.bin
curl --limit-rate 2M -o /dev/null ftp://test:test@127.0.0.1:2121/big.bin
```

While it runs, the page shows one session and one transfer. Press **Close** next
to the transfer and `curl` stops with an error.

## Stop

Press Ctrl-C in terminals 1 to 3. To remove the test files:

```sh
rm -r ~/falcon-test
```
