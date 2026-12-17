# Put the receiving relay on the signed card

- **Date:** 2026-12-17
- **Project:** bean-courier
- **Agent:** codex
- **Model:** gpt-6.3-astra
- **Effort:** high
- **Owns:** R1: cmd/bean-deliver/, tools/guards.py, docs/, README.md

Build 3 of [bean decision 376](https://github.com/Conscious-Repository/bean/blob/872e19e01f1a7012850ecd9c3cae7814e6742893/docs/DECISIONS.md).
At `8988cdbc` a sender can choose a separate file store. The two peers still need one private relay.
Give each reader a public inbox of their choice. Keep private delivery available without changing an existing pin or permission.

## The record

Use the same delivery key and replaceable Nostr kind 19944. Add one optional [card form](../../cmd/bean-deliver/README.md#the-form-of-a-card).
Version 1 binds a reader address and one public WSS origin. Keep both version 0 forms, including withdrawal.
Never put the host file, a private path, identity words, a file store or a package digest on a card.
A later address-only card removes the route at relays that honor replacement. Copies can outlive withdrawal.

## The checks

1. Show the public association before the person signs. Keep the existing word and terminal checks.
2. Ask the configured card relays without a key filter or AUTH. Verify each ID and signature locally.
3. Select the latest valid event for each key before reading its content. The lowest ID wins a tie.
4. Report one relay that gave the event, the observation time, the signer's time, the key and the full event ID for a route.
5. A routed send asks again. Stop on a failed or full answer or an observed event too far ahead for the pinned key.
6. Match the sealed pin and the locally chosen inbox before recording an upload. A missing or unreadable route stops the send.
7. Upload to the chosen store, check the bytes, then send the wrap to that inbox without sender AUTH.
8. A reader signs AUTH for their chosen inbox. Without a store choice, show pinned claims and fetch no packages.
9. Check the store before accepting any receipt. Leave unmatched claims pending. A notice without a store cannot use a public inbox for files.

## Phases

| Phase | What | Automated checks | Manual checks | Status |
| --- | --- | --- | --- | --- |
| R1 | Publish, find and use one signed route | `make check`, `make guards`, `make cross` and CI | Check an independent card and two inboxes on loopback | In review |

## Evidence and limits

- Check exact card bytes against a second signer. Test a changed pin, a forged event, a newer unknown form and both kinds of withdrawal.
- Exchange a synthetic hybrid share and signed reply across two inboxes and two stores. Verify both files offline with bean.
- Repeat with a separate card relay, inboxes and Blossom stores on loopback. No private host or real records enter that run.
- A relay can omit events. A signature proves a key made a claim. Neither proves freshness, a person's identity or who can decrypt a file.
- Cards make the inbox public. Queries reveal timing. AUTH links a delivery key to a network address.
- Keep the call and address words. A first contact by key alone still needs a separate design for pin evidence and bean's address check.
- Requests, blocks, an open reference host and the trial with two people remain open. This build makes no release.
