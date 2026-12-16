# The client takes hybrid addresses: both kinds pinned, and a hybrid pin never sends a classical package

- **Date:** 2026-12-14
- **Asked by:** the owner, 2026-12-14. He adopted a revised 0.9 (bean's DECISIONS 376), and then asked for a plan: "Yes, write plan".
- **Written by:** an assistant, from `origin/main` at `d5b424d`, and from a design scope that three reviewers read twice.
- **Project:** bean-courier
- **Agent:** agy
- **Model:** opus
- **Effort:** high
- **Owns:** C1: cmd/bean-deliver/, tools/guards.py, docs/; C2: cmd/bean-deliver/, tools/guards.py, docs/, README.md
- **Beside it:** bean's part is the plan `docs/plans/2026-12-14-hybrid-encryption.md` in `Conscious-Repository/bean`. This plan needs nothing of it, and can run first.

## Desired end state

`bean-deliver` holds a reader address of either kind: in a contact file, in a pin, on a card and in `list`. It says which kind each one is. `send` takes a package sealed either way. For a contact whose pin holds a hybrid address, `send` refuses a classical package. The client still does not import `age`. The host's program does not change, and nothing on its wire changes.

## What we are not doing

- No change to `relay.go`, `store.go` or any file of the host.
- No import of `filippo.io/age` in the client. It holds a delivery key and talks to the network.
- No new version of a card. A card stays `{"v":0,"address":"..."}`.
- No new command. A pin moves as today: the person removes its file, and runs `contact add` again.
- No second prompt in `send`, and no display of a refused card in `card find`.
- No proof that the key inside a hybrid address is a good ML-KEM key. bean proves that at the seal.
- No publication to a relay off loopback. Whether a public relay takes a card of about 2.2 KB is the owner's trial.
- The store in the notice, a route on a card, a list of requests. Those are later builds.

## Current state

Read in `origin/main` at `d5b424d`. A run reads each place again before it changes it.

- `recipient()` in `cmd/bean-deliver/card.go:38` decodes with `bech32.DecodeGeneric`, which stops at 90 characters. It wants the prefix `age` and 32 bytes.
- `ageForm` in `strict.go:154` is `^age1[0-9a-z]{1,200}$`, with no checksum. `me`, contact files, pins, `card find` and `list` use it.
- `maxNotice` in `strict.go:241` is 512. A contact file and a notice share it. `contact add` reads with it (`commands.go:217`).
- `twoLines` in `sealed.go:52` reads at most 4096 bytes. A pin is a clear line with the address, and a sealed line with it again.
- `contact add` refuses a delivery key that is pinned already (`commands.go:249`).
- `readPackage` in `send.go:211` wants the file to start with the `age` header and then `-> X25519 `. It counts no stanzas, and never looks at the pin.
- `tools/guards.py:239` holds that line of `send.go`, under the name "C S5 the X25519 stanza".
- The bech32 library is `github.com/btcsuite/btcd/btcutil` v1.1.5. `key.go:36` already calls its `DecodeNoLimit`.

The two kinds, by the numbers:

- A classical address: prefix `age`, 32 bytes, 62 characters, stanza `-> X25519 `.
- A hybrid address: prefix `age1pq`, 1216 bytes, 1959 characters, stanza `-> mlkem768x25519 `.
- A contact file with a hybrid address has about 2057 characters. A pin has about 5.6 KB. A hybrid header has about 1650 bytes.

## Rules for a run

- No run reads a real log, or a folder of a person's client. Keys, contacts and packages in a test are made up.
- If a run starts bean, it starts it with `env -u BEAN_DIR` and a scratch folder after `-dir`.
- No run publishes to a relay that is not on loopback.
- No run tags or releases. Each is the owner's word.
- One phase is one branch from `main`, with a new entry of `docs/DECISIONS.md` in the same commit.
- A lane lands a phase by itself, once its checks pass on the exact commit and the manual checks are made (DECISIONS 28). The owner's start of the lane is his word for that merge.
- Until the runner pushes a branch first, CI runs after the land. A red CI on `main` is mended or reverted before the next phase, and before any tag.
- Outside a lane, a phase is a pull request, and it merges only when the owner asks.
- Before the push: `make check`, and the whole of `make guards`. `tools/guards.py` edits the tree in place, so run it only where no other run works.
- The client is a module of its own. Its tests run from `cmd/bean-deliver`.
- The documents keep the house style. `make prose` reads this folder too.
- A document names no person, no lab and no host.

## Approach

1. **One strict check of an address.** The text has at most 1959 characters. It decodes with `bech32.DecodeNoLimit`, and encodes back with `bech32.Encode` to the very same text. That round trip is the only bar to bech32m and to upper case. The result is one of exactly two pairs: prefix `age` with 32 bytes, or prefix `age1pq` with 1216 bytes. The same function says the kind. `recipient()`, `me`, the kind that is shown, and the guard of `send` all use it. `ageForm` grows to 1959 characters, and stays a first, loose test.
2. **The caps, by the numbers.** A contact file gets a cap of its own, of 2300 characters, and `contact add` reads with it. The notice stays at 512. `twoLines` reads up to 8 KiB. The run finds each other cap that a hybrid address meets. The pull request lists each with its old and its new number.
3. **The kind is shown.** `contact add` and `list` say `hybrid` or `classical` beside an address.
4. **A card stays as it is.** An older client reads a hybrid card as a form that it does not read. `card find` still changes no pin.
5. **`send` reads the header as bean does.** At most 4 KiB, and exactly one stanza, of either kind.
6. **`send` guards a hybrid pin.** If the pin of the named contact holds a hybrid address and the stanza is classical, `send` refuses. It checks the kind only: a stanza names no reader. It is a hold against a slip, such as a package of an older bean.
7. **`tools/guards.py` follows `send.go`.** The line for the stanza is mended, and the check of the pin gets a line of its own.
8. **Documents.** `cmd/bean-deliver/README.md` names both kinds, and the way to move a pin. The entry of `docs/DECISIONS.md` says what was built.

The words of `send`, for a hybrid pin and a classical package:

```
nothing was sent: your pin for <name> holds a new address, and this package is sealed the old way. Seal it again to the new address. If <name> truly went back to an old address, remove the pin, and pin again with the words by voice.
```

Test data: a test makes a hybrid address from 1216 made-up bytes. A fixture of a real hybrid header comes from the plain `age` program, v1.3.0 or later, over made-up bytes. The pull request says how to make it again.

## Phases

A phase is done when its automated checks pass on the exact head, and its manual checks are made.

| Phase | What | Automated checks | Manual checks | Status |
| --- | --- | --- | --- | --- |
| C1 | **The client holds both kinds of address:** items 1 to 4 of the approach. `send` does not change yet. | New tests, by these names. `TestAddressKindTakesTwoForms`. `TestAddressKindRefusesBech32m`. `TestAddressKindRefusesUpperCase`. `TestAddressKindRefusesOtherLengths`. `TestContactFileHoldsAHybridAddress`. `TestNoticeStaysAt512`. `TestPinHoldsAHybridAddress`. `TestListShowsTheKind`. `TestCardCarriesAHybridAddress`, on loopback. `TestFindNeverMovesAHybridPin`. `go list -deps ./...` in the client names no `filippo.io/age`. `make check` and `make guards` pass. CI passes on the exact head. | A reviewer of another model than the writer reads the diff against the three lists of bean's audit skill. | [merged](https://github.com/Conscious-Repository/bean-courier/pull/15) and released in `cmd/bean-deliver/v0.3.0` |
| C2 | **`send` takes either stanza, and guards a hybrid pin:** items 5 to 8 of the approach. | New tests, by these names. `TestSendTakesEitherStanza`. `TestSendRefusesTwoStanzas`. `TestSendRefusesAClassicalPackageForAHybridPin`. `TestSendToAClassicalPinIsAsBefore`. `make guards` takes out the check of the stanza and the check of the pin, and sees a test fail for each. `make check` passes. CI passes on the exact head. | A reviewer of another model than the writer reads the diff, as in C1. The owner reads the words of the refusal. After the land, the tag `cmd/bean-deliver/v0.3.0` is the owner's word. | [merged](https://github.com/Conscious-Repository/bean-courier/pull/16) and released in `cmd/bean-deliver/v0.3.0` |

## Rollback

A revert takes a phase back. Before the tag, no person has the change. After the tag, a person who pinned a hybrid address keeps a pin that an older client does not read. That person installs the new client again, or removes the pin.

## Concepts added or retired

- Added: the kind of an address, `hybrid` or `classical`. A cap of its own for a contact file.
- Retired: "an address has 62 characters" in the client. The one cap of 512 for a contact file and a notice.

## Weaknesses that stay

- The guard of `send` holds a slip only. A person can remove a pin and pin a classical address, by their own act.
- A person who sends the file another way meets no guard of the client.
- The strict check proves the form of an address, and not the key inside.
- No run has shown that a public relay takes a card of about 2.2 KB.

## Where the design comes from

The same scope as bean's plan, written on 2026-12-14, with two audit laps of three new reviewers each. All three seats chose a check with no import of `age`, and a card that stays `v:0`. No third lap read the last form of the scope. So each phase gets a reader of another model before it lands.
