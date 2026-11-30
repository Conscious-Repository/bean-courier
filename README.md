# bean-delivery-host

One program for the delivery of [bean](https://github.com/Conscious-Repository/bean) packages between two people. It holds two parts behind one secret segment of the path:

- a relay at `/<secret>`, for notices: gift wraps of kind 1059 (NIP-59), with AUTH (NIP-42);
- a blob store under `/<secret>/`, for sealed packages (Blossom): `PUT /upload`, `GET` and `HEAD /<sha256>`, `DELETE /<sha256>`.

Every other request gets 403. The state is plain files in one folder. The program speaks plain HTTP on one address, behind an end of TLS that you choose.

This README is for an operator. A peer reads [docs/PEER.md](docs/PEER.md). The rules and their reasons are in [docs/DECISIONS.md](docs/DECISIONS.md).

## What it takes and keeps

- A wrap of kind 1059 with one `p` tag and one `expiration` tag. The expiration is at most 7 days, one hour and 5 minutes ahead.
- A wrap goes to the key in its `p` tag only, after AUTH. A third key gets `CLOSED: restricted`.
- A blob of at most 64 MiB, under the SHA-256 of its bytes. Any key may upload. Only a key that uploaded it may delete it.
- A blob dies 7 days after its last upload, rounded up to the hour, fetched or not. A wrap dies at its expiration.
- No list, no mirror, no media, no count, no live subscription.

## The limits

| Limit | Value |
|---|---|
| A blob | 64 MiB |
| All blobs, with uploads in flight | 4 GiB |
| Wraps held | 10 000 |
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

The values are in `DefaultLimits` in `host.go`.

## Build

```bash
CGO_ENABLED=0 go build -trimpath -o bean-delivery-host .
```

With Nix, `nix build` uses `flake.nix`. That file was written on a machine without Nix and was never built. See entry 7 of the decisions.

## Make the secret

The secret is 26 letters and digits of base32 in lower case, 130 bits. This command makes one into a file that only you can read:

```bash
umask 077; python3 -c 'import base64, secrets; print(base64.b32encode(secrets.token_bytes(20)).decode().lower()[:26])' > secret
```

Keep that file out of each backup. Never put the secret into a command line, a chat or a log of your own.

## Run

```bash
bean-delivery-host -listen 127.0.0.1:8080 -public wss://delivery.example.org -secret-file secret -state /var/lib/bean-delivery-host
```

- `-public` is the address that peers use, with no path. The relay's address is then `wss://delivery.example.org/<secret>`. The blob store's address is `https://delivery.example.org/<secret>`.
- AUTH holds a client to the relay's address exactly: scheme, name with port, and path.
- A `server` tag in an authorization must name the host of `-public`.
- `SIGTERM` closes each socket with the code for a restart, then stops.

## The end of TLS

The program has no TLS. Put any end of TLS before it: a tunnel, a reverse proxy, or a service of a private network. It must do five things.

1. Pass a websocket upgrade on the relay's path.
2. Take a body of 64 MiB and a little more, and keep a request open for 30 minutes.
3. Keep an idle socket open for at least 2 minutes.
4. Cache nothing. A blob is served with `Cache-Control: no-store`.
5. Log as little as it can. Each path holds the secret.

Each request reaches the program from the end of TLS. So the program reads no client address, and has no limit of rate by address.

## Check that it works

- `curl -s -o /dev/null -w '%{http_code}' https://delivery.example.org/` gives 403. Anything else means that the end of TLS or the program is down.
- `curl -s -o /dev/null -w '%{http_code}' https://delivery.example.org/<secret>/<64 zeros>` gives 404.
- bean's `examples/delivery/run.sh -real-host -relay wss://... -host https://...` runs the whole path with made-up data. Run it at your own terminal.
- In this repository, `make nak` plays bean's client against the program on loopback.

## The log

The log holds counts only: at each sweep, and at each cap. It never holds a secret, a hash, a key or an address. Go's own server log is off. A line looks like this:

```text
sweep: removed 3 wraps and 1 blobs, holds 12 wraps, 4 blobs, 1048576 bytes
```

## The state folder

```text
wraps/<p>/<expiration>-<id>.json
blobs/<hash>
uploads/<hash>/<hour of death>-<key>
tmp/
```

- Mount it with `noatime`, so the disk keeps no time of a fetch.
- Keep it out of each backup and snapshot. A backup keeps a package past its 7 days.
- A file is written, synced and renamed before the answer goes out.
- Deleted means unlinked, not wiped.
- The names of folders under `wraps/` are readers' delivery keys, until the sweep removes an empty folder.

## To change the secret

1. Make a new secret into the file.
2. Restart the program.
3. Tell each peer the new addresses, by a way that both of you trust.
4. Check that the old address gives 403.

What waits on the host stays. Only the new address reaches it. A take-back then needs the new address.

## The public statement

Publish one, and keep it true. It says these things.

1. Who runs the host. The whole commit id and the hash of the build. What runs is the operator's word.
2. What it takes: kind 1059 with an expiration, and sealed blobs of at most 64 MiB.
3. A notice dies at its expiration. A blob dies 7 days after its last upload, fetched or not, by the host's clock. That clock stops while the machine sleeps.
4. Each rule of the host is the operator's word. A probe shows only how the host treats the probe. The seal is what protects a package.
5. No backup. Deleted means unlinked, not wiped.
6. What it holds until it dies: hashes, sizes, the hour of a blob's death, upload keys, and readers' delivery keys with their notices.
7. What it logs: counts, and no value.
8. Who else is in the path: the operator of the end of TLS. It sees addresses, times, sizes, hashes, sealed bytes and the secret. So it can tie a sender to a reader, and upload a package again.
9. The end of TLS can pass on a reader's AUTH, and then ask for that reader's notices. They stay sealed.
10. A take-back removes that sender's upload. Whoever holds the secret and the bytes can put them back.
11. A tool that uses one key for every upload makes a list of its own uploads.
12. A write needs the address with its secret. The operator changes it at need, and tells each peer.
13. The limits above.

## Check the code

```bash
make check
make guards
make nak
```

`make check` runs gofmt, vet, the tests under the race detector, and the check of the prose. `make guards` takes each guard out once and sees its test fail. `make nak` needs `nak`, `curl` and bean beside this folder.

## Not here yet

The NixOS module, the example file of the virtual machine and the start script come in a later step. So does a deployment.

## License

Apache-2.0, as bean.
