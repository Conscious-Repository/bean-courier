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
# release before. A commit that is live already is checked again, and not
# switched.
#
# Here: Nix with flakes, a build for the server's system, sha256sum, ssh.
# On the server: sudo with no password, systemd, curl, sha256sum, ss, and
# the unit with its 10-site.conf. Settings:
#   COURIER_HOST      the server, as ssh names it, or "local" (needed)
#   COURIER_KEY       an ssh key for it (optional)
#   COURIER_HTTPS     the public address, https://<name>, for step 4 (optional)
#   COURIER_SYSTEM    the server's system (default x86_64-linux)
#   COURIER_UNIT      the unit (default bean-courier)
#   COURIER_BASE      the folder of releases (default /srv/bean-courier)
#   COURIER_UNITDIR   where the drop-ins are (default /etc/systemd/system)
set -euo pipefail

[ $# = 1 ] || { echo "usage: release.sh <commit>"; exit 2; }
repo=$(cd "$(dirname "$0")/.." && pwd)
commit=$(git -C "$repo" rev-parse --verify "$1^{commit}")
host=${COURIER_HOST:?set COURIER_HOST to the server, as ssh names it}
system=${COURIER_SYSTEM:-x86_64-linux}
unit=${COURIER_UNIT:-bean-courier}
base=${COURIER_BASE:-/srv/bean-courier}
dropin=${COURIER_UNITDIR:-/etc/systemd/system}/$unit.service.d/20-release.conf
rel=$base/releases/$commit
run() {
  if [ "$host" = local ]; then bash -c "$1"; else ssh -o BatchMode=yes -o ConnectTimeout=10 ${COURIER_KEY:+-i "$COURIER_KEY"} "$host" "$1"; fi
}
stop() { echo "$*"; exit 1; }

for tool in nix sha256sum git; do command -v "$tool" >/dev/null || stop "release.sh needs $tool here"; done
run "sudo -n true" 2>/dev/null || stop "release.sh needs sudo with no password on $host"
run "command -v curl sha256sum systemctl ss >/dev/null" || stop "release.sh needs curl, sha256sum, systemctl and ss on $host"
listen=$(run "systemctl show -p Environment --value $unit" 2>/dev/null | tr ' ' '\n' | sed -n 's/^COURIER_LISTEN=//p' || true)
[[ $listen =~ ^[0-9.]+:[0-9]+$|^\[[0-9a-f:]+\]:[0-9]+$ ]] || stop "the unit $unit has no COURIER_LISTEN of host and port: write 10-site.conf first"

# 0. Build for the server's system. The hash goes into the public statement.
out=$(nix build --no-link --print-out-paths "git+file://$repo?rev=$commit#packages.$system.default") || stop "0. Nix did not build $commit for $system. A Mac needs a Linux builder for that"
bin=$out/bin/bean-courier
want=$(sha256sum "$bin" | cut -d' ' -f1)
echo "0. built $commit for $system: $bin"
echo "   SHA-256 $want"

live=$(run "sed -n 's#^BindReadOnlyPaths=$base/releases/##p' $dropin 2>/dev/null" || true)
echo "live release:  ${live:-none}"
echo "new release:   $commit"
back=${live:+run this script with $live to go back}
back=${back:-no release was live before}
[ "$live" != "$commit" ] || back="restart it, or release another commit"

# 1. Stage into a folder of its own, and move it into place last. So a
# folder under its name is whole, or was put there by hand.
if run "test -e $rel"; then
  echo "1. the folder is there: $rel"
else
  t=$(run "mktemp")
  run "cat > $t" < "$bin" || { run "rm -f $t"; stop "1. the program did not reach $host"; }
  run "set -eu; trap 'rm -f $t' EXIT; p=$rel.part; sudo -n rm -rf \$p; sudo -n mkdir -p $base/operator \$p; sudo -n install -m 0555 -o root -g root $t \$p/bean-courier; sudo -n chmod 0555 \$p; sudo -n mv -T \$p $rel" || stop "1. the stage failed: nothing was switched"
  echo "1. staged $rel"
fi

# 2. The staged program is the build, in folders that only root can change.
perms=$(run "stat -c '%U:%G %A' $base $base/releases $rel $rel/bean-courier 2>/dev/null; ls -A $rel | wc -l" || true)
want_perms=$(printf '%s\n' 'root:root d????-??-?' 'root:root d????-??-?' 'root:root dr-xr-xr-x' 'root:root -r-xr-xr-x' 1)
[[ $perms == $want_perms ]] || stop "2. $base, its releases or $rel is not root's alone and read-only: nothing was switched. Remove $rel by hand, then run this again"
got=$(run "sha256sum $rel/bean-courier 2>/dev/null" | cut -d' ' -f1 || true)
[ "$got" = "$want" ] || stop "2. $rel does not hold the build: nothing was switched. Remove that folder by hand, then run this again"
echo "2. the staged program is the build"

# 3. Switch, unless it is live. The old drop-in is kept beside the
# operator's records.
if [ "$live" = "$commit" ]; then
  echo "3. that commit is live already: it is checked again"
else
  run "set -eu; sudo -n mkdir -p $(dirname "$dropin")
[ ! -e $dropin ] || sudo -n cp $dropin $base/operator/20-release.conf.before-$commit
printf '%s\n' '[Service]' 'ExecStart=' 'ExecStart=$rel/bean-courier -listen \${COURIER_LISTEN} -public \${COURIER_PUBLIC}' 'BindReadOnlyPaths=$rel' | sudo -n tee $dropin >/dev/null
sudo -n systemctl daemon-reload
sudo -n systemctl restart $unit" || stop "3. the switch failed. See journalctl -u $unit, or $back"
fi
code=$(run "curl -s --retry 10 --retry-connrefused --retry-delay 1 -o /dev/null -w '%{http_code}' http://$listen/" || true)
[ "$code" = 403 ] || stop "3. the loopback answers ${code:-nothing}, not 403. See journalctl -u $unit, or $back"
# What answers is the service, and what runs is the build.
pid=$(run "systemctl show -p MainPID --value $unit" || true)
[[ $pid =~ ^[1-9][0-9]*$ ]] || stop "3. $unit has no running process. See journalctl -u $unit, or $back"
ran=$(run "sudo -n sha256sum /proc/$pid/exe" | cut -d' ' -f1 || true)
[ "$ran" = "$want" ] || stop "3. the program that runs is not the build. See journalctl -u $unit, or $back"
run "sudo -n ss -Hltnp 'sport = :${listen##*:}'" | grep -q "pid=$pid," || stop "3. another process holds ${listen}. Stop it, then run this again"
echo "3. the loopback answers 403, from the build that runs as $unit"

# 4. The public address, through the end of TLS.
[ -n "${COURIER_HTTPS:-}" ] || { echo "4. no COURIER_HTTPS: the public address was not checked"; exit 0; }
for _ in $(seq 1 20); do
  [ "$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' "$COURIER_HTTPS/")" = 403 ] && { echo "4. $COURIER_HTTPS/ answers 403"; exit 0; }
  sleep 3
done
stop "4. the public address does not answer 403: check the tunnel, or $back"
