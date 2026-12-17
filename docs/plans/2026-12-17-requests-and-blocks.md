# Review requests and block a delivery key locally

- **Date:** 2026-12-17
- **Project:** bean-courier
- **Agent:** codex
- **Model:** gpt-6.3-astra
- **Effort:** high
- **Owns:** R1: cmd/bean-deliver/, tools/guards.py, docs/, README.md

Build 4 of [bean decision 376](https://github.com/Conscious-Repository/bean/blob/e01e42f2f0161a4f58d93f0f8ba4985ea54023e9/docs/DECISIONS.md).
At `9126efeb` a stranger's notice stays pending. The reader sees a refusal count. A pin can allow later fetches.
Let the reader inspect unpinned sender keys separately and stop a delivery key without removing its pin.

## Rules

1. Use the same authenticated inbox query for [requests](../../cmd/bean-deliver/README.md#review-requests-and-block-a-sender) and receipt.
2. Verify the recipient, ID, signature, expiry, seal, matching rumor and notice. Count distinct unseen wraps by seal signer.
3. List only unpinned, unblocked keys. Show no package details. Never follow a location, open a package or update receipts while listing.
4. Apply a block before a pin, a store claim or a local file check. Leave the notice available after unblocking.
5. Let only the person add or remove full delivery public keys. Keep a sealed set under the folder lock. Refuse damage before dialing.
6. Change no wire format, server, card, pin or offline bean command.

## Phases

| Phase | What | Automated checks | Manual checks | Status |
| --- | --- | --- | --- | --- |
| R1 | Inspect requests and block locally | `make check`, `make guards`, `make cross` and CI | Rehearse with separate loopback services | In review |

## Evidence and limits

- Check duplicate, expired, misaddressed, malformed and forged notices. Mix pinned, blocked and unknown keys in one answer.
- Check a renamed pin, a local copy, two folders, both key modes, capacity, sync failure and unchanged receipts.
- Start a routed hybrid share with no pin at the reader. Block, pin, try to receive, then unblock. Verify the share and reply offline.
- A relay sees AUTH and can hide notices. It still sends blocked notices. A new key can start again.
- Upgrade every reader. A block covers one folder only. Deletion or rollback can undo it. Sending and remote copies stay unchanged.
- Keep the identity and address checks. The open host and the two-person trial remain separate. This build makes no release.
