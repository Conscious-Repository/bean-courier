# Name a store inside a delivery notice

- **Date:** 2026-12-16
- **Project:** bean-courier
- **Agent:** codex
- **Model:** gpt-6.3-astra
- **Effort:** high
- **Owns:** S1: cmd/bean-deliver/, tools/guards.py, docs/, README.md

Build 2 of [bean decision 376](https://github.com/Conscious-Repository/bean/blob/f46eaaba8b882439479bba0097db529243482fb5/docs/DECISIONS.md).
Base commit `d9371ba9` uses one private host for both the encrypted notice and the sealed file.
A peer who can read the notice still needs the right store to get the file.

## One change to the wire

Keep the existing Nostr envelope, expiration, public tags and keys.
The sender chooses one writable HTTPS origin and puts it in the [version 1 notice](../../cmd/bean-deliver/README.md#the-wire).
The seal binds the sender's delivery key to that choice, the digest, the size and the claimed record ID.
Only the intended reader can open the notice. Any reader with the file can check its digest.
The reader supplies the expected signer and full ID to bean for the independent offline check.

1. Accept a local `-store` before the command's other arguments. Without it, keep writing exactly version 0.
2. Sync the upload key and exact destination before PUT. The key must fit inside the readable list.
3. Read back the same bytes at the public root. Only then send the notice on the configured private relay.
4. On receipt, validate the wrap, seal, sender and pin. Match the store before checking for an earlier share or a local file.
5. Use only the locally selected origin for a public GET. Leave other valid claims pending for another run. Never retry on a different host.
6. Check both size and hash before writing a new file. Preserve existing files. Compare both claims when reusing a previous check.

## Limits and recovery

An origin choice permits all matching notices from pinned contacts in one run. A notice cannot grant that permission.
The store can link requests by digest. Retention lies with its operator. Anyone with the digest and location may keep a copy.
No private path goes into the notice. A public upload uses `store=` in field six to distinguish it from a private upload at the same origin.
Leave older lines alone. See [recovery and version changes](../../cmd/bean-deliver/README.md#use-a-separate-store).

A failed public send must never withdraw an earlier copy by itself. A public delete needs the sender's explicit command.
Retain upload keys after an uncertain result. Even a store that reports success may retain the bytes.

## Phases

| Phase | What | Automated checks | Manual checks | Status |
| --- | --- | --- | --- | --- |
| S1 | Both ends of version 1 and the upload record in one branch | `make check`, `make guards`, `make cross` and CI | Check older-reader recovery and the public wire example | In review |

## Evidence

- `make check` covers notice examples, bad origins, two pins, multiple stores, stale responses, retries, same-origin deletion and private compatibility.
- `make guards` removes the checks in turn in a disposable copy. Each named test must fail without its check.
- `make cross` with a hybrid bean binary repeats the private trial with different loopback stores for the share and reply.
- A route on a card, unknown-sender requests, blocks, an open host and the two-person trial stay separate.
- No live relay or public store is chosen here. The private relay is still required.
