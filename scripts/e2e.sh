#!/usr/bin/env bash
# End-to-end test of the built programs against a real FTP server (pyftpdlib).
# Needs python3 and curl. Uses ports 12121, 18080, 12141 and 19090 on 127.0.0.1.
set -u
cd "$(dirname "$0")/.."
root=$PWD
venv=$root/.e2e/venv
[ -x "$venv/bin/python" ] && "$venv/bin/python" -c 'import pyftpdlib' 2>/dev/null ||
	{ python3 -m venv "$venv" && "$venv/bin/pip" -q install pyftpdlib; } || exit 1

work=$(mktemp -d)
pids=()
finish() {
	kill "${pids[@]}" 2>/dev/null
	wait 2>/dev/null
	# The test files are large; after a failure only the logs are kept.
	if [ "${failed:-1}" = 0 ]; then rm -rf -- "$work"; else
		rm -rf -- "$work"/ftp "$work"/*.bin "$work"/p[0-9]*
	fi
}
trap finish EXIT
cd "$work" || exit 1
mkdir ftp
head -c 50000000 /dev/urandom >ftp/big.bin
head -c 5000000 /dev/urandom >up.bin

failed=0
check() { # name, command...
	local name=$1
	shift
	if "$@"; then echo "ok    $name"; else
		echo "FAIL  $name"
		failed=1
	fi
}
listening() { # port
	for _ in $(seq 100); do
		(exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null && return
		sleep 0.1
	done
	return 1
}

"$venv/bin/python" -I -m pyftpdlib -i 127.0.0.1 -p 12121 -u test -P test -w -d "$work/ftp" >ftpd.log 2>&1 &
pids+=($!)
listening 12121 || { cat ftpd.log; exit 1; }

"$root/bin/tlsgen" --host localhost >/dev/null
hash=$(echo secret | "$root/bin/hashpw" 2>/dev/null)
url=ftp://test:test@127.0.0.1:12141
get() { curl -s -m 60 "$@"; }

start_server() {
	"$root/bin/server" --listen 127.0.0.1:18080 --ftp 127.0.0.1:12121 --auth true --password-hash "$hash" \
		--status-listen 127.0.0.1:19090 --ftp-spares 2 \
		--tls true --tls-cert cert.pem --tls-key key.pem >>server.log 2>&1 &
	server=$!
	pids+=("$server")
	listening 18080
}
start_client() { # password, extra TLS setting
	cat >client.yaml <<EOF
client: {tunnel_addr: "127.0.0.1:18080", local_ftp_port: 12141}
auth: {enabled: true}
tls: {enabled: true, $2}
EOF
	FALCON_PASSWORD=$1 "$root/bin/client" --config client.yaml >>client.log 2>&1 &
	client=$!
	pids+=("$client")
	listening 12141
}
stop_client() {
	kill "$client" 2>/dev/null
	wait "$client" 2>/dev/null
}
trusted='ca_file: cert.pem, server_name: localhost'

start_server || { cat server.log; exit 1; }
start_client secret "$trusted" || { cat client.log; exit 1; }

check "list" eval 'get $url/ | grep -q big.bin'
check "download 50 MB" eval 'get -o down.bin $url/big.bin && cmp -s down.bin ftp/big.bin'
check "upload 5 MB" eval 'get -T up.bin $url/up.bin && sleep 0.5 && cmp -s up.bin ftp/up.bin'
check "PASV download" eval 'get --disable-epsv -o pasv.bin $url/big.bin && cmp -s pasv.bin ftp/big.bin'
check "active mode refused" eval '! get -P - $url/ >/dev/null'
parallel() {
	local jobs=() i
	for i in $(seq 10); do
		get -o "p$i" "$url/big.bin" &
		jobs+=($!)
	done
	for i in "${jobs[@]}"; do wait "$i" || return 1; done
	for i in $(seq 10); do cmp -s "p$i" ftp/big.bin || return 1; done
}
check "10 downloads at once" parallel

check "health check" eval 'get http://127.0.0.1:19090/healthz | grep -q ok'
check "ready check" eval 'get http://127.0.0.1:19090/readyz | grep -q ok'
check "statistics" eval 'get http://127.0.0.1:19090/stats | grep -q "\"bytes_down\": [1-9]"'

rss() { awk '/VmRSS/ {print $2}' "/proc/$1/status"; }
many() {
	local jobs=() i
	for i in $(seq 60); do
		get -o /dev/null "$url/up.bin" &
		jobs+=($!)
	done
	for i in "${jobs[@]}"; do wait "$i" || return 1; done
}
check "60 sessions at once" many
many && many
before_s=$(rss "$server") before_c=$(rss "$client")
for _ in 1 2 3 4 5; do many || failed=1; done
after_s=$(rss "$server") after_c=$(rss "$client")
echo "      memory after 300 more sessions: server $before_s -> $after_s kB, client $before_c -> $after_c kB"
check "memory stays level" test $((after_s - before_s)) -lt 30000 -a $((after_c - before_c)) -lt 30000

get --limit-rate 10M -o slow.bin $url/big.bin &
slow=$!
sleep 1
kill -TERM "$server"
check "transfer finishes while server shuts down" eval 'wait $slow && cmp -s slow.bin ftp/big.bin'
check "server then exits" eval 'timeout 20 tail --pid=$server -f /dev/null'
start_server

get --limit-rate 10M -o slow2.bin $url/big.bin &
slow=$!
sleep 1
kill -TERM "$client"
check "transfer finishes while client shuts down" eval 'wait $slow && cmp -s slow2.bin ftp/big.bin'
check "client then exits" eval 'timeout 20 tail --pid=$client -f /dev/null'

start_client wrong "$trusted"
check "wrong password refused" eval '! get -m 5 $url/ >/dev/null'
stop_client
fingerprint=$(openssl x509 -in cert.pem -outform der | sha256sum | cut -c1-64)
start_client secret "cert_fingerprint: $fingerprint"
check "pinned certificate" eval 'get $url/ >/dev/null'
stop_client
start_client secret 'server_name: localhost'
check "untrusted certificate refused" eval '! get -m 5 $url/ >/dev/null'
stop_client

if [ $failed = 0 ]; then echo "all passed"; else echo "logs are in $work"; fi
exit $failed
