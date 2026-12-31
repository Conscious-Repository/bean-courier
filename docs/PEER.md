# For a peer

You use a `bean-courier` host to exchange sealed `bean` packages and signed replies with peers you trust. For private mode the operator gives you two addresses, a relay (`wss://...`) and a blob host (`https://...`). Both share the same secret path segment.

See [client setup and assistant rules](../cmd/bean-deliver/README.md).
A [separate store](../cmd/bean-deliver/README.md#use-a-separate-store) can serve the sealed file. For separate public relays, see [signed inboxes](../cmd/bean-deliver/README.md#use-a-signed-inbox).
With `bean-deliver` v0.4.0 or later, you can also [review requests and block a sender](../cmd/bean-deliver/README.md#review-requests-and-block-a-sender) in each client folder.
Each peer chooses the store for that run. Anyone with the origin and digest may fetch the file.

## Open service

The [open reference host](OPEN-HOST.md) has public origins. Never add a private path secret.
A hosted reader signs for their own inbox. The relay operator chooses whom to host.
Only a sender uploading there needs a [write line](../cmd/bean-deliver/README.md#write-to-an-open-host). Keep it private even after rotation.
Check the operator's statement before sending anything. Anyone with the file hash can keep a copy.

## Keep the private courier address secret

- Never post the address in a public list of relays or blob hosts.
- Never paste the address into a chat with an AI assistant. Anyone with the address can upload, publish notices, and fetch blobs on that host.
- `bean-deliver host` reads the address at a hidden terminal prompt and never prints the secret segment.
- Do not pass the address as a shell argument to scripts like `run.sh`. Shell arguments appear in command history and process listings (`ps`).

## When something fails

- On the private service, repeated connection failures or `403` errors may mean the operator rotated the secret address. Ask the operator for the current address, move `~/.bean-deliver/host` aside under another name, and run `bean-deliver host` again.
- If `take-back` reports partial success, check which lines remain. It may already have removed the keys for one target. Unresolved lines keep their keys.
- Each upload records its destination. For a public upload, use `take-back -store` with that same origin. Keep your private host file as it is.
- Read the operator's public statement before sending real health records. It lists who operates the host, what runs on it, and who terminates TLS.

## What the host keeps, and for how long

- The private host expires packages after seven days, rounded up to the hour. A separate store has its own policy.
- A notice expires at its expiration timestamp.
- The relay sees the reader key. The store sees hashes and sizes. Both can see network addresses and times.
- The TLS terminator (for example, a tunnel or reverse proxy operator) sees this traffic, including any path secret or upload code. Neither can open an `age`-sealed package.

## Peer cards

- `bean-deliver card publish` puts your delivery key and one reader address on relays that you chose. With `-inbox` it adds one public inbox. It is optional, and public for good.
- A card says that your key is used with bean. On the relay of a group for one condition, it can point at you.
- A card never replaces the call. A new peer still hears your identity words and address words, and 16 digits of your key.
- A changed address on a card is a claim until your peer says it is theirs. bean seals to no address without its eight words.
- Never publish a private path or add it to `card-relays`. Choose a separate public relay that hosts cards.
- The client's README has the steps under "Peer cards".

## Leaving

- The host stores nothing you need to keep permanently. Your `bean` log and keys stay on your machine.
- To switch private hosts, move `~/.bean-deliver/host` aside under another name, and run `bean-deliver host` with the new address.
- Keep the old `host` file under that name. A `take-back` at the old host needs that file in its place, or that host's address again.
- Before you switch, take back at the old host what you want back.
- An upload that a build before v0.1.2 put on record names no host. This build sends no delete for it. The client's README has the ways under "A line of an earlier build".
- To use two private hosts at once, keep one folder for each. The client's README has the steps under "A second host".
- For a public inbox, [publish a replacement signed route](../cmd/bean-deliver/README.md#use-a-signed-inbox) and tell your contacts. Old claims can remain on other relays.
- Check the old inbox for pending notices with `receive -inbox` before losing access. Choose any store separately.
- For public uploads, keep the original `-store` for take-back. Changing your inbox moves no files or notices.
- If a host goes offline permanently, pending packages on it may be lost. Share them again through another host.
