# bean-courier

This repository holds the programs that move [bean](https://github.com/Conscious-Repository/bean) packages between two people, and one that finds public packs:

- `bean-courier` is the host. An operator runs it, and no peer installs it. This README is about it.
- `bean-deliver` is the client. Each peer installs it. See [For peers](#for-peers-bean-deliver).
- `bean-packs` finds and fetches public reference packs. It has its [own README](cmd/bean-packs/README.md).

The host defaults to **private mode**. The existing service and deployment instructions use that mode.
A [separate open instance](docs/OPEN-HOST.md) can accept signed notices for hosted readers and serve files to anyone with the hash.
Only the intended reader can request those notices after AUTH. Uploads need a [separate write grant](cmd/bean-deliver/README.md#write-to-an-open-host).
The open host needs its [own public statement](docs/OPEN-HOST.md#public-statement-for-an-open-host).

In private mode one secret path segment protects both parts.

- a relay at `/<secret>`, for notices: gift wraps of kind 1059 (NIP-59), with AUTH (NIP-42);
- a blob store under `/<secret>/`, for sealed packages (Blossom): `PUT /upload`, `GET` and `HEAD /<sha256>`, `DELETE /<sha256>`.

Requests outside the private path get 403. The state is plain files in one folder. The program speaks plain HTTP on one address, behind a TLS terminator that you choose.

- **Peers** who want to send and receive sealed packages: start with [For peers](#for-peers-bean-deliver) below and [cmd/bean-deliver/README.md](cmd/bean-deliver/README.md).
- **Operators** who run a courier host: continue reading this README. The rules and design decisions are in [docs/DECISIONS.md](docs/DECISIONS.md).

## For peers (`bean-deliver`)

`bean-deliver` is the delivery client for [bean](https://github.com/Conscious-Repository/bean). It moves sealed packages and signed replies between two peers through any `bean-courier` host.

The client `bean-deliver` v0.3.0 takes classical and hybrid reader addresses. A hybrid pin stops a classical package before upload.
The host and the card format stay the same. For hybrid addresses, check the [client version](cmd/bean-deliver/README.md#quick-start-two-peers) before you exchange contacts.

Both peers need `bean-deliver` v0.4.0 or later for a [separate store](cmd/bean-deliver/README.md#use-a-separate-store) or a [signed inbox](cmd/bean-deliver/README.md#use-a-signed-inbox).
With signed inboxes each peer can receive on a different public relay. Neither needs the private host.
Readers can also [review requests and block a sender](cmd/bean-deliver/README.md#review-requests-and-block-a-sender) with v0.4.0 or later.
Each block applies to incoming notices in one client folder. Older clients ignore it.

Install `bean-deliver`. It needs Go 1.25 or later. Its tag `v0.1.1` builds with that Go. A later tag asks for Go 1.27.5, which Go downloads:

```bash
go install github.com/Conscious-Repository/bean-courier/cmd/bean-deliver@latest
```

Then follow [cmd/bean-deliver/README.md](cmd/bean-deliver/README.md) for setup, contact verification, sending, receiving, replies, and assistant safety rules. See [docs/PEER.md](docs/PEER.md) for host retention and privacy rules.

## What the host accepts and keeps

- A wrap of kind 1059 with one `p` tag and one `expiration` tag. The expiration is at most 7 days, one hour and 5 minutes ahead.
- A wrap goes to the key in its `p` tag only, after AUTH. A third key gets `CLOSED: restricted`.
- A blob of at most 64 MiB, under the SHA-256 of its bytes. Any key with write access may upload. Only a key that uploaded it may delete it.
- Each key's upload of a blob lives 7 days, rounded up to the hour, fetched or not. A second upload by the same key changes nothing. The blob dies with the last upload on record.
- A wrap dies at its expiration.
- No list, no mirror, no media, no count, no live subscription.

## The limits

| Limit | Value |
|---|---|
| A blob | 64 MiB |
| All blobs, with uploads in flight | 4 GiB |
| Wraps held | 10 000 |
| Uploads on record | 10 000 |
| Wraps in one answer | 1000 |
| Sockets at once | 64 |
| Uploads at once | 4 |
| One message on a socket | 16 KiB |
| The headers of a request | 8 KiB |
| A socket with no message | 2 minutes |
| An upload with no progress | 30 seconds |
| An upload in all | 30 minutes |
| A clock that is ahead | 5 minutes |
| The sweep | at the start and every 10 minutes |

The values are in `DefaultLimits` in `host.go`. To change one, edit it there and build again.

## Build

```bash
CGO_ENABLED=0 go build -trimpath -o bean-courier .
```

`go.mod` names Go 1.27.5 as the toolchain. In a clone, an older Go fetches that one from the network. With `GOTOOLCHAIN=local`, Go 1.25 or later builds with itself, as `nix build` does.

The public statement names what runs. These two commands give the commit and the hash of the build:

```bash
git rev-parse HEAD
shasum -a 256 bean-courier
```

The same commit, Go and system build the same bytes. That was seen twice on one machine, and not across machines.

With Nix, `nix build` builds the program that a release puts live. `flake.lock` pins nixpkgs, and so its Go, 1.27.4. `go.mod` names 1.27.5, which mends two faults of 1.27.4. No branch of nixpkgs that the flake can pin has 1.27.5 yet: see [DECISIONS 23](docs/DECISIONS.md). Two machines built the same bytes from commit 989a741: metis and a runner of GitHub. CI builds twice, and prints the hash in its log.

## Make the secret

The remaining setup and statement cover private mode. For a separate open process, use the [open host instructions](docs/OPEN-HOST.md).

The secret is 26 letters and digits of base32 in lower case, 130 bits. This command makes one into a file that only you can read:

```bash
( umask 077; python3 -c 'import base64, secrets; print(base64.b32encode(secrets.token_bytes(20)).decode().lower()[:26])' > secret )
```

Keep that file out of each backup and out of each repository. Never put the secret into a command line, a chat or a log of your own. The program refuses a secret file that every user can read.

These two lines print the addresses to give a peer, by a way that both of you trust:

```bash
printf 'wss://delivery.example.org/%s\n' "$(cat secret)"
printf 'https://delivery.example.org/%s\n' "$(cat secret)"
```

## Run

```bash
bean-courier -listen 127.0.0.1:8080 -public wss://delivery.example.org -secret-file secret -state /var/lib/bean-courier
```

- `-public` is the address that peers use, with no path. The relay's address is then `wss://delivery.example.org/<secret>`. The blob store's address is `https://delivery.example.org/<secret>`.
- AUTH holds a client to the relay's address: scheme, name with port, and path. The library compares them in lower case, and drops one final slash.
- A `server` tag in an authorization must name the host of `-public`.
- `SIGTERM` closes each socket with the code for a restart, then stops.
- Use a new or empty state folder on first start. Keep the lock and all four data folders on restarts. Before upgrading, separate any nested instances. Avoid parent folders with a regular file named `lock`. The folder must be for its owner only. The program holds a lock on it, so a second program on the same folder refuses to start.

## Run it as a service

`deploy/` holds a systemd unit and a release script, in the pattern of AION's stele. A release is a read-only folder per commit, under `/srv/bean-courier/releases/`. A drop-in names the live one.

Once, on the server, from a checkout of this repository there. The port and the address are examples: choose yours.

```bash
sudo cp deploy/bean-courier.service /etc/systemd/system/
sudo install -d -m 0700 /etc/bean-courier
sudo sh -c 'umask 077; python3 -c "import base64, secrets; print(base64.b32encode(secrets.token_bytes(20)).decode().lower()[:26])" > /etc/bean-courier/secret'
sudo mkdir -p /etc/systemd/system/bean-courier.service.d
printf '%s\n' '[Service]' 'Environment=COURIER_LISTEN=127.0.0.1:8782 COURIER_PUBLIC=wss://delivery.example.org' | sudo tee /etc/systemd/system/bean-courier.service.d/10-site.conf
sudo systemctl daemon-reload
sudo systemctl enable bean-courier
```

On a server, the secret is in `/etc/bean-courier/secret`, which only root can read. So the commands of this README that read `secret` need `sudo cat /etc/bean-courier/secret` there.

For each release, on a machine with this repository:

```bash
COURIER_HOST=<the server, as ssh names it> COURIER_HTTPS=https://delivery.example.org deploy/release.sh <commit>
```

That machine needs Nix with flakes on, `sha256sum`, and ssh to the server with a key or an agent. Nix must build for the server's system, `x86_64-linux` unless `COURIER_SYSTEM` says otherwise. A Mac needs a Linux builder for that. The server needs sudo with no password, `curl` and `sha256sum`. The script checks each of these first. Its header names its other settings.

- It builds the commit with Nix, stages the program, and checks its hash on the server.
- Only then does it switch the drop-in, restart the service, and check for 403 at the loopback and at the public address.
- It prints the hash for the public statement.
- To go back, run it with the commit before. Its folder is used again, after a check of its hash. Nix builds that commit again for the check, so it must still build.
- A commit that is live already is checked again, not switched.
- Each old drop-in is kept in `/srv/bean-courier/operator/`.

To see it run, and to read its counts:

```bash
systemctl status bean-courier
journalctl -u bean-courier
```

A new secret takes effect with `sudo systemctl restart bean-courier`.

Notes on the unit:

- The service runs as a user that systemd makes for it, with no capabilities and a read-only system. `systemd-analyze security` rated it 1.3, on systemd 255.
- Its state folder is `/var/lib/private/bean-courier`, mode 0700. systemd gives each file there to the service's user at each start.
- The secret reaches it as a credential, and the state folder by its environment. The program refuses a secret file that every user can read.
- `/srv` must allow programs to run. `/run` does not on Ubuntu.
- On Linux the program reads each file with `O_NOATIME`, so a fetch leaves no time of access. Elsewhere, mount the state folder with `noatime`.
- `InaccessiblePaths=-/shared` hides AION's shared folder. Where there is none, it does nothing.

## The end of TLS

The program has no TLS. Put any end of TLS before it: a tunnel, a reverse proxy, or a service of a private network. It must do six things.

1. Pass a websocket upgrade on the relay's path.
2. Take a body of 64 MiB and a little more, and keep a request open for 30 minutes.
3. Keep an idle socket open for at least 2 minutes.
4. Cache nothing. A blob is served with `Cache-Control: no-store`.
5. Log as little as it can. Each path holds the secret.
6. Pass the `Content-Length` of an upload. A body sent in chunks gets 411.

Each request reaches the program from the end of TLS. So the program reads no client address, and has no limit of rate by address.

## Check that it works

`curl -K -` reads the address from standard input, so the secret stays off the command line.

- `curl -s -o /dev/null -w '%{http_code}\n' https://delivery.example.org/` gives 403. Anything else means that the end of TLS or the program is down.
- This gives 404, for a blob that the host does not hold:

  ```bash
  printf 'url = "https://delivery.example.org/%s/%064d"\n' "$(cat secret)" 0 | curl -K - -s -o /dev/null -w '%{http_code}\n'
  ```

- This gives 101, so the end of TLS passes a websocket upgrade:

  ```bash
  printf 'url = "https://delivery.example.org/%s"\n' "$(cat secret)" | curl -K - -s -o /dev/null -w '%{http_code}\n' --max-time 3 -H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ=='
  ```

- bean's `examples/delivery/run.sh -real-host -relay wss://... -host https://...` runs the whole path with made-up data. Run it at your own terminal.
- In this repository, `make nak` plays bean's client against the program on loopback.

## The log

The log holds counts only: at each sweep, and at each cap. It never holds a secret, a hash, a key or an address. Go's own server log is off. A line looks like this:

```text
sweep: removed 3 wraps and 1 blobs, holds 12 wraps, 4 blobs, 1048576 bytes
```

## The state folder

```text
lock
wraps/<p>/<expiration>-<id>.json
blobs/<hash>
uploads/<hash>/<hour of death>-<key>
tmp/
```

- On Linux the program reads with `O_NOATIME`. Elsewhere, mount it with `noatime`, so the disk keeps no time of a fetch.
- Keep it out of each backup and snapshot. A backup keeps a package past its 7 days.
- A file is written, synced and renamed before the answer goes out.
- Deleted means unlinked, not wiped.
- The names of folders under `wraps/` are readers' delivery keys, until the sweep removes an empty folder.

## To change the secret

1. Make a new secret into the file.
2. Restart the program.
3. Tell each peer the new addresses, by a way that both of you trust.
4. Check that the old address gives 403. Use `curl -K -`, as above, with the old secret from its file.

What waits on the host stays. Only the new address reaches it. A take-back then needs the new address.

## The public statement

Publish one, and keep it true. It says these things.

1. Who runs the host. The whole commit id and the hash of the build. What runs is the operator's word.
2. What it takes: kind 1059 with an expiration, and sealed blobs of at most 64 MiB.
3. A notice dies at its expiration. Each key's upload of a blob dies 7 days after it came, fetched or not, by the host's clock. The blob dies with the last. That clock stops while the machine sleeps.
4. Each rule of the host is the operator's word. A probe shows only how the host treats the probe. The seal is what protects a package.
5. No backup. Deleted means unlinked, not wiped.
6. What it holds until it dies: hashes, sizes, the hour of a blob's death, upload keys, and readers' delivery keys with their notices.
7. What it logs: counts, and no value.
8. Who else is in the path: the operator of the end of TLS. It sees addresses, times, sizes, hashes, sealed bytes and the secret. So it can tie a sender to a reader, and upload a package again.
9. The end of TLS can pass on a reader's AUTH, and then ask for that reader's notices. They stay sealed.
10. A take-back removes that sender's upload. Whoever holds the secret and the bytes can put them back.
11. A tool that uses one key for every upload makes a list of its own uploads.
12. A write needs the address with its secret. The operator changes it at need, and tells each peer.
13. A holder of the secret can fill the host up to its caps. It can also hold the sockets and the uploads at once, so others wait.
14. The limits above.

## Check the code

```bash
make check
make guards
make nak
```

`make check` runs gofmt, a check that `go.mod` is tidy, vet, the tests under the race detector, and the check of the prose. It runs the same steps for `cmd/bean-deliver` and `cmd/bean-packs`, each a Go module of its own. `make guards` takes each guard out once and sees its test fail. `make nak` needs `nak`, `curl`, Go and Python 3. It finds bean beside this folder, or at `BEAN_RUN`, the path of bean's `examples/delivery/run.sh`.

Use `make cross` with the same tools and path to test delivery with the first trial. Add `BEAN=/absolute/path/to/bean` for a hybrid share and reply with synthetic records. The hybrid test covers private delivery, separate stores, signed inboxes and an open reference host on loopback.
A separate test uses `nak` to sign the open relay and store events.

## Not here

A NixOS module and a virtual machine wait for a second real case. See entry 12 of the decisions.

## License

Apache-2.0, as bean.
