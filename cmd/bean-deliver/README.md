# bean-deliver

This build is a test of the path between two peers: do not send a real package with it. There is no `take-back`, so a package stays on the host until its 7 days end, and `receive` gives one count for every refusal.

The delivery client of bean, for a peer of a bean-courier host. It moves one sealed package through the host's blob store, and one encrypted notice through its relay. It never runs bean, and it opens no package.

## The order

You run each `bean` command yourself, at your own terminal. An assistant does not run them.

1. `bean-deliver init`, and choose a passphrase.
2. `bean-deliver host`, and paste the address that the operator gave.
3. `bean-deliver me -address <your age1 address> -out me.contact`. The age1 address is your address of bean. If you have none, `bean address -out <key file>` makes one.
4. Send `me.contact` to your peer in any message, and take theirs. In a call, each reads out their eight identity words, which `bean whoami` shows.
5. `bean-deliver contact add <name> <the peer's file>`, and type the words that you heard in the call.
6. To send, `bean share -for <the peer's address> -out <file>` makes the package. It prints a line `share record <id>`.
7. `bean-deliver send <name> <file> <id>`. Then tell your peer the share id by another way than the host.
8. To receive, `bean-deliver receive -out <folder>`.
9. Run the `bean check-bundle` line that `receive` prints, with the share id from the sender. A fetched file is only bytes until bean says `bundle ok`.

This is lap one of the first cut: the whole path, thin. `send` takes only a file that starts as an age file sealed to an address does. It reads the first two lines for that, and not the rest. `receive` does not say why a notice was refused. Lap two brings each refusal with its own words and test, `take-back`, `list`, `help` and `init -plain`. The design is in bean's scope of the delivery client, and in entry 16 of [../../docs/DECISIONS.md](../../docs/DECISIONS.md).

## Build

In this folder, with Go 1.25 or later:

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=false .
```

The program is `bean-deliver`. With this line, the same commit, Go and system build the same bytes from any folder. The version of Go is written into the program, so the same bytes come only from the same Go. With Go 1.27.4 on macOS, three folders gave one SHA-256. A plain `go build -trimpath .` stamps the state of the clone, so its bytes differ. This folder is a Go module of its own, so the host's `go.mod` and its program do not change with it.

It builds for Linux, macOS and the BSDs. It builds for Windows too, but there it asks nothing, so no command that needs a terminal runs. It does not build for js/wasm.

## The commands of this lap

| Command | What it does | Terminal |
|---|---|---|
| `init` | makes the delivery key, and asks twice for its passphrase | yes |
| `host` | reads the host's address at a prompt with no echo, and stores it sealed. It writes over no host on record: to replace one, move the file `host` away first | yes |
| `me -address <age1...> -out <file>` | writes your own contact file | no |
| `contact add <name> <file>` | pins a peer, after you type their eight identity words | yes |
| `send <name> <package> <share id>` | uploads the package, and sends one notice. It refuses a link, and a file that does not start as an age file sealed to an address does | yes |
| `receive -out <folder>` | fetches each new package of a pinned contact. The folder's name is letters, digits and `. _ / + @ -`, with no `-` first, since the printed command holds it. Or go into the folder, and name it as a dot | yes |

- `-dir <folder>` before the command names the client's folder. It is `~/.bean-deliver` without it.
- A passphrase, the address and the words come from the terminal only. No flag, variable or file gives one.
- Exit 0: done. Exit 1: failed or refused. Exit 2: an error of use.
- Each prompt for the passphrase names the host first. No line of output holds a character of the address's path.

For each package written, `receive` prints the check that you run yourself, as trial 1 did:

```text
bean check-bundle -key <your key file> -signer "<the contact's eight words>" -share <the share id from the sender> "<file>"
```

The share id comes from the sender by another way than the host. A fetched file is only bytes until bean says `bundle ok`.

## The client's folder

One folder. `init` makes it with mode 0700, but it does not change the mode of a folder that is there already. Each file is plain text, mode 0600. A line is fields with one space between them. A time is whole seconds since 1970.

| File | What it holds |
|---|---|
| `delivery.ncryptsec` | the delivery key in NIP-49, one line |
| `delivery.pub` | its public half, 64 hex digits |
| `host` | `https://<name>[:port]` in clear, then the whole address sealed |
| `contacts/<name>` | `<delivery key> <address>` in clear, then the pin sealed |
| `uploads` | a line for each upload: hash, share id, contact, the upload's key in clear, time. Lap two's `take-back` signs with that key |
| `seen-wraps` | a line for each wrap whose package was written: id, expiration, time added |
| `seen-shares` | a line for each package written: contact, share id, hash, time |

- A sealed line is NIP-44 from the delivery key to its own public half.
- The sealed line of `host` is `https://<name>[:port]/<secret>`.
- The sealed line of a pin is `<name> <delivery key> <address> <time of the pin> <eight words>`.
- After the passphrase the client reads only the sealed lines. It refuses a file whose clear line says another thing, or a pin under another name.
- To leave is to copy the folder. `nak` reads it, as below. Each line was run with nak 0.22.3 on a made-up key.
- Run them only to leave, at your own terminal, in the folder. Never run them through an assistant: what they print is secret.
- `nak decrypt --sec "$(cat delivery.ncryptsec)" -p "$(cat delivery.pub)" '<sealed line>'` asks for the passphrase at the terminal, with no echo.
- It prints the sealed line in clear: the host's secret address, or a pin with the contact's words. The list of processes shows only the sealed key and the sealed line.
- `nak key decrypt "$(cat delivery.ncryptsec)"` asks for the passphrase the same way, and prints the delivery key itself in hex.
- Do not give the passphrase as a second argument, or the key in hex to `--sec`. Each then shows in the list of processes and in the shell's history.
- A lost passphrase means a new delivery key, and a new contact file to each peer.
- Do not run two commands at once in one folder. There is no lock.

**The contact file** that `me` writes is public text, at most 512 printable ASCII characters:

```text
{"v":0,"delivery":"<64 hex digits>","address":"age1..."}
```

It holds no name, no host and no words. The words come by voice. `me` and `contact add` each show the first 16 digits of the delivery key, which two people may compare in the call.

**The delivery key** is written with work factor 18, which takes 256 MiB and about half a second. The passphrase is read as NFKC, as NIP-49 says. bean's key file takes the bytes as typed.

**The address** is either line that the operator gave, `wss://` or `https://`. It holds a name in lower case and an optional port. Its one segment is 26 letters `a` to `z` and digits `2` to `7`. The client makes the other line from it.

## The wire

A notice is three layers, built on NIP-44 by the client's own code.

1. **The rumor**, kind 29945, unsigned: exactly `pubkey`, `created_at`, `kind`, `tags` and `content`. `tags` is empty. `pubkey` is the sender's delivery key. `content` is the notice.
2. **The seal**, kind 13, signed by the sender's delivery key. `content` is the rumor, sealed with NIP-44 from the sender's delivery key to the reader's. Its one tag is `expiration`.
3. **The wrap**, kind 1059, signed by a key made for this wrap alone. `content` is the seal, sealed with NIP-44 from that key to the reader's. Its tags are exactly one `p`, the reader's delivery key, and the same `expiration`.

- The expiration is 7 days ahead, rounded up to a whole hour.
- The seal's time and the wrap's time are each up to two days in the past, from `crypto/rand`.
- `send` does no AUTH: the relay learns no key of the sender. Any `OK false` is a failure.
- `receive` signs the challenge with the delivery key, then asks for kind 1059 by its own `p`, with a limit of 1000.

**The notice** is the rumor's content, at most 512 printable ASCII characters, with exactly four members:

```text
{"v":0,"sha256":"<64 hex digits>","size":<bytes>,"share":"sha256:<64 hex digits>"}
```

**The package** goes to `PUT /<secret>/upload` before the notice. The authorization is kind 24242, signed by a key made for that upload. Its tags are `t` `upload`, `x` the hash, an `expiration` 10 minutes ahead, and `server` the host's name alone. The request states its length. The client then fetches the package back by its hash, and compares, before it sends the notice. A reader fetches it with `GET /<secret>/<sha256>`, with no authorization.

## Where it is stricter than a NIP

- **NIP-59.** A seal must carry exactly one `expiration`, the wrap's own. The first line of NIP-59 on a seal's tags says that they are empty. A later line of it speaks of expiration on both layers.
- **NIP-59.** A wrap has exactly a `p` tag and an `expiration` tag. The rumor has exactly five members, no tags, and kind 29945. The seal's key must be the rumor's key.
- **NIP-59.** The wrap's id and the seal's id must be their hashes, and both signatures must hold.
- **NIP-01.** Each layer, the notice and a contact file are read strictly. A member twice, a member that the form does not name, or bytes that are no UTF-8 are refused.
- **NIP-01.** A number is a whole number in digits. A sign, a fraction or an exponent is refused.
- **NIP-49.** The string must be version 2 and 91 bytes. A work factor over 20 is refused before the passphrase, since 21 takes 2 GiB.
- **Blossom.** The `server` tag names the host with no port. An upload states its length. No redirect is followed.
- **The contact file.** The delivery key must be a point of the curve, so a wrong key fails before any upload.

## The network

- One transport for the relay and the blob store: `https` and `wss` only, no proxy, and no redirect.
- The certificates are the system's. `SSL_CERT_FILE` and `SSL_CERT_DIR` are cleared at the start. If your network needs a certificate of its own, add it to the system's store.
- No proxy means that the host sees your own network address. To hide it, use a VPN of the whole system.
- A message on the socket is at most 64 KiB, and an answer at most 1000 wraps. A blob is read to its stated size and one byte.
- To connect, and for TLS: 10 seconds each. The conversation with the relay: 2 minutes. An upload or a fetch: 30 seconds with no progress, 30 minutes in all.

## Check the code

At the root of the repository, `make check` runs this folder's vet and its tests under the race detector. It checks that its `go.mod` is tidy, and runs `govulncheck` if it is installed. It also holds go-nostr and `coder/websocket` at one version in both `go.mod` files.

The test of the path builds the host from the root, and starts it on loopback with a made-up secret. It puts a small end of TLS before it. Two made-up people then run `init` to `receive`, one package each way. A third, whom the reader has not pinned, sends one, and nothing of it is fetched.
