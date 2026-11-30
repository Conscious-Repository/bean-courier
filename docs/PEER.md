# For a peer

You use this host to send and receive bean packages with someone you trust. The operator gave you two addresses: a relay (`wss://...`) and a blob host (`https://...`). Both hold the same secret segment of the path.

The client of this repository, `bean-deliver`, has a README for you: [cmd/bean-deliver/README.md](../cmd/bean-deliver/README.md). Its first build is not for real packages yet. The section "When something fails" below is about trial 1's script, which calls `nak`. `bean-deliver` prints its own words in place of those.

## Keep the address to yourself

- Never put the address into a public list of relays or of blob hosts.
- Never paste it into a chat with an assistant. Whoever holds it can write to the host and fetch from it.
- bean's `run.sh` takes the address as an argument. So it is in your shell's history, and in `ps` while the script runs.

## When something fails

- "Failed to connect" or "did not serve", three runs in a row, can mean that the address changed. Ask the operator for the current one.
- An old address gets 403. `nak` prints "status 403", and a take-back says "answers 403". The host's words are "not this address, ask the operator for the current one".
- A take-back that says "NOT taken back" left the package on the host. The line says what the host answered. Try again with the current address.

## What the host keeps, and for how long

- A package dies 7 days after its upload, fetched or not. A second upload with the same key does not move that time. A reader who was away for longer gets nothing, and is not told.
- A notice dies at its expiration.
- The host knows your delivery key, since it routes your notices by it. It sees your network address, and the times and sizes of what you send and fetch.
- The operator of the end of TLS sees the same, and the secret. It cannot open a sealed package.

## Leaving

- The host holds nothing that you must keep. Your log and your keys are your own.
- To leave is to use another address.
- If the host goes away, what waits on it is lost. Send it again through another host.
