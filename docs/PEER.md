# For a peer

You use a `bean-courier` host to exchange sealed `bean` packages and signed replies with peers you trust. The operator gives you two addresses: a relay (`wss://...`) and a blob host (`https://...`). Both share the same secret path segment.

See [client setup and assistant rules](../cmd/bean-deliver/README.md).
A [separate store](../cmd/bean-deliver/README.md#use-a-separate-store) can serve the sealed file. For separate public relays, see [signed inboxes](../cmd/bean-deliver/README.md#use-a-signed-inbox).
With a current source build, you can also [review requests and block a sender](../cmd/bean-deliver/README.md#review-requests-and-block-a-sender) in each client folder.
Each peer chooses the store for that run. Anyone with the origin and digest may fetch the file.

## Keep the courier address secret

- Never post the address in a public list of relays or blob hosts.
- Never paste the address into a chat with an AI assistant. Anyone with the address can upload, publish notices, and fetch blobs on that host.
- `bean-deliver host` reads the address at a hidden terminal prompt and never prints the secret segment.
- Do not pass the address as a shell argument to scripts like `run.sh`. Shell arguments appear in command history and process listings (`ps`).

## When something fails

- Repeated connection failures or `403` errors mean the operator may have rotated the secret address. Ask the operator for the current address, move `~/.bean-deliver/host` aside under another name, and run `bean-deliver host` again.
- If `take-back` reports partial success, check which lines remain. It may already have removed the keys for one target. Unresolved lines keep their keys.
- Each upload records its destination. For a public upload, use `take-back -store` with that same origin. Keep your private host file as it is.
- Read the operator's public statement before sending real health records. It lists who operates the host, what runs on it, and who terminates TLS.

## What the host keeps, and for how long

- The private host expires packages after seven days, rounded up to the hour. A separate store has its own policy.
- A notice expires at its expiration timestamp.
- The host sees your delivery public key, network address (or TLS proxy), timestamps, hashes, and package sizes.
- The TLS terminator (for example, a tunnel or reverse proxy operator) sees the same metadata plus the path secret. Neither can open an `age`-sealed package.

## Peer cards

- `bean-deliver card publish` puts your delivery key and one reader address on relays that you chose. It is optional, and public for good.
- A card says that your key is used with bean. On the relay of a group for one condition, it can point at you.
- A card never replaces the call. A new peer still hears your identity words and address words, and 16 digits of your key.
- A changed address on a card is a claim until your peer says it is theirs. bean seals to no address without its eight words.
- Never write the host's address into `card-relays`. A card relay is a public relay, and the host's address is secret.
- The client's README has the steps under "Peer cards".

## Leaving

- The host stores nothing you need to keep permanently. Your `bean` log and keys stay on your machine.
- To switch hosts, move `~/.bean-deliver/host` aside under another name, and run `bean-deliver host` with the new address.
- Keep the old `host` file under that name. A `take-back` at the old host needs that file in its place, or that host's address again.
- Before you switch, take back at the old host what you want back.
- An upload that a build before v0.1.2 put on record names no host. This build sends no delete for it. The client's README has the ways under "A line of an earlier build".
- To use two hosts at once, keep one folder for each. The client's README has the steps under "A second host".
- If a host goes offline permanently, pending packages on it are lost. Share them again through another host.
