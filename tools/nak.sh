#!/usr/bin/env bash
# nak.sh: bean's delivery client against this host, on loopback.
#
# It takes the functions of the client from bean's examples/delivery/run.sh
# as they are, and runs them against the program with made-up keys and
# random bytes. Nothing leaves 127.0.0.1.
#
#   tools/nak.sh            (bean beside this repository)
#   BEAN_RUN=<path to run.sh> tools/nak.sh
#
# Needs: nak, curl, Go, Python 3. It exits 1 if a check fails.
set -u
HERE=$(cd "$(dirname "$0")/.." && pwd)
RUN=${BEAN_RUN:-$HERE/../bean/examples/delivery/run.sh}
[ -f "$RUN" ] || { echo "nak.sh: set BEAN_RUN to bean's examples/delivery/run.sh"; exit 2; }
for tool in nak curl go python3; do command -v "$tool" >/dev/null || { echo "nak.sh: needs $tool"; exit 2; }; done

# The secret file and the state folder are for their owner only.
umask 077
T=$(mktemp -d)
HOSTPID=
cleanup() { [ -n "$HOSTPID" ] && kill "$HOSTPID" 2>/dev/null; rm -rf "$T"; }
trap cleanup EXIT

# fn <name>: the text of one function of run.sh, from its first line to
# the line that closes it.
fn() { awk -v n="$1" '
  !on && index($0, n "() {") == 1 { on = 1; print; if ($0 ~ /}$/) exit; next }
  on { print; if ($0 ~ /^}$/) exit }
' "$RUN"; }
for f in web last status new_key secret pub jitter sha size allowed seal_for wrap_seal wrap_to take_back undo_command undo send; do
  body=$(fn "$f")
  [ -n "$body" ] || { echo "nak.sh: run.sh has no function $f"; exit 2; }
  eval "$body"
done
PY=python3 KIND=29945 MAX=67108864 EXPIRY=3600

pass=0 fail=0
ok() { echo "ok:   $*"; pass=$((pass + 1)); }
bad() { echo "FAIL: $*"; fail=$((fail + 1)); }

# The program, on a free port, with a new secret: the command of the
# operator's README.
go build -o "$T/host" "$HERE" || exit 1
PORT=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
python3 -c 'import base64, secrets; print(base64.b32encode(secrets.token_bytes(20)).decode().lower()[:26])' >"$T/secret"
SEC=$(cat "$T/secret")
mkdir -p "$T/state"
"$T/host" -listen "127.0.0.1:$PORT" -public "ws://127.0.0.1:$PORT" -secret-file "$T/secret" -state "$T/state" 2>"$T/host.log" &
HOSTPID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do [ "$(status "http://127.0.0.1:$PORT/")" = 403 ] && break; sleep 0.2; done
[ "$(status "http://127.0.0.1:$PORT/")" = 403 ] || { echo "nak.sh: the program did not start:"; cat "$T/host.log"; exit 1; }
RELAY=ws://127.0.0.1:$PORT/$SEC HOST=http://127.0.0.1:$PORT/$SEC
OLD=bcdefghijklmnopqrstuvwxyz2
OLDRELAY=ws://127.0.0.1:$PORT/$OLD OLDHOST=http://127.0.0.1:$PORT/$OLD
REAL=1 REAL_RELAY=$RELAY REAL_HOST=$HOST
echo "nak $(nak --version </dev/null 2>/dev/null), run.sh at $RUN"
[ "$(status "http://127.0.0.1:$PORT/")" = 403 ] && ok "the health check: / answers 403" || bad "/ does not answer 403"

S=$T/sender R=$T/reader
mkdir -p "$S" "$R"
new_key >"$S/delivery.key" && new_key >"$R/delivery.key" || { echo "nak made no key"; exit 1; }
READER=$(pub "$(secret "$R/delivery.key")")
# A made-up package: the first two lines of an age file sealed to an
# address, then random bytes.
{ printf 'age-encryption.org/v1\n-> X25519 %s\n' "$(head -c 32 /dev/urandom | base64 | tr -d '=+/')"; head -c 4000 /dev/urandom; } >"$T/package"
SHARE=sha256:$(python3 -c 'import secrets; print(secrets.token_hex(32))')
H=$(sha "$T/package")

echo
echo "1. send: upload, read back, wrap, publish, as run.sh does it."
send "$S" "$RELAY" "$HOST" "$READER" "$T/package" "$SHARE" >"$T/send.txt"; rc=$?
sed 's/^/   | /' "$T/send.txt"
[ "$rc" = 0 ] && grep -q '^sent: ' "$T/send.txt" && ok "send uploaded, read back and published" || bad "send did not send"
[ "$(status "$HOST/$H")" = 200 ] && ok "the host serves the package under its hash" || bad "the host does not serve the package"

echo
echo "2. The size of a wrap as run.sh builds it."
WRAP=$(wc -c <"$S/wrap.json" | tr -d ' ')
MSG=$((WRAP + 10))
echo "   the wrap is $WRAP bytes, and its EVENT message about $MSG. The read limit is 16384."
[ $((4 * MSG)) -le 16384 ] && ok "the read limit is at least four times a message" || bad "the read limit is less than four times a message"
WRAP_ID=$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["id"])' "$S/wrap.json")

echo
echo "3. The reader asks, with the command of receive. The challenge comes at connect."
KEY=$(secret "$R/delivery.key")
NOSTR_SECRET_KEY=$KEY nak req --auth -k 1059 -p "$READER" -l 1000 "$RELAY" </dev/null 2>"$R/req.err" | head -c 16777216 >"$R/wraps"
sed 's/^/   | /' "$R/req.err"
grep -qF "\"id\":\"$WRAP_ID\"" "$R/wraps" && ok "the reader got the wrap" || bad "the reader did not get the wrap"
grep -q 'authenticating' "$R/req.err" && ! grep -q 'CLOSED\|auth failed' "$R/req.err" && ok "nak signed in with the challenge and was not refused" || bad "nak did not sign in"

echo
echo "4. A third key asks by the reader's p, with the command of the probe."
THIRD=$(new_key)
NOSTR_SECRET_KEY=$THIRD nak req --auth -k 1059 -p "$READER" "$RELAY" </dev/null 2>"$T/third.err" >"$T/third.jsonl"; rc=$?
sed 's/^/   | /' "$T/third.err"
[ ! -s "$T/third.jsonl" ] && grep -q 'CLOSED: restricted' "$T/third.err" && ok "the third key got CLOSED: restricted and no wrap (nak exit $rc)" || bad "the third key was not refused"
echo "   run.sh's probe reads this as: the relay refused a third key."
echo "   receive reads CLOSED as: the relay refused. It shows: $(last "$T/third.err")"

echo
echo "5. Another key deletes, with the command of the probe."
K2=$(new_key)
NOSTR_SECRET_KEY=$K2 nak blossom --server "$HOST" delete "$H" </dev/null >"$T/del.out" 2>&1
sed 's/^/   | /' "$T/del.out"
[ "$(status "$HOST/$H")" = 200 ] && ok "another key could not delete: the host serves it" || bad "another key deleted the blob"

echo
echo "6. take_back reads each 403 as not taken back."
K=$(awk -v h="$H" '$1 == h { print $3 }' "$S/uploads" | head -1)
echo "$H $OLDHOST $K" >>"$S/uploads"
take_back "$S" "$H" "$OLDHOST" >"$T/tb1.txt"; rc=$?
sed 's/^/   | /' "$T/tb1.txt"
[ "$rc" != 0 ] && grep -q '^NOT taken back: .* answers 403 ' "$T/tb1.txt" && ok "an old address: the gate's 403 reads as NOT taken back" || bad "the gate's 403 did not read as NOT taken back"
echo "$H $HOST $K2" >>"$S/uploads"
take_back "$S" "$H" "$HOST" "$K2" >"$T/tb2.txt"; rc=$?
sed 's/^/   | /' "$T/tb2.txt"
[ "$rc" != 0 ] && grep -q '^NOT taken back: .* answers 200 ' "$T/tb2.txt" && ok "a key with no upload: the delete's 403 reads as NOT taken back" || bad "the delete's 403 did not read as NOT taken back"
take_back "$S" "$H" "$HOST" "$K" >"$T/tb3.txt"; rc=$?
sed 's/^/   | /' "$T/tb3.txt"
[ "$rc" = 0 ] && grep -q '^taken back: .* answers 404 ' "$T/tb3.txt" && ok "the uploader's key takes it back: 404" || bad "the uploader's key did not take it back"

echo
echo "7. A reader with an old address."
NOSTR_SECRET_KEY=$KEY nak req --auth -k 1059 -p "$READER" -l 1000 "$OLDRELAY" </dev/null 2>"$T/old.err" >"$T/old.jsonl"; rc=$?
sed 's/^/   | /' "$T/old.err"
[ "$rc" != 0 ] && grep -q '403' "$T/old.err" && ok "nak says 403 and fails (exit $rc): receive says that the relay did not answer" || bad "an old address did not fail"

echo
echo "8. send with an expiration 7 days ahead, rounded up to the hour."
EXPIRY=604800
head -c 2000 /dev/urandom >>"$T/package"
H2=$(sha "$T/package")
send "$S" "$RELAY" "$HOST" "$READER" "$T/package" "$SHARE" >"$T/send2.txt"; rc=$?
sed 's/^/   | /' "$T/send2.txt"
[ "$rc" = 0 ] && ok "the relay took a wrap that expires in 7 days and up to an hour" || bad "the relay refused a wrap of 7 days"
take_back "$S" "$H2" "$HOST" >/dev/null && ok "and the package was taken back" || bad "the second package was not taken back"

echo
echo "9. The log of the program."
kill "$HOSTPID"; wait "$HOSTPID" 2>/dev/null; HOSTPID=
sed 's/^/   | /' "$T/host.log"
leak=0
for v in "$SEC" "$H" "$H2" "$READER" "$WRAP_ID" 127.0.0.1; do grep -qF "$v" "$T/host.log" && leak=1; done
[ "$leak" = 0 ] && ok "the log holds no secret, hash, key or address" || bad "the log holds a value"

echo
echo "nak.sh: $pass passed, $fail failed"
[ "$fail" = 0 ]
