#!/usr/bin/env bash
# release.sh <commit>: put one commit of this repository live on a server,
# in the pattern of AION's stele.
#
# A release is a read-only folder on the server:
#   $COURIER_BASE/releases/<commit>/bean-courier   the program that Nix
#       builds from that commit
# The drop-in 20-release.conf names the release that is live.
#
# This script: 0. builds the commit with Nix, here, 1. stages the folder,
# 2. checks the staged program against the build, 3. switches the drop-in,
# restarts the service and checks the loopback, 4. checks the public
# address, if one is given. It stops at the first failure. Steps 0 to 2
# change nothing that is live. To go back, run it with the commit of the
# release before.
#
# It runs on a machine with Nix and this repository. The server needs
# sudo for the operator, systemd, curl and sha256sum. Settings:
#   COURIER_HOST      the server, as ssh names it, or "local" (needed)
#   COURIER_KEY       an ssh key for it (optional)
#   COURIER_HTTPS     the public address, https://<name>, for step 4 (optional)
#   COURIER_UNIT      the unit (default bean-courier)
#   COURIER_BASE      the folder of releases (default /srv/bean-courier)
#   COURIER_UNITDIR   where the drop-ins are (default /etc/systemd/system)
set -euo pipefail

[ $# = 1 ] || { echo "usage: release.sh <commit>"; exit 2; }
repo=$(cd "$(dirname "$0")/.." && pwd)
commit=$(git -C "$repo" rev-parse --verify "$1^{commit}")
host=${COURIER_HOST:?set COURIER_HOST to the server, as ssh names it}
unit=${COURIER_UNIT:-bean-courier}
base=${COURIER_BASE:-/srv/bean-courier}
dropin=${COURIER_UNITDIR:-/etc/systemd/system}/$unit.service.d/20-release.conf
rel=$base/releases/$commit
run() {
  if [ "$host" = local ]; then bash -c "$1"; else ssh -o BatchMode=yes -o ConnectTimeout=10 ${COURIER_KEY:+-i "$COURIER_KEY"} "$host" "$1"; fi
}

# 0. Build. The hash of this build goes into the public statement.
out=$(nix build --no-link --print-out-paths "git+file://$repo?rev=$commit")
bin=$out/bin/bean-courier
want=$(sha256sum "$bin" | cut -d' ' -f1)
echo "0. built $commit: $bin"
echo "   SHA-256 $want"

live=$(run "sed -n 's#^BindReadOnlyPaths=$base/releases/##p' $dropin 2>/dev/null" || true)
echo "live release:  ${live:-none}"
echo "new release:   $commit"
[ "$live" != "$commit" ] || { echo "that commit is live already"; exit 0; }

# 1. Stage, unless the folder is there from an earlier release.
if run "test -e $rel"; then
  echo "1. the folder is there: $rel"
else
  t=$(run "mktemp")
  run "cat > $t" < "$bin"
  run "set -eu; sudo -n mkdir -p $base/operator $rel; sudo -n install -m 0555 -o root -g root $t $rel/bean-courier; rm -f $t; sudo -n chown root:root $rel; sudo -n chmod 0555 $rel"
  echo "1. staged $rel"
fi

# 2. The staged program is the build.
got=$(run "sha256sum $rel/bean-courier" | cut -d' ' -f1 || true)
[ "$got" = "$want" ] || { echo "2. the staged program is not the build: nothing was switched"; exit 1; }
echo "2. the staged program is the build"

# 3. Switch. The old drop-in is kept beside the operator's records.
run "set -eu; sudo -n mkdir -p $(dirname "$dropin")
[ ! -e $dropin ] || sudo -n cp $dropin $base/operator/20-release.conf.before-$commit
printf '%s\n' '[Service]' 'ExecStart=' 'ExecStart=$rel/bean-courier -listen \${COURIER_LISTEN} -public \${COURIER_PUBLIC} -secret-file %d/secret -state %S/$unit' 'BindReadOnlyPaths=$rel' | sudo -n tee $dropin >/dev/null
sudo -n systemctl daemon-reload
sudo -n systemctl restart $unit"
listen=$(run "systemctl show -p Environment --value $unit" | tr ' ' '\n' | sed -n 's/^COURIER_LISTEN=//p' || true)
[ -n "$listen" ] || { echo "3. the unit has no COURIER_LISTEN: write 10-site.conf, then run this again"; exit 1; }
code=$(run "curl -s --retry 10 --retry-connrefused --retry-delay 1 -o /dev/null -w '%{http_code}' http://$listen/" || true)
[ "$code" = 403 ] || { echo "3. the loopback answers ${code:-nothing}, not 403. See journalctl -u $unit, or run this script with ${live:-the release before} to go back"; exit 1; }
echo "3. switched: the loopback answers 403"

# 4. The public address, through the end of TLS.
[ -n "${COURIER_HTTPS:-}" ] || { echo "4. no COURIER_HTTPS: the public address was not checked"; exit 0; }
for _ in $(seq 1 20); do
  [ "$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' "$COURIER_HTTPS/")" = 403 ] && { echo "4. $COURIER_HTTPS/ answers 403"; exit 0; }
  sleep 3
done
echo "4. the public address does not answer 403: check the tunnel, or run this script with ${live:-the release before} to go back"
exit 1
