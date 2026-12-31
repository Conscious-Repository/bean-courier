# Run an open reference host

The host offers two modes. The [private service](../README.md#make-the-secret) stays the default.
Run open service in its own process with its own listener, configuration and state folder.
Opening a host changes who can submit notices and retrieve stored files.
It gives nobody permission to change a pin, open a sealed package or publish cards here.

## Choose the hostname

If both services must stay available, give them different hostnames.
The signed `server` tag names the hostname alone. Different ports or paths still share that name.

If open service replaces private service, you can keep the hostname.
Agree on the interruption first. Old private links will stop working.
Stop new traffic, drain connections and check for outstanding notices, files and uploads.
If anything remains or the check fails, resume private service and defer the switch.
An empty store alone cannot tell you who still uses a link.

Stop private service before routing that hostname to the new process. Keep its state and credentials apart for rollback.
Start open service with fresh credentials and empty state. Never expose private files through the open store.
Reject the old paths without logging or redirecting them. Publish the open statement before use.
To go back, account for outstanding deliveries and stop open service before restoring the private route.
Keep the two state folders separate even after shutdown.

## Set up

Build from the [same source](../README.md#build) as the client.
Replace `open.example` with your own lower-case hostname throughout.
Omit port 443. Include any other port in both origins.
Use a private terminal and a service account. Keep the files outside checkouts, backups, logs and state folders.
Make a **new** configuration folder. Stop on any error.

```sh
(
  set -eu
  umask 077
  mkdir open-config
  cd open-config
  python3 -c 'import base64, secrets; print("https://open.example", base64.b32encode(secrets.token_bytes(20)).decode().lower()[:26])' >write-line
  touch readers
)
```

Give the whole write line privately to people you allow to upload.
The line contains the exact HTTPS origin, one space and 26 random lower-case base32 characters.
Never reuse a private path secret. Keep the code out of URLs, commands, assistant sessions and the statement.
The line grants repeat uploads to anyone who has it. Replace it with a fresh line and restart to revoke it for everyone.
The change leaves existing files and deletion keys in place.

Choose **one** reader policy. There is no default.

- With `-readers-file`, get each reader's consent before listing their delivery public key. Enter one distinct key per line, including a final newline.
  Use 64 lower-case hex digits, up to 1000 keys. An empty file suspends all mailboxes.
  A sender can test membership by submitting a notice. Removing a key stops delivery and reading after restart.
  Its notices remain until expiry and can reappear if you add the key again.
- With `-all-readers` in place of `-readers-file open-config/readers`, anyone can use a mailbox.
  A reader must still sign for their own key. Anyone can fill the shared notice limit.

Run privately behind TLS. This example starts with no mailboxes until you fill the file and restart.

```sh
bean-courier -open -listen 127.0.0.1:8081 -public wss://open.example \
  -state ./open-state -write-file open-config/write-line -readers-file open-config/readers
```

Use mode 0600 for both files and 0700 for state. Open mode takes explicit paths and refuses `-secret-file`.
Start with an empty or absent state directory. Each mode holds a lock at the root.
An interrupted start can leave just an empty file called `lock`. The next start treats that case as fresh.
Choose a path without a regular file named `lock` in any parent. A partial layout in either mode stops startup.
On restart all four data directories must be present. A lock or an unexpected directory below them can indicate a nested service.
Preserve the existing files and check the selected path and permissions before restarting.
Open mode marks that lock and keeps its data under `open-v1/`. Keep the entire tree together.
Never nest states, switch modes on an existing directory, link managed directories or point an older binary here.
The operator controls these paths. The checks cannot protect against a writer who moves or replaces state.

Expose only the TLS frontend. Forward the exact request target and support WebSocket upgrades.
Turn off access logs, header and body capture, caching and request retries throughout the path.
Allow the two upload headers through. Keep the backend private.
Set connection, rate and bandwidth limits at the edge. The [program limits](../README.md#the-limits) alone cannot prevent overload.
The existing deployment scripts and secret path are for private service only.

## Wire examples

These examples omit the signed event bodies. See [TestOpenPeer](../open_cross_test.go) for a runnable exchange with `nak`.
Use `make cross` with the [test tools](../README.md#check-the-code). Use only synthetic packages in a trial.

**Relay.** Connect at `wss://open.example` with no path secret. The server sends a challenge on connection.
A sender may submit a signed kind 1059 event immediately, without AUTH.
Use only two tags, `["p","<reader-key>"]` and `["expiration","<unix-seconds>"]`.
A separate reader signs a fresh kind 22242 for its own socket with these tags.

```json
[["relay","wss://open.example"],["challenge","<challenge-from-this-socket>"]]
```

Use that exact origin, including any nondefault port, without a trailing slash.
Send `["AUTH",<signed-event>]`. Wait for a positive OK and request only this reader's notices.

```json
["REQ","mail",{"kinds":[1059],"#p":["<reader-key>"],"limit":1000}]
```

One filter may include `since`, `until` and `limit`. The relay ends a successful answer with EOSE.
A CLOSED response leaves the answer incomplete. A mailbox holds one full answer. When it is full, the host refuses new notices.
Choose a separate relay for signed cards. This relay stores no cards or pack announcements.

**Store.** Choose a fresh upload key for each send. Retain it for deletion.
Sign a kind 24242 event with these tags for the HTTPS origin above.

```json
[["t","upload"],["x","<sha256>"],["expiration","<future-unix-seconds>"],["server","open.example"]]
```

The server tag names the hostname only. Two ports on the same hostname share this signature scope.
The client's write line binds the port as well. The additional header is specific to this host.

```text
PUT /upload HTTP/1.1
Host: open.example
Content-Length: <number of bytes>
Authorization: Nostr <base64 of signed event JSON>
Bean-Write: <code only>

<sealed bytes>
```

The server checks the actual bytes against `x`. Check the returned descriptor and verify a fresh download against the hash.
Anyone can use `GET /<sha256>` and `HEAD /<sha256>` with the 64 lower-case hex digits.
Use literal paths without queries. For `DELETE /<sha256>`, sign a new event with the same key, changing the verb to `delete`.
Send only the authorization header for deletion. The last live uploader's deletion removes the file.
An interrupted or refused upload may leave an unconfirmed line. See [sender recovery](../cmd/bean-deliver/README.md#write-to-an-open-host).

## Public statement for an open host

Fill in each bracket, check the claims against your deployment, and publish this before accepting packages.
Never publish the reader list or write line.

> [Operator and contact] runs the inbox at [WSS origin] and the store at [HTTPS origin].
> We run commit [full ID] and binary SHA-256 [hash]. [TLS operator] ends TLS.
> The operator makes these claims. A probe shows only how the service handled that probe.
>
> We host [reader policy and how to join or leave]. Anyone may submit signed, expiring notices for hosted keys.
> Refusal can disclose membership. Only a reader who signs the relay challenge may request notices for that key.
> Anyone with the file hash can retrieve, copy and keep its bytes. Only the seal protects a package.
> We give upload permission to [policy]. We replace the shared code [rotation policy].
> Each upload needs the code and a signed request. Code holders can upload arbitrary bytes.
>
> A notice expires at its signed time. Our clock sets a maximum of seven days, one hour and five minutes ahead.
> Each key's upload lasts seven days, rounded up to the hour, even after a fetch.
> A repeat upload under that key while live adds no time. Reusing a key links uploads.
> A signed deletion removes only that uploader's records. The file expires with the last one.
> We sweep on startup and every ten minutes. We keep no backups. We unlink files without wiping the disk.
> Anyone with a copy and permission can upload again. Deletion cannot recall copies.
>
> We hold notices, reader keys, file bytes, hashes, sizes, upload public keys and expiry times.
> Bean seals a package. The delivery client seals the notice but can only check the supplied file's header before upload.
> It cannot verify the whole payload or its recipient. The server cannot check whether a sender sealed the submitted bytes.
> The service logs counts and errors. [State any additional logging, retention and network providers.]
> Our TLS endpoint sees addresses, times, public keys, sizes, hashes, transmitted bytes and the write code.
> It can link peers, reuse the code and forward a reader's AUTH to obtain notices.
>
> Our limits are [publish the actual limits and any edge controls].
> We offer no listing, mirror or live subscription. A mailbox holds one full answer. Anyone can fill it, and it then refuses more until some expire.
> Open callers can exhaust connections, traffic or notice capacity. Writers can fill the store.
> A local block stops fetches by that client. It cannot stop traffic to the host.
