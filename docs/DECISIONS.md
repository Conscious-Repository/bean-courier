# Decisions

Each choice where the scope was silent, and each decision of the owner, numbered in order. The scope is bean's `.claude/research/delivery-host-scope.md`, section 11. bean's `docs/DECISIONS.md` entries 365 and 366 hold the reasons for the host.

1. **The repository and step 1 (2026-11-29).** The owner took the ten decisions of scope section 9.6 with the words "go with god". So the repository is `bean-delivery-host`, beside bean. It has no relay framework. One secret segment of the path gates both parts. It has one setup behind a tunnel, no nginx, and plain files, not SQLite. A second upload of the same bytes by a new key starts its own 7 days. The caps are those of section 11.1. Step 1 is this repository and the whole program on loopback, each rule with its test. The module path is `github.com/Conscious-Repository/bean-delivery-host`. No repository exists on GitHub. Its creation is the owner's.

2. **The library for events (2026-11-29).** He was asked: "Which library gives the events: go-nostr 0.52.3, or the module that nak uses?" He wrote: "go-nostr 0.52.3". So the host uses `github.com/nbd-wtf/go-nostr` v0.52.3 for the parse of an event, `CheckID`, `CheckSignature` and the AUTH check of NIP-42. The socket is `github.com/coder/websocket` v1.8.15, the author's choice. The library's `CheckSignature` does not look at the `id` member. So each event passes `CheckID` first.

3. **The count of lines (2026-11-29).** The brief said: stop and ask when the relay and the file store pass 500 lines, with no tests, blank lines or comments. They came to 520: `relay.go` had 227 and `store.go` 293, imports included. He was asked: "Let the build go on at about 520 lines, with a new stop at 550?" He wrote: "Yes, go on". So the count is `relay.go` plus `store.go`, imports included, and the build stops again past 550. `since`, `until` and `limit` stay in R6, since `run.sh` asks with a limit of 1000.

4. **Choices where section 11 is silent (2026-11-29).** Each is the author's, and the owner's to overrule.
   - (a) A connection holds one key of AUTH. A later AUTH that passes replaces it. So memory per connection is bounded, and `nak` signs in once.
   - (b) A `CLOSE` gets no answer. Nothing is open after `EOSE`, so it asks for nothing. Each other label but `EVENT`, `REQ`, `AUTH` and `COUNT` gets a `NOTICE`.
   - (c) An `EVENT` that the library cannot parse gets a `NOTICE`, since an `OK` needs an id. Measured: the library refuses a member that it does not know. So a wrap with an eighth member is refused, and R12's test sends spaces, another order and an escape.
   - (d) R2 needs no count of tags. The loop takes only a `p` and an `expiration`, each once, so a third tag is refused there.
   - (e) An authorization has exactly one `t` and one `x`, for an upload and for a delete. A `server` tag passes when one of them names the host of `-public`, in any case.
   - (f) The codes of refusal. 401: an authorization. 403: a delete by another key. 404: no blob or no route. 408: a slow or cut upload. 409: another hash. 411: no length. 413: too large. 503: too many. 507: a full store.
   - (g) Go's server ends a body at its stated length, and an early end is an error. So the upload has no cap of its own on the stream. B4's guard is the check of the stated length.
   - (h) Each request outside the relay gets a read deadline of 10 seconds at the gate, and an upload moves it as it reads. Without it, a refusal whose body never comes held the connection, since Go reads what is left of a body.
   - (i) Go answers `OPTIONS *` itself, with 200. The server turns that off, so the gate answers it with 403.
   - (j) A blob is served with no `Date` header, as B5 asks for no header beyond its list. A refusal keeps Go's `Date`.
   - (k) The sweep removes a dead upload also when another key's upload of the same bytes lives.
   - (l) The answer to an upload holds the whole address with the secret, as `nak` reads it. Only a holder of the secret gets that answer.
   - (m) A blob of zero bytes is taken. Nothing in the scope refuses it, and `run.sh` sends none.
   - (n) The state folder is made with mode 0700, and each file with 0600.

5. **Each guard out once (2026-11-29).** `tools/guards.py` holds 81 guards, each with the edit that takes it out and the test that must then fail. It applies the edit, runs that test, and puts the file back. `make guards` runs it, and CI too.
   - The table of section 11 names each guard of G1 to G2, R1 to R12 and B1 to B11. Each is in the file under its rule, with more than the table names.
   - The tests of an absence are R13, B3, B13, L1 and the first half of R4. They have no guard to take out.
   - The first run found 5 guards whose tests passed without them. The test of R6 had no filter of kinds `[1]`. The test of R7 asked for no limit past the cap. The test of B1 made base64 that was the same in each alphabet. The test of B7 had no dead upload beside a live one. The test of B10 did not time the end of an upload with no progress. Each test is put right.
   - It found 2 checks that guarded nothing: a count of a wrap's tags, and the form of a name in the sweep of blobs. Both are cut.
   - It found a fault: a refused upload whose body never came held its connection for ever. 4 (h) holds the fix, with its test.
   - The last run: each of the 81 tests fails without its guard.

6. **Bean's client against the host (2026-11-29).** `tools/nak.sh` takes the functions of `examples/delivery/run.sh` from bean as they are, and runs them against the program on loopback with `nak` 0.22.3. It uses made-up keys and random bytes. What it showed:
   - `send` uploads, reads back, wraps and publishes. The descriptor of the upload is one that `nak` reads (B12).
   - A wrap as `run.sh` builds it is 1902 bytes, and its message about 1912. So the read limit of 16 KiB is more than 8 times it (R9).
   - The challenge goes out at connect. `nak req --auth` signs in with it and gets the wrap. `nak event --auth` publishes.
   - A third key gets `CLOSED: restricted` on standard error, empty output, and exit 0. The probe of `run.sh` reads that as a refusal.
   - A delete by another key gets 403, and the host still serves the blob.
   - `take_back` reads each 403 as "NOT taken back". The gate's 403 at an old address shows as "answers 403". A delete's 403 shows as "answers 200", since the blob stays.
   - An old address: `nak` prints `status 403` and exits 3. So `receive` says that the relay did not answer, as section 10.6 item 15 says.
   - A wrap that expires 7 days ahead, rounded up to the hour, is taken.

7. **The Nix flake is not built (2026-11-29).** Nix is not on the machine that wrote `flake.nix`. Its `vendorHash` is the NAR hash of the folder that `go mod vendor` wrote with Go 1.27.4. A script of the author computed it, without Nix. Nix's Go may write `vendor/modules.txt` another way, and then the first build prints the right hash. The flake has no `flake.lock` yet. The first `nix flake lock` writes it, and pins nixpkgs and so its Go. Until then the flake pins nothing, and the build is the command of the README.
