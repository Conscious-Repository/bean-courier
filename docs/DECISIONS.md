# Decisions

Each choice where the scope was silent, and each decision of the owner, numbered in order. The scope is bean's `.claude/research/delivery-host-scope.md`, section 11. bean's `docs/DECISIONS.md` entries 365 and 366 hold the reasons for the host.

1. *Narrowed by 11 (the name is `bean-courier`) and 15 (public now).* **The repository and step 1 (2026-11-29).** The owner took the ten decisions of scope section 9.6 with the words "go with god". So the repository is `bean-delivery-host`, beside bean. It has no relay framework. One secret segment of the path gates both parts. It has one setup behind a tunnel, no nginx, and plain files, not SQLite. A second upload of the same bytes by a new key starts its own 7 days. The caps are those of section 11.1. Step 1 is this repository and the whole program on loopback, each rule with its test. The module path is `github.com/Conscious-Repository/bean-delivery-host`. No repository exists on GitHub. Its creation is the owner's.

2. **The library for events (2026-11-29).** He was asked: "Which library gives the events: go-nostr 0.52.3, or the module that nak uses?" He wrote: "go-nostr 0.52.3". So the host uses `github.com/nbd-wtf/go-nostr` v0.52.3 for the parse of an event, `CheckID`, `CheckSignature` and the AUTH check of NIP-42. The socket is `github.com/coder/websocket` v1.8.15, the author's choice. The library's `CheckSignature` does not look at the `id` member. So each event passes `CheckID` first.

3. *Narrowed by 14 (the stop is 560).* **The count of lines (2026-11-29).** The brief said: stop and ask when the relay and the file store pass 500 lines, with no tests, blank lines or comments. They came to 520: `relay.go` had 227 and `store.go` 293, imports included. He was asked: "Let the build go on at about 520 lines, with a new stop at 550?" He wrote: "Yes, go on". So the count is `relay.go` plus `store.go`, imports included, and the build stops again past 550. `since`, `until` and `limit` stay in R6, since `run.sh` asks with a limit of 1000.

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

5. **Each guard out once (2026-11-29).** `tools/guards.py` holds 92 guards after the audit of entry 8, each with the edit that takes it out and the test that must then fail. It applies the edit, runs that test, and puts the file back. `make guards` runs it, and CI too.
   - The table of section 11 names each guard of G1 to G2, R1 to R12 and B1 to B11. Each is in the file under its rule, with more than the table names.
   - The tests of an absence are R13, B3, B13, L1 and the first half of R4. They have no guard to take out.
   - The first run found 5 guards whose tests passed without them. The test of R6 had no filter of kinds `[1]`. The test of R7 asked for no limit past the cap. The test of B1 made base64 that was the same in each alphabet. The test of B7 had no dead upload beside a live one. The test of B10 did not time the end of an upload with no progress. Each test is put right.
   - It found 2 checks that guarded nothing: a count of a wrap's tags, and the form of a name in the sweep of blobs. Both are cut.
   - It found a fault: a refused upload whose body never came held its connection for ever. 4 (h) holds the fix, with its test.
   - The last run: each of the 92 tests fails without its guard.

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

8. **The audit of step 1 (2026-11-29).** Three new reviewers on `sonnet`, one for each paragon, read the whole first commit. Each attacked a build of its own on loopback ports of its own. All three said merge with changes. The author checked each finding against the code or by a test before acting on it.
   - **Linus.** Must-fix: R2 took a third tag. An expiration of `0` did not fill the slot, so `0` and a second expiration both passed. Should-fix: a fetch had no write deadline, and `go.mod` was not tidy.
   - **Satoshi.** Must-fix: uploads on record had no cap, so a holder of the secret could fill the disk with files of tiny blobs. Must-fix: a request read every wrap of its reader into memory before the limit. At the cap of wraps, 64 sockets could take gigabytes. Should-fix: R2, as Linus. A request to the relay's path that was not an upgrade, with a body that never came, held its connection.
   - **buildtall.** No must-fix. The README's checks put the secret on a command line, against its own rule. The end of TLS must pass `Content-Length`. The command that made the secret left `umask` set, and the file could be committed. The lifetime of a blob was said wrong. A second program could take the same state folder, and the folder could be open to others.
   - What changed. An expiration is more than 0. A fetch ends after 30 seconds with no bytes taken, and 30 minutes in all, as an upload does. At most 10 000 uploads are on record. A request reads only the times of its reader's wraps, then reads and sends each wrap that it answers, with no lock. A failed upgrade sets a read deadline of now. The program locks its state folder, and refuses one that others can read. It refuses a secret file that others can read. A second delete gets 404. A `COUNT` with no id gets a `NOTICE`. Each change has its test and its guard in `tools/guards.py`.
   - The docs. The checks read the address through `curl -K -`. The README names a sixth duty of the end of TLS, and a check for the upgrade. It names the toolchain, and how to get the commit and the hash. It says what a holder of the secret can hold. The peer's README says what `nak` and a take-back print for an old address.
   - The new number, 10 000 uploads on record, is the author's. It matches the cap of wraps. The owner may overrule it.
   - Known and left. The AUTH check of the library reads the real clock, not the injected one, with 10 minutes each way. An authorization of kind 24242 may have any expiration ahead. The tunnel's operator can replay one until then, which 11.7 item 8 covers already. A holder of the secret can hold the 64 sockets with a message a minute, and the 4 uploads. Limits that are used once stay in the struct, so a test can shorten them.
   - The count of `relay.go` and `store.go` is now 545 lines, under the stop of 550.

9. **The owner's answers after step 1 (2026-11-29).** He was given six decisions, each with one recommendation. His words, in order:
   - On the cap of uploads on record: "what do paragons think?"
   - On the repository: "if this is infra others can reuse almost turnkey i'll put there." Then: "but if this is specific to this host, i'm doing it in aion".
   - On the public name: a name under the lab's domain, with a question mark.
   - On an entry in bean's DECISIONS: "defer to paragons".
   - On step 3: "yes".
   - On the two choices of entry 4 (a) and (b): "go with God".

   What follows from them.
   - The cap of 10 000 uploads on record stays until he answers what the paragons think.
   - Where the repository lives waits for his answer. The program reads no path or name of his own servers.
   - As in bean, the public name stays out of this repository's text until the public statement.
   - An entry in bean's DECISIONS goes to the paragons. Their rule is that each decision is written down, with its reason. bean's pull request 97 writes entry 367, and its merge is his.
   - Step 3 starts in a session of its own. It writes the NixOS module, the example file of the virtual machine, the start script and a NixOS test.
   - Step 3 needs a machine with Nix to build and test.
   - The two choices of entry 4 (a) and (b) stay: a later AUTH replaces an earlier one, and a `CLOSE` gets no answer.

10. *Narrowed by 11 (the name is `bean-courier`).* **Where it lives (2026-11-29).** He was asked: "Put the program in Conscious-Repository, and your own deployment in aion?" He answered: "Yes, split it".
   - This repository holds what another operator can reuse: the program, its tests and tools, and the generic part of step 3.
   - The generic part of step 3 is the NixOS module, the example file of the virtual machine, the start script and a NixOS test. The example builds from this repository alone.
   - His own deployment lives in aion: the pins, the tunnel, the public name and the paths of his host.
   - Its home on GitHub is `Conscious-Repository/bean-delivery-host`, the module path already. He makes the repository and pushes. It stays private until he says otherwise.

11. **The name is `bean-courier` (2026-11-29).** He wrote: "rename bean-courier". So the repository, the folder, the module path, the program and the flake take that name. The module path is `github.com/Conscious-Repository/bean-courier`, and so is its home on GitHub. Entries 1 to 10 keep the old name, `bean-delivery-host`, as history.

12. **Where AION runs it, and what step 3 is (2026-11-29).** He was told: the courier is AION infrastructure, so it belongs on the lab's shared box, run as stele runs. He was asked: "Run the courier on lab-apps the way stele runs?" He answered: "Yes, like stele".
   - It narrows section 11.5 of the scope. The NixOS module, the example file of the virtual machine and the NixOS test wait for a second real case. The shared box is not NixOS.
   - Step 3 is then the pattern of stele. A systemd unit with a user of its own and no capabilities. A read-only folder for each release, named by its commit. A drop-in that names the live release. A script that releases, checks, and goes back. A tunnel of its own.
   - The flake builds the program that a release puts live. The public statement names the commit and the hash of that build.
   - The generic part lives here: the unit, the release script and the steps of the README. AION's deployment lives in aion: the tunnel, the name and the record of each release.
   - The cost. Each teammate with root on the shared box can read what the courier holds. So can the operator of the machine under it. That is the secret, the readers' delivery keys, the upload keys and the sealed bytes. So they can tie a sender to a reader. The seal still protects each package. Item 1 of the public statement names them.
   - A release needs sudo on the shared box. It is the owner's act, as for stele.

13. **Step 3, built and tried on a lab machine (2026-11-29).** The work ran on metis, a machine of the owner with Nix 2.35 and KVM, in a scratch folder. It touched no running service there.
   - **The flake.** The first `nix build` took the `vendorHash` of entry 7, computed without Nix. `flake.lock` pins `nixos-unstable` at `e713fda`, whose Go is 1.27.4, the toolchain of `go.mod`. `nixos-25.11` had Go 1.25.10, and its support has ended. A `--rebuild` gave the same bytes.
   - **No time of access.** The shared box mounts `/var/lib` and `/srv` with `relatime`, so a read could move a file's time of access. Section 11.1 asks for none. On Linux the program now reads each blob and each wrap with `O_NOATIME`. A test on Linux holds it, and its guard runs there.
   - **The count.** `O_NOATIME` added lines. A field of the store, a count of blobs that nothing read, is cut. `relay.go` plus `store.go` is 550, at the stop and not past it.
   - **The unit.** `deploy/bean-courier.service` follows stele's unit, with more hardening. `systemd-analyze security` rates it 1.3. The state folder is made by systemd, mode 0700, for the service's own user.
   - **The secret.** systemd 255 gives a credential mode 0440, owned by root, with an ACL for the service's user. The check of entry 8 refused that. It now refuses a file that every user can read.
   - **The release script.** `deploy/release.sh` builds with Nix, stages a read-only folder, checks the hash on the server, switches the drop-in and checks for 403. A failed `curl` made it stop with no words. Each step now says why it stops.
   - **The trial.** A unit of its own, under `/run/systemd/system`, ran the release on metis. `/run` is `noexec` on Ubuntu, so the program could not run from there. Releases went under `/srv`. The real `nak` 0.22.3 then went through the unit by a forwarded port. It did an upload, a fetch of the same bytes, a wrap, the reader's request and a third key's. It also did a delete by another key and the uploader's delete. Each answer was as the rules say.
   - **A test of a slow fetch.** The test of entry 8 held on macOS only. On Linux the buffers of a socket took the whole blob. The test now uses `net.Pipe`, which holds no buffer on any system.
   - **CI.** A job of its own builds with Nix, builds again to compare, and prints the hash. `install-nix-action` is v31.11.4, named by its commit.
   - Not done here: a release on the shared box, which is the owner's act, and the tunnel and the name, which live in aion. CI has not run, since nothing is pushed.

14. **The audit of step 3, and the stop at 560 (2026-11-29).** Three new reviewers on `sonnet` read `82ac3c9..a403c57`, one for each paragon. Each worked on a clone of its own, with stubs for what a Mac lacks. All three said merge with changes. The author checked each finding before acting on it.
   - **Linus.** Must-fix: the guard of B5 for the form of a name looked for a line that had changed, so `make guards` failed. Should-fix: a stage that failed half way left an empty folder, and every later run stopped at it. The script built for the machine that ran it, so a Mac would stage a program for a Mac.
   - **Satoshi.** Must-fix: the script checked a path, not what runs. A folder that others can write passed, and so did a file swapped after the check. Must-fix: any process that answered 403 on the port passed the check of the loopback. Must-fix: a fetch moved the time of access of two folders, `uploads/<hash>` and `wraps/<p>`. Their names are a hash and a reader's key. Should-fix: the check of the secret file let a group read it everywhere, not only in systemd's folder.
   - **buildtall.** Must-fix: the same stage that could not be tried again, and the same build for the wrong system. Should-fix: a rerun of a broken release said that it was live, and the script stopped with no words for a missing tool. A missing secret file was called a file that others can read. The README did not say what the script needs, where the unit comes from, or how to read the secret on a server.
   - What changed in `deploy/release.sh`. It checks its tools and sudo first, and reads `COURIER_LISTEN` before anything changes. It builds for `x86_64-linux`, or `COURIER_SYSTEM`. It stages into a folder of its own and moves it into place last. It refuses a folder that is not root's alone and read-only. After the restart it hashes the program of the running process, `/proc/<pid>/exe`, against the build, and checks that this process holds the port. A commit that is live is checked again.
   - What changed in the program. Both folders of a fetch are read with `O_NOATIME`, and the test on Linux checks them. A group may read the secret file only in systemd's folder of credentials. Under systemd the program takes the secret and the state folder from its environment, so the drop-in passes neither.
   - **The stop.** The fix of the folders took `relay.go` plus `store.go` to 559 lines, and one cut brought it to 555. He was given two ways: keep `O_NOATIME` and raise the stop to 560, or drop it and mount the state folder with `noatime`. He wrote: "common sense that adheres to our values". The author took the first. Satoshi decides what a line may claim, and only the code holds the claim wherever it runs. The operator keeps one step fewer. `make check` now fails past 560.
   - Known and left. `O_NOATIME` fails with `EPERM` on a file that the process does not own. At each start, systemd gives the state folder to the service's user, so that does not arise under the unit. A failed step 3 leaves the new drop-in in place, and the message names the commit to go back to.
   - The trial again, on metis, then removed. The release of `96b438c` passed with each new check. It refused a squatter on the port while the unit was down, and a release folder that others could write. It went forward to `f7493c9` and back. The real `nak` then went through the unit as before. Each of 95 guards failed its test on Linux, and each of 93 on macOS, where 2 are for Linux only.
   - A release from before `96b438c` needs `-secret-file` and `-state`, which the new drop-in leaves out. So a rollback does not cross that commit. No release on the shared box is older.

15. **The repository is public (2026-11-29).** He made it on GitHub, private, and pushed. CI did not start: GitHub refused the jobs of a private repository for the account's billing. He was told the two ways, and asked: "Make bean-courier public now, so CI runs free?" He answered: "Yes, make it public". So entry 1's "public later" is now. Anyone can rebuild a commit and check the hash that a public statement names. The repository holds made-up secrets only, and no name or path of the lab.
   - Then, two machines. metis built commit `989a741` from the public repository, and CI built it on a runner of GitHub. Both gave SHA-256 `62c4c1b1535ba584cf09a5f72321bbb645c78da64fd933738b0f320b37798cb6`. It is the program of `96b438c` too, since no Go code changed after it.

16. *Narrowed by 17 (`send` takes only a file that starts as a package sealed to an address does, and a key is pinned once). Narrowed by 18 (lap two).* **The delivery client, lap one (2026-11-30).** bean's scope of the client holds the design and two laps of audit. The planning session reports his word on the place: "Yes, in bean-courier". For the other questions he wrote "questions and answer as paragons then proceed", and three reviewers answered them. Then he wrote "Start the build".
   - **Where it lives.** In `cmd/bean-deliver/`, a Go module of its own. Its path is the host's, with `/cmd/bean-deliver` after it. The root's `go.mod` and `go.sum` stay the same bytes, and so does the host's program.
   - **Why here.** The client and the host still change together: the receipt, the delete by the reader, a third probe. No stable interface lies between them yet. The day a second host or a second client appears is the day to split.
   - Neither program links the other, since Go lets no package import a `package main`. The program that holds a key and the program that faces the network stay two.
   - **What lap one built.** The commands `init`, `host`, `me`, `contact add`, `send` and `receive`. The delivery key in NIP-49, written at work factor 18 and read to 20, its form held before the library reads it.
   - It also built the sealed lines of `host` and of each pin, and the address in its one form. One strict reader reads the five JSON forms. The three layers of a wrap are the client's own code on `nip44`.
   - The blob calls are on `net/http`. One transport serves the relay and the blob store: `https` and `wss` only, no proxy, no redirect.
   - **What its test shows.** It builds the host from the root, and runs it on loopback behind an end of TLS that it makes. Two made-up people run `init` to `receive`, one package of random bytes each way.
   - Each file that `receive` wrote has the right SHA-256. The host took the wrap with an expiration on both layers, the upload with a `server` tag with no port, and the AUTH.
   - No line of output, no prompt and no line of the host's log holds the secret. The test runs in about two seconds under the race detector.
   - **Guards taken out by hand.** The ceiling of 20, the length of the key string, and the clear line of the host file. Also the name in a pin, and the check for UTF-8. Each test failed.
   - The guard against a member twice did not fail its test at first. A form that counts its members refused the member already. The reader's own test now holds it.
   - **Where it left the scope.** Each is the author's, and the owner's to overrule.
   - (a) The key string is held to its form before any prompt, not only before the passphrase. `host` asks for the address first.
   - (b) The sealed line of a pin holds its name too. So a pin moved to another name is refused.
   - (c) A rumor must have no tags. The scope asks for five members and the kind only. Trial 1 sends none.
   - (d) The address in a contact file is `age1` and letters and digits in lower case, so that it is safe to print. The scope checks nothing about it.
   - (e) The authorization of an upload expires 10 minutes after it is made. The scope is silent on it.
   - (f) A test writes a key at work factor 4, through a field that `main` leaves at 18. No flag, variable or file reaches it.
   - (g) `receive` skips a wrap that is on `seen-wraps`, and writes both lists. It reads `seen-shares` for nothing yet.
   - **Where the scope and the host's code differ.** Nowhere that the client touches. The AUTH, the wrap's tags and bounds, the `server` tag and the length of an upload are as section 2.2 of the scope says.
   - **Left for lap two.** Each row of 3.4 to 3.6 and 3.11 with its own words and its test, and the tests on recorded exchanges. Also `take-back`, `list`, `help` and `init -plain`.
   - A send of lap one takes any file of 1 byte to 64 MiB, so that its test can send random bytes. Its README says to send no real package with it yet.
   - **The flake.** The machine of the build has no Nix. CI's Nix job failed at the first push: it tried to build the client from the host's module. The flake now has `subPackages = [ "." ]`, and builds the host only. Nix does not build the client.
   - A follow-up: an entry in bean's DECISIONS for his words on the place, and for the answers of the reviewers.

17. *Narrowed by 18 (what was left for lap two is built, and each guard with no test has one or a reason).* **The audit of lap one (2026-11-30).** He wrote: "lap one, make any changes you uncover, then merge it and then we'll do lap two?" That is his word for this audit, its changes, and the merge after CI passes on the head. There were three laps. Each had three new reviewers on `sonnet`, one for each paragon. Each built both programs in a clone of its own, and ran them on loopback.
   - **The first lap** read `bcf1079..21a7af0`. All three said yes with changes.
   - Linus: no must-fix. It took out 75 guards, one at a time, and most left every test green. `send` took any file, and `receive` hid its causes.
   - Satoshi: no must-fix. It could not break a guard: hostile wraps, a redirect, a long body and plain `http` were all refused. The tests held almost none of those guards. The clear line of the host file reached the prompt with no check.
   - buildtall: one must-fix. `send` uploaded a plain text, and the target of a link, and said `sent`.
   - **The second lap** read `bcf1079..d37741f`, with the changes of the first. All three said yes with changes again.
   - Satoshi: one must-fix. `receive` prints a command for the person to paste, and the name of the out folder went into it with no check. A folder named by a turned assistant could hold a command of its own.
   - buildtall: one must-fix. The README's second line to leave put the delivery key on a command line, and did not say so.
   - Linus: no must-fix. This entry said that one table holds each check of `openWrap`, and two checks had no row. The read-back of `send` had no test.
   - **The third lap** read `bcf1079..84216fd`. All three said yes with changes, and none had a must-fix.
   - Satoshi played a hostile blob host with eight kinds of answer, and each was refused. It found that `-out a/../-x` passed the rule for a name. Linus and Satoshi named guards with no test that this entry did not list.
   - buildtall walked the path as two people. `host` wrote over an address with no question. `send` and `receive` asked for the passphrase, and only then said that no host is on record.
   - The changes after the third lap are small, and no lap read them. The author of this entry read them against the three lists.
   - **What changed in `send`.** It takes a file, and no link, folder or device. The file starts as an age file does, and its first stanza is X25519. It reads the first two lines for that, and not the rest. These are rows S3 to S5 of the scope, brought forward from lap two. Each refusal comes before any prompt, and before a line in `uploads`.
   - **What changed in `receive`.** The name of the out folder holds only letters, digits and `. _ / + @ -`, with no `-` first. The name as given and the cleaned name both hold to it. That is row R1, with the rule of trial 1.
   - A `seen-wraps` whose last line has no end stops it before the prompt. Before, such a file read as an empty list, and every notice was fetched again.
   - **What changed in `host`.** It writes over no address on record, as no command of the client writes over a file. It refuses before any prompt, and says to move the file away. `send` and `receive` say that no host is on record before they ask for the passphrase.
   - **What changed in `contact add`.** It refuses a delivery key that a pin holds already. It refuses the person's own before any prompt. With two pins of one key, `receive` named either of them in the printed check.
   - A contacts folder that does not read stops a command, and no longer reads as no pins. A contact file with the line ends of Windows, or with empty lines after it, is read.
   - **What a line may hold.** The clear line of the host file shows only in the base form of an address. Every name that the client prints goes through one guard, which shows a `?` for each rune that does not print. Before, a hand on the folder, or the name of a file, could put an escape code before the prompt for the passphrase.
   - **Tests.** One table of hostile wraps holds the checks of `openWrap`, but for the cap on a layer after it opens. Others hold the hash and the size of a fetch, the redirect, `https` only, and the read to the size plus one. One holds the link that writes over no file.
   - A made-up blob host takes an upload and serves other bytes. `send` then sends no notice, and its line in `uploads` is there. A made-up relay answers `OK false`, and `send` does not say `sent`.
   - In the test of the path, a third made-up person sends to a reader who has not pinned them. Nothing of that package is fetched.
   - Smaller tests hold the secret's place in a line, the whole hour of an expiration, and a file in `contacts` with another kind of name.
   - **Guards taken out.** 52 in the three rounds, each by hand, and each with a test that then failed. The author of this entry took four out again. They are the hash of a fetch, the pinned key, the name of the out folder, and the host on record.
   - The second and third laps took out guards of their own choice. No guard on an earlier round's list survived there.
   - Three guards fail no test alone. `os.SameFile` in `send` catches a swap between the look and the open, and no test stages one. The count of a wrap's tags is held only together with the rule after it. The second check of the person's own key repeats one that `openKey` makes.
   - **The docs.** The README opens with what this build is for, and why it is not for a real package. It gives the order of the steps, and says which of them the person runs in bean. It says that `send` reads only the first two lines of a file. A file that starts right and goes on in clear passes.
   - It gives the build line that builds the same bytes. Three folders gave one SHA-256 on macOS, from the working tree and not from a commit.
   - To leave, it gives two `nak` lines that ask for the passphrase at the terminal. It says what each prints, and which other forms show a secret to the machine.
   - It says what `init` does to a folder that is there already, and that the client does not build for js/wasm. PEER.md says that its section on failures is about trial 1's script.
   - **Known and left, for lap two.** `receive` exits 0 with one count for every cause: a folder with no write, a file that is there already, a 404. A package sent twice is fetched again on each run, until its notice expires. So is one whose file was written before a stop, with no line in `seen-wraps`.
   - A failed upload leaves its line in `uploads`, and no command takes a package back. A wrong share id gets words that speak of the size too. `me` takes an address with no check of its checksum. The usage words do not say that `-dir` comes first.
   - `seen-wraps` loses no line yet. `receive` stops when that file passes 16 MiB.
   - Three that the scope does not name. On a disk that folds case, `send Bob` after `contact add bob` says to remove a good pin. `os.Link` fails in a folder with no hard links, and then no package is written. A stop of `init` between its two files leaves a key that no command takes.
   - No test holds these guards yet: the limit of a read on the socket, the port, and the 1000 notices of one answer. Nor these: the least version of TLS, no proxy, no roots from a file, and the time to wait for a header. Nor these: the public half against `delivery.pub`, a name that is taken, and the cap on a layer after it opens.
   - Nor these, from the third lap: a tag of two members, the five fields of a pin, and the first byte of the key. Nor these: the id of a subscription, the members of an `EVENT`, and the refusal of an `AUTH`. Nor the look for a pin before `send` asks, and the key file that goes after a failed `init`.
   - Lap two takes each guard out once, as the scope says.
   - **Left as it is.** `seen-shares` is written and not read yet (16 (g)). Linus would cut it, and the scope keeps it. `uploads` holds each key in clear, and the README says so. CI runs no `govulncheck`, for the host or for the client.
   - Nix does not build the client, and no hash of it is published. A line that the client adds to a file follows a link of that name. The guard for names lets through a rune that prints and looks like another. The first 16 digits of a key are 64 bits.
   - The test of the path asks for a free port, closes it, and gives it to the host. Another process could take it between the two.

18. *Narrowed by 19 (a failed upload keeps its line on any answer but a 404, (g) is changed, and the guards are counted again).* **The delivery client, lap two (2026-11-30).** The planning session reports his word: "Start lap two". That is his word for the build on a branch, and for no push, merge or release.
   - **What it built in `send`.** S1 finds a pin by its name as it is written, so `send Bob` after `contact add bob` says that no such contact is pinned. S2 has its own words.
   - S6 refuses an empty file and one past 64 MiB by their size, before the read. Each refusal before the upload comes before any prompt and before a line in `uploads`.
   - S11: an upload that never reached the host takes its line out again. So does one that the host answered, if the host then does not serve the hash.
   - If the host serves the hash after a failed upload, the line stays. If the host does not answer, what it holds is not known, and the line stays too.
   - S12 and S13: other bytes at the read-back, or a relay that refuses the notice, take that one upload back with its own key. The line goes only on a 404.
   - A notice that went out with no answer is not known. Its line stays, and no take-back runs. Each failure that leaves a line prints `bean-deliver take-back <sha256>`.
   - **`take-back`.** T1 to T6: a delete with the key of each upload of that hash, each answer shown, then a fetch. Only a 404 ends it, and only then do the lines go.
   - **What it built in `receive`.** Each refusal has its class and its count, and nothing of a refused notice is printed. `receive` then exits 1.
   - A wrap whose id holds goes on `seen-wraps` when it does not open, is not well formed, or is forged. A stranger's wrap and an expired one stay off.
   - R3, R5 and R6 have their words: the gate's 403, a refused AUTH with its two causes, and the code for a restart. R8 says that more may wait.
   - R22: a share seen before is refused, and the words name the line of `seen-shares` to remove. R23 says what waits before the first fetch.
   - R28 looks at the file's name before the fetch. A file of the notice's bytes is an end, with no request. A file of other bytes is not, and its words say to move it.
   - A line of `seen-wraps` goes at its expiration, or 8 days after it was added. A list past 16 MiB stops the command, with words that say to move it away.
   - **The three faults that the scope does not name.** A name of a pin taken in another letter case is taken. A folder with no hard links gets the file under its name, over no file.
   - `init` writes `delivery.pub` first, and the key last. A public half with no key stops the next `init`, with words that say to move it.
   - **The other commands.** `init -plain` makes `delivery.nsec` after the person types the word `plain`. Then `send`, `receive` and `take-back` ask nothing, and each second line is in clear.
   - `list` shows the kind of key, the clear lines, the uploads with their time left, the shares seen and the build's commit. It shows no key of an upload.
   - `help` prints the rules of the scope's section 5. The usage words say that `-dir` comes first, and `-dir` after the command is refused.
   - **The network.** N7 moved into `run`, so that a test sees it. The relay's words for each end are the client's own. The timeouts are a field of `env`.
   - **What its tests show.** A made-up host plays a blob store and a relay on one address, and misbehaves on demand. It holds each row above with its own words.
   - Recorded frames and answers in `testdata` play an outage, a timeout, a replay and each refusal of the relay. The keys are made up, and the clock is the recording's.
   - The test of the path now also takes a package back through the host. The client's tests pass under `-race -count=3`, in about a minute here.
   - **Each guard taken out.** `tools/guards.py` now holds 102 guards of the client, each with its edit and its test. `make guards` takes each out, and each test fails.
   - That holds each guard that entry 17 named with no test, but four. Each of the four is below.
   - Two fail no test alone. `os.SameFile` in `send` catches a swap between the look and the open, and no test stages one.
   - The one `p` tag of a wrap is held only together with the count of its tags. Both stay.
   - Two were cut, since no test could fail without them. A layer that opens is shorter than its wrap, so its own cap of 64 KiB never bit.
   - The second check of the person's own key at `contact add` repeated `delivery.pub`, which `openKey` holds to the key.
   - Three limits of time first failed no test alone: a header, TLS and no progress. Each has a test now where no other limit stands behind it.
   - The least version of TLS is held by a test that reads the transport, as N2 is. Go's own floor for a client is 1.2 too.
   - **Where it left the scope.** Each is the author's, and the owner's to overrule.
   - (a) `receive` exits 1 when any notice was refused or not fetched. The scope's 3.3 says exit 0 for a whole answer. The brief and entry 17 asked for a code that says something failed.
   - (b) A notice that went out with no answer is not taken back, as 3.11 says for a timeout. S13 says to take back when the relay does not take it.
   - (c) After a failed upload with no answer to the fetch, the line stays. S11 says that it goes when the host does not serve the hash.
   - (d) R28 reads the bytes of a file of that name. The scope makes any file of that name an end.
   - (e) A test shortens the timeouts through `env`. The scope says that a test passes other roots, and nothing else.
   - (f) After `init -plain`, `host` and each pin keep two lines, the second in clear. The scope says plain files, and no more.
   - (g) A share seen before counts as a refusal for the exit. A file there with the same bytes does not.
   - **What is not built or not checked.** Nothing ran on Linux. The flake was not built: no Nix here. No real terminal ran a prompt: each test gives its answers to `run`.
   - The limit of 10 seconds to connect has no test: on loopback a connection is made at once. A review reads it.
   - `me` still takes an address with no check of its checksum, as the scope's 3.7 says. CI still runs no `govulncheck`.
   - **The cross test with trial 1.** `make cross` runs it, outside CI, since it needs `nak` and bean's `run.sh`. It takes `run.sh`'s functions as they are, as `tools/nak.sh` does.
   - `run.sh`'s `receive` read what this client's `send` sent, and this client's `receive` read what `run.sh`'s `send` sent. Each file had the right SHA-256.
   - It ran once with nak 0.22.3, on macOS, against the host of this tree on loopback.
   - On macOS, `nak` takes no root of a test, so `run.sh` speaks plain `ws` and `http` to the host. This client speaks through a small end of TLS before it.
   - An AUTH names the address that the host gives out. So the host runs with `run.sh`'s address while `run.sh` reads and sends.
   - Then it starts again on the same state, with the address of TLS, while this client reads. Neither side was changed for the test.

19. **The audit of lap two (2026-11-30).** He wrote: "Audit lap two". That is his word for this audit and its changes, and for no push, merge or release. There were four laps. Each had three new reviewers on `sonnet`, one for each paragon. Each built the client in a clone of its own, and ran it on loopback with made-up keys.
   - **The first lap** read `9ad94ec..1f12d19`. All three said yes with changes.
   - Linus and buildtall: one must-fix, found two ways. A list that lost its last line was left as an empty file, and an empty file read as damaged. So `receive` stopped for good when the one line of `seen-wraps` went. `list` and `take-back` stopped after the last take-back.
   - Satoshi: no must-fix. A redirect, a proxy, another scheme, an escape code and a replay were all refused. Nine checks failed no test when taken out.
   - **The second lap** read `9ad94ec..d3c5cee`. All three said yes with changes.
   - buildtall: two must-fixes. `list` showed the whole id of a received share, which `receive` holds to 12 digits. The words for a torn `uploads` said to remove its last line, which may hold a key.
   - Linus: no must-fix. It followed `uploads`, `seen-wraps` and `seen-shares` through each command, and found no state that breaks a later one.
   - Satoshi: no must-fix. A change of the first lap wrote a line to `seen-shares` for a package that was not fetched. Later words then called it received. Two frames of a relay, `["OK"]` and `["AUTH"]`, had a check and no test.
   - **The third lap** read `9ad94ec..2cfdb9b`. All three said yes with changes. None found a crash, a loss or a command that breaks.
   - buildtall: three must-fixes, all words. A line of `help` read as leave for an assistant to edit `uploads`. Repairs named no one. The README said that each refusal comes before any prompt, and three did not.
   - Satoshi: one must-fix. `send` said that the host says it deletes a package after 7 days, and the host says nothing. It played a hostile relay for 150 conversations of each kind, with no crash.
   - Linus: no must-fix. It named checks with no test, as Satoshi did.
   - **The fourth lap** read `2cfdb9b..c6f136e`, with the rest to follow it. Satoshi said yes. Linus said yes with changes, and had no must-fix.
   - buildtall said yes with changes, with three must-fixes, all words. `list` named a step that `init` refuses. Two sentences of the README said more of `send` than it does.
   - The changes after the fourth lap are small, and no lap read them. The author of this entry read them against the three lists. buildtall's seat gave no plain yes in any lap.
   - **What changed in the lists.** A file of no bytes is a list of no lines. `send` reads `uploads` whole before any prompt, and refuses a torn one. Before, a new line joined a cut one, and no command could use its key.
   - For a torn `uploads`, the words say to look first. A last line of five fields gets a line end. Only a cut line goes, and its key with it.
   - **What changed in `send`.** After a failed upload, only a 404 to the fetch takes the line out. Any other answer keeps it, since it holds the only key that deletes. This narrows 18.
   - A printed `take-back` holds `-dir` and the folder, when the folder was named and its name is safe to copy. It says that it takes back each upload of that hash.
   - No line speaks for the host. The 7 days are the host's stated rule, and the words say that the host was not asked.
   - **What changed in `receive`.** 18 (g) is changed. A share seen before is no refusal when its line names the notice's hash, and that file is in the folder with those bytes. It counts as in the folder already, and the exit is 0. With another hash, or no such file, it is the refusal of R22 as before.
   - Only a fetched package goes on `seen-shares`. A file that is there with other bytes is named. A file that is there with the package's bytes gets the lines of the check.
   - The line of what waits counts by hash, and only what will be fetched. An out folder with a `..` part is refused. Each file in the out folder is hashed once in a run.
   - **What changed in `list`.** It exits 1 when a thing on record does not read. A thing that is not there is no fault. It reads `seen-wraps` too.
   - It shows 12 digits of a received share's id, and says that the whole id comes from the sender. With a key of `init -plain`, it holds `delivery.pub` to the key.
   - It counts an upload's time from the latest upload of that hash, since the host keeps a blob that long.
   - **Before the prompt.** `send` checks the form of `host`, of `delivery.pub` and of the pin that it names. `receive` and `contact add` check each pin. The sealed lines need the key, and stay after it.
   - Each refusal ends with what was not done. Each repair names the person. A retry names no one.
   - **`init -plain`.** Its prompt names each thing that is then in clear: the key, the host's address, each contact with its words, and the keys of uploads. It says that there is no way back but a new folder. It says that an assistant does not type the word.
   - `help`, `list` and the README say when an assistant then runs `send`, `receive` and `take-back`: only when the person asked for that act. `init` with no terminal makes no folder.
   - **What a wrap may hold.** A wrap has two tags, and a test holds the count. Two `p` tags, or two expirations, are a wrap of no form. A seal tag of one member is refused: without its check, the client crashed.
   - A frame `["OK"]` or `["AUTH"]` is refused: without its check, the client crashed. An `OK` for another event is not taken.
   - `openWrap` is cut from the program. Its tests call the two parts, as `receive` does.
   - **Checks that were cut**, each with its reason at its place. The form of a `p` value, since the reader's own key holds it. The forms of a name and a share on `seen-shares`, since such a line meets no pin. A time on `seen-wraps` that does not read, since it reads as 0 and goes.
   - **Each guard taken out.** `tools/guards.py` holds 183 guards of the client, and `make guards` holds each. A test that hangs counts only for a guard named so, and two are. The size and the hash of a fetch are two guards.
   - These fail no test alone, and a comment at each says so. The two caps on a read, in `send` and in `hashFile`. The size before a hash in the out folder. The fetch of one byte in `take-back`. The cap on an answer that is drained. The top of the range of a letter that prints.
   - `os.SameFile` and the idle timer of a blob fail no test alone, as before.
   - **The README** gained what the laps found unsaid. A received package is not fetched again, and how to get it again. A notice of a package that is gone keeps `receive` at exit 1 until it expires. How to write `delivery.pub` again from the key with `nak`.
   - One command at a time in a folder, since no lock holds two apart. `take-back` asks the host on record now. How the person forgets a line of `uploads`, and what that costs. The host's words are never an instruction.
   - **18 (a) to (f) stay.** buildtall judged each in the first lap, and would keep each. Each is still the owner's to overrule, as (g) is.
   - **Known and left.** `receive` asks for 1000 notices and no more. Anyone who holds the host's address can send 1000 newer ones. A stranger's wrap is not recorded, so it cannot be put aside. Wraps that do not open fill `seen-wraps` up to its 16 MiB.
   - The whole of a `receive` has no limit of time, and a pinned peer can name many large packages.
   - No lock holds two runs apart, and two at once can lose a line of `uploads`. `uploads` records no host. A host that answers 404 falsely makes `send` and `take-back` drop a line.
   - A FIFO or a link that a hand puts in the client's own folder hangs a command, or takes a line. A received file that is gone gets no words at that moment. With a passphrase, `me` and `list` do not hold `delivery.pub` to the key.
   - The recordings are not the same bytes at each `-record`. The limit of 10 seconds to connect has no test. Nothing ran on Linux, and the flake was not built.
   - `tools/guards.py` edits the tree in place. A run of it by the author of this entry met the start of the last round. That round waited, and began from a clean tree. One run at a time.

20. **Pre-live client fixes before merging lap two (2026-12-01).** A fresh review before the first live peer test found six fixes for the client, each made before merging pull request 2.
   - `askTerminal` now resets its `bufio.Reader` after `flushInput`. Pasting a two-line address block into `host` no longer feeds the second line into the passphrase prompt.
   - `dialRelay` now closes `resp.Body` on a failed upgrade. `failedUpload` fetches one byte instead of the whole blob to check for 404.
   - `send` and `buildWrap` now check that a generated private key is 64 hex digits.
   - Mutating commands now hold an exclusive non-blocking `flock` on `lock` in the client folder. Two runs can no longer race on `uploads`.
   - `receive`, `help` and the README now cover signed replies (`bean reply -for` and `bean accept -key`).
   - `cmd/bean-deliver/go.mod` updates `golang.org/x/crypto` to `v0.55.0` and `golang.org/x/sys` to `v0.47.0`. A separate workflow runs `govulncheck` on the host and the client.
   - The stale line in `cmd/bean-deliver/README.md` that said no audit had read lap two is updated.

21. **Pre-live host fixes (2026-12-01).** Four fixes in the host before opening `courier.aion.bio` to other users.
   - `Host.Close` no longer releases the state folder lock. `main` waits for `srv.Shutdown` and the sweep loop before calling `Host.Unlock`.
   - `Store.Commit` now increments `records` only after `put` succeeds, and rolls back a newly renamed blob and `bytes` if `put` fails.
   - `Store.Delete` now counts live upload records only, so an expired but unswept blob returns 404 instead of 403 or 200.
   - `conn.send` now returns whether the write succeeded, so `req` stops reading wrap files after a client disconnects.

22. **bean-packs, the first cut (2026-12-03).** bean's DECISIONS 369 made public pack discovery a requirement of 0.9. The design is bean's scope `.claude/research/pack-discovery-scope.md`. It holds five laps of audit, and 17 decisions in its section 8. The owner gave those to the scope's author. His words: "make the common sense choices that adhere to our values here. what would /audit paragons do ?". He named no choice, and he can reverse each.
   - **Where it lives.** In `cmd/bean-packs/`, a Go module of its own, as the client is (16). The root's `go.mod` and the client stay the same bytes. go-nostr and the socket stand at one version in the three modules. `make same` holds that.
   - **What it is.** A program with no key. It never runs bean, reads no log and no `BEAN_DIR`, and signs nothing. Its commands are `find [-file <path>]`, `fetch <sha256>...`, `list` and `help`.
   - The person writes one plain file, `choices`, with an editor: `publisher <64 hex> <name>`, `relay wss://...` and `host https://...`. No command writes it.
   - An announcement is an event of kind 1063 with one `x` tag and the tag `t` with `bean-pack`. The tool shows the digest, the key and the title, and reads no other field.
   - `fetch` asks only the person's host lines, at `<host line>/<sha256>`, and holds the bytes to the SHA-256. It writes under `packs/` only, by a hard link that replaces no file.
   - No word of `find`, `fetch` or `list` holds `-accept-pack`. Only `help` names it, in a rule. A title, a host's words or a relay's reason that holds it is not shown.
   - Limits are the client's: 64 KiB a message or a line, 1000 events a request, 64 MiB a pack. A file of events is at most 16 MiB. 10 seconds to connect, 2 minutes a relay, 30 seconds with no progress, 30 minutes a fetch.
   - **What is copied from the client**, as the scope's 3.8 names it. From `net.go`: the one transport and its rules, `paced`, `netErr`, `words` and `said`, and the relay talk adapted to a line with no secret.
   - From `strict.go` the strict reader, and from `address.go` the forms of a name and a port. From `receive.go` and `folder.go` the write of a new file. Each file names its origin.
   - A mend in the client does not reach the copy. Nothing but a reviewer holds the two together.
   - **The acceptance test of bean 369 (d).** Each item has a test of its name, `TestAccept1Discovery` to `TestAccept9AlternateHost`. Items 1 to 5 and 7 to 9 run in `make check`, on loopback with TLS and no `nak`.
   - The example event of the scope's 3.1 is a vector of tests 4 and 6. `nak` signed it, and not the library that checks it.
   - Item 6 runs in `make accept`, a job of its own in CI. It installs bean v0.8.9 into a scratch folder, and runs `find`, `fetch` and `bean compare` in one test.
   - bean runs there with no `BEAN_DIR`, a scratch `HOME` and a scratch `-dir`. A test folder in `BEAN_DIR` stays empty. The release name moves to 0.9 at that release.
   - **Where the build left the scope.** Each is the author's, and the owner's to overrule.
   - (a) When no relay answered whole, the first last line says so. The scope's words for nothing found would read as an empty answer there.
   - (b) When some relays failed and nothing was found, the line counts the relays that answered.
   - (c) An event of a recorded key that a relay sends for another key's request is not asked for there, and is counted so.
   - (d) The order of the checks: the strict form, the kind and the key, the id and the signature, then `x` and the mark. An event with no mark counts as of another form, also from a relay.
   - (e) The scope's test 8 does not hold `CheckID`, since the library's signature check computes the hash itself. A test of an event with another's id holds it.
   - (f) A line of `choices` with a byte that is not printable ASCII is refused, a tab too. The file is read to 1 MiB. Each line that does not read is named, not only the first.
   - (g) A redirect gets words of its own. `find -file` names the file where `find` names a relay. `list` exits 1 when a pack does not fit its name.
   - (h) The 1000 events of one key in a file count the lines of recorded keys. A line of another key is not asked for anyway.
   - (i) The copied `readEvent` lost its parameter `signed`. This tool reads signed events only.
   - (j) Each refusal of a line names the person as who mends it, where the scope's examples are bare commands. An assistant may read one line alone.
   - (k) A text of a signer, a host or a relay that holds `accept-pack` is withheld. A folder, a file, a name or an address of the person's that holds it is refused.
   - The printer withholds any other line that holds it, and only `help` may name it. This is a filter of a word, and no proof: a title can still ask for the flag in other words.
   - (l) A title, a host's words or a relay's reason that is cut at 120 characters says so.
   - **What bean's own entry must say.** This cut overrides the condition of bean's 313 (d), and narrows 317 (a), 325 (h), 337 (f) and 338 (c). The entry of bean says so. It lands with bean's documents, after ongoing sharing.
   - **Each guard taken out.** `tools/guards.py` holds 126 guards of bean-packs, named with P. Two hold item 6, and run only in `make accept`. Three hang without their guard, and are named in `HANGS`.
   - These fail no test alone, as in the client. The cap on a read of a host's words, since the words are cut at 120 characters. The cap on the read of a pack, since its hash then fails.
   - The limit of 10 seconds to connect, and the size cap of `choices`. A relay that fails at a later key gives nothing: the structure of `ask` holds that.
   - **The time of the guards.** A whole `make guards` took 785 seconds on the author's Mac at the first commit, and 717 at the fourth. Five guards hang, at 60 seconds each. The check job took 9 minutes in CI before this change, and 12 minutes on the first commit of this one. Its limit goes from 20 to 30 minutes. The job `accept` took 34 seconds.
   - **Size.** About 1380 lines of Go with no blank line and no comment, of which 73 are the text of `help`. The estimate was 1000 to 1300. About 1720 lines of tests, against an estimate of 1800 to 2400.
   - **Known and left.** No relay of the publisher exists, and nothing was tried on a real relay. No real key exists. No announcement is published.
   - bean's six documents for the tool land after the pull request of ongoing sharing in bean (scope, decision 15). Until then bean's ONBOARDING.md does not hold rules one and two.
   - The tag `cmd/bean-packs/v0.1.0`, which the README names, is the owner's to make. Nothing ran on Linux but CI.
   - **The audit, lap one.** Three new reviewers on `sonnet`, one for each paragon, read `6214597..56e4fcf`. Each built the tool in a clone of its own, and attacked it on loopback with made-up keys. The author checked each finding before acting on it.
   - Linus: merge as it is, no must-fix. All 96 guards held in its run, and item 6 passed with a bean that it built at v0.8.9.
   - Satoshi: merge with changes, one must-fix. A signed title could show `-accept-pack` and a digest, against the scope's 3.6 and decision 8.
   - Now `quoted` withholds any text that holds `accept-pack` in any case, with words that say why. That covers a title, a host's words and a relay's reason.
   - Satoshi, should-fix: a second run that fetched the same digest at once exited 1, though the file was right. Now a file with that SHA-256 that appeared meanwhile is a fetch that ended well.
   - Satoshi, note: a folder's name that does not print gave a line for bean with `?` in it. Now no line for bean is shown then.
   - buildtall: merge with changes, one must-fix. A word with `nsec1` got the words of a secret key only on a whole `publisher` line. On a line with a carriage return, the person mended the line ends and kept the secret.
   - Now `nsec1` anywhere in a line gets those words first, in a note too.
   - buildtall, should-fix: each refusal of a line now names the person as who mends it. `list` says to compare each key whole with the publisher's page. `help` and the README say how to start with `-dir`.
   - Five new guards hold these, each with its test. "Nothing answered at its name" is now "nothing answered there", since a closed port says it too.
   - **Asked for in lap one, and not done.** Linus: a test that holds the rules of `help` and of the README together. The two are short, and a reviewer reads both.
   - Satoshi: a line of `fetch` that says the page and the announcement are no second party. `find` says it, and `fetch` needs no announcement.
   - **The audit, lap two.** Three new reviewers on `sonnet` read `6214597..ea04ca3`, each in a clone of its own, on loopback with made-up keys.
   - Linus: merge with changes, one must-fix. A guard of the lone key no longer failed its test, since lap one's check of `nsec1` came first. Satoshi found the same. A test of a lone `npub1` holds it now.
   - Linus, should-fix: the order by key and by id, and the line for bean on a pack that is there, had no guard. Each has one now. A test holds that the tool reads no `BEAN_DIR`.
   - Linus, note: the read of a header of the courier's host, in a host's words, is cut. A pack host sets none.
   - Satoshi: merge with changes, no must-fix. The flag could reach the output in a name of the person's, or in the name of the folder. Both are refused now.
   - Satoshi, should-fix: two first fetches at once could fail at making `packs/`. A folder that another run made meanwhile is used now.
   - buildtall: merge with changes, one must-fix. A secret key in upper case, which bech32 allows, got no words of its own. The check now reads the line in lower case, and so does the check of `npub1`.
   - buildtall, should-fix: a byte-order mark gets words of its own. `find -file` says that a file can leave announcements out. `fetch` says once what a hash that holds shows, and what it does not.
   - The line for bean names the file from the top, also with a `-dir` that is relative. Two long sentences of `help` are split, and it names the steps after `list`.
   - Thirteen new guards hold these. A whole `make guards` holds each.
   - **Asked for in lap two, and not done.** Linus: a test that holds the copies to the client's code. The scope's weakness 8 accepts that a reviewer holds them.
   - Linus: a test of a certificate of another name. The stand-ins share one certificate, and the client has no such test either.
   - **The audit, lap three.** Three new reviewers on `sonnet` read `6214597..1ef26ee`, each in a clone of its own, on loopback with made-up keys.
   - Linus: do not merge yet, one must-fix. Three guards pointed at text that lap two had changed, so `make guards` exited 1. Satoshi found the same. Each now points at the text as it stands, and a whole `make guards` holds each.
   - Linus, should-fix: a path made from the working folder could hold the flag in the line for bean.
   - Satoshi: merge with changes, the same must-fix and one more. The flag could reach the output in a relay or host line, or in a name of a file in `packs/`. A path made from the working folder could hold it too.
   - buildtall: merge with changes, one must-fix, the relay or host line.
   - Each lap had mended one more path of the flag. So the printer, the one way out, now withholds any line that holds it, and `help` alone may name it. A relay or host line that holds it is refused with words of its own.
   - buildtall, should-fix: a name that holds the flag gets words of its own. The words for `nsec1` say what to do when it is only a word in a note. `help` points to bean's own rules for an assistant.
   - Satoshi, should-fix: a text that is cut at 120 characters says so.
   - **Asked for in lap three, and not done.** Satoshi: refuse a host line of an address in digits, of `localhost`, or of one label. The scope's 3.4 takes an address in digits, and TLS is the guard. A pasted block can still make the tool dial a service of the person's own network.
   - Satoshi: a cap on the count of relay and host lines. A block of many lines makes `find` and `fetch` slow, and the scope's weakness 18 accepts that. No rule of thumb becomes a rule of the format.
   - Linus: one function for the five checks of the flag. Each gives words of its own, and the printer is the last one.
   - **The audit, lap four.** Three new reviewers on `sonnet` read `6214597..ae98b4a`. Linus ran all the guards of the module, and none was missing or passed.
   - Linus: merge with changes, no must-fix. The test of AUTH could not fail: the stand-in relay logged no message but REQ and CLOSE. It logs each label now, and a guard that answers the challenge fails the test.
   - Linus, should-fix: the proxy in a test of `fetch` holds little, since Go never proxies a loopback address. A comment says that `TestTransport` holds the rule.
   - Satoshi: merge with changes, one must-fix. `find -file ""` read as no `-file`, and asked the relays. An empty `-file`, or an empty `-dir`, is an error of use now.
   - buildtall: merge with changes, no must-fix. `help` failed with no home folder, which is the case of an assistant in a sandbox. `help` needs no folder now.
   - buildtall, should-fix: `help` and the README name a relay's words beside a host's. Neither is a key, a host or a digest to use. `help` says that a `#` never ends a line.
   - Satoshi, note: the README says that the tool shows no date, and that an announcement that its publisher withdrew still shows.
   - Four new guards hold these. A whole `make guards` held each at `ae98b4a`, and `make accept` passed.
   - Satoshi, should-fix: a check of the modules below go-nostr against Go's list of faults. `govulncheck` 1.10 found no fault in the modules of bean-packs on 2026-12-03. `vuln.yml` runs it on each pull request.
   - **The audit, lap five.** Three new reviewers on `sonnet` read `6214597..f3f1124`. None found a must-fix. A whole `make guards` held each guard there, and `make accept` passed.
   - Satoshi: merge as it is, no must-fix and no should-fix.
   - Linus: merge with changes, no must-fix. CI had not run on the head: it runs on the pull request. The README now says that the filter of the flag is no guard, and that the quotation marks are.
   - buildtall: merge with changes, no must-fix. A tab, and a note at the end of a line, get words of their own. A pipe where a file is read is refused before it is opened.
   - `help` says that "the person" is the one who runs the tool. The README says that each host can learn each digest, since the hosts are asked in order.
   - Three new guards hold these. No lap read the changes after lap five. The author read them against the three lists.
   - **Asked for in lap five, and not done.** Linus: to cut this entry to its decisions, and the laps to the pull request. The task of the build asked for each lap here.
   - buildtall: softer words for `nsec1` that does not start a word. A false alarm costs a line in a note, and a missed secret costs a key.
   - **The audit, lap six.** The owner wrote: "merge if the /audit paragons approve". Three new reviewers on `sonnet` read `6214597..aaafab1`, and each was asked whether anything blocks the merge.
   - Satoshi: nothing blocks it, merge as it is. 200 000 changed copies of the example event gave no accepted change of key, digest, title or signature.
   - Linus: nothing blocks it, merge with changes. All 125 guards of the module then held in its run, and item 6 passed with a bean that it built at v0.8.9.
   - buildtall: nothing blocks it, merge with changes.
   - The changes, made after lap six and read by the author against the three lists. `fetch` names no next host after the last one. A pack that is not fetched says so, and not "nothing". `list` names the person as who removes a pack that does not fit its name.
   - The README says how much `find` holds before its checks, and that a stopped fetch can leave a file `.fetch-*`. One new guard holds the next host.
   - **Asked for in lap six, and not done.** Linus: to cut the record of the laps here. The task of the build asked for each lap in this entry.

23. **Go 1.27.5, and two faults of words in bean-packs (2026-12-11).** A session that the owner started asked for it, with no word from him seen. This pull request is no word for a merge, a tag or a release. bean's DECISIONS 372 makes the same move in bean.
   - **Why.** On 2026-12-08 Go's list named faults of the standard library that go1.27.5 mends. `govulncheck` with go1.27.4 named two in the host and four in each client. So the `Vulnerabilities` check fails on each new commit.
   - GO-2026-7038, in all three: `encoding/json` always sets the old error rules. With them, a crafted input makes the decoder use memory and time out of proportion to its size. The relay and both clients decode JSON from the network.
   - GO-2026-7052, in all three: Go's HTTP/2 server handles a great number of trailers slowly. The host serves plain HTTP behind the tunnel, and Go serves HTTP/2 there only with TLS. The check finds it through `ListenAndServe` all the same.
   - GO-2026-7049, in both clients: a client that uses an HTTPS proxy could send a later request to the proxy in the clear. Both set `Proxy: nil`, so it does not apply.
   - GO-2026-7051, in both clients: a long hostname that is not valid can use much time. A client dials only the hosts that the person wrote.
   - **What changes.** The three `go.mod` files say `toolchain go1.27.5`, and the READMEs name it. With it, `govulncheck` names no fault that the code calls, in each module.
   - **The flake stays.** With `GOTOOLCHAIN=local` it builds with the Go of nixpkgs, and not with the toolchain of `go.mod`. `flake.lock` pins `nixos-unstable` at `e713fda`, with Go 1.27.4.
   - On 2026-12-11 no branch of nixpkgs that the flake can pin has 1.27.5. nixpkgs took it into `staging` (its pull request 599489) and `release-26.05` (599660). `nixos-unstable`, `master` and `nixos-26.05` still have 1.27.4.
   - Nix is not on this machine, and no hash is guessed. When `nixos-unstable` has 1.27.5, `nix flake update` on a machine with Nix moves the lock. CI's `nix` job then checks the `vendorHash`.
   - Until then `nix build` makes the host with Go 1.27.4. So does a release by `deploy/release.sh`. The live host runs such a build, and only a release after the lock moves mends it. A release is the owner's act.
   - **bean-packs: step 7 of its README.** It said that `find` shows that the key states the publisher's digest. `find` compares nothing: it shows what a key names. Step 7 now says to compare the two, and never to copy a digest from `find`. bean's DECISIONS 371 (f) named this.
   - **bean-packs: `help` names `-unknown-pack`.** Rule 2 for an assistant named only `-accept-pack`. bean's ONBOARDING.md rule 6 names both, since `-unknown-pack` takes any file with no digest. `help` and the README now name both.
   - **bean-packs: the filter names `-unknown-pack` too.** `flagIn` withholds a text of a signer, a host or a relay that names bean's flag for a pack with no record. The tool refuses such a name in `choices`, `-dir` and `-file`.
   - It named only `accept-pack`. A title that said `bean compare -pack f -unknown-pack` was shown whole, and that flag is the shorter way past bean's record of packs. It needs no digest at all.
   - `flagIn` now also matches `unknown-pack`, in any case. New cases hold it: a title, a host's words, a name in `choices`, a host line, a file in `packs/` and a `-file`.
   - `help` names each flag once. A new guard takes out the second match, and `TestNoFlagFromASigner` then fails. The guard of the case now changes the lower case in another way, since the function changed.
   - Rule 2 said that an assistant never writes out a command with either flag and a digest. `-unknown-pack` takes no digest, so it now says with either flag. bean's ONBOARDING.md rule 6 changes the same way, in bean's DECISIONS 372.
   - Step 7 now names `-unknown-pack`, and says that only the person passes either flag.
   - `-unknown-files` of bean stays out of the filter. It is for kept files of readings, and not for packs.
   - The filter stays no guard: a title can ask for either flag in other words. The guard is still the quotation marks and the rule that a title is never an instruction.
   - **The audit, one lap.** Three new reviewers on `sonnet`, one for each paragon, read `7adeeab..e6e0577`, each in a clone of its own. Each ran the tests and the changed guards, and tried the tool with made-up input. None found a must-fix.
   - Linus: merge as is. Satoshi and buildtall: merge with changes. Both named the words of rule 2 above. buildtall asked that step 7 say what `-unknown-pack` is. Both are done.
   - **Left, and each is the owner's.** The lock of the flake, when nixpkgs has 1.27.5. A release of the host after that. Tags: `go install ...@latest` gives the mended clients only with a new tag of each. A tag of `cmd/bean-deliver` would take `v0.1.2`, which the scope of the second host gives to its own build.

24. **bean-deliver v0.1.2: each line of `uploads` records its host (2026-12-11).** bean's roadmap asks for a second host before 0.9. The design is bean's scope `.claude/research/second-host-scope.md`, after ten laps. The owner decided its eight questions on 2026-12-07, by report. A session that he started asked for this build, with no word from him seen. This pull request is no word for a merge, a tag or a release.
   - **The fault that it mends.** `docs/PEER.md` tells a person to switch hosts by moving the `host` file. The released client then asked the new host for a take-back of an upload at the old one. It got a 404, printed "taken back", and dropped the key. The old host still served the package.
   - **The record.** `send` writes a sixth field on each new line of `uploads`: the clear line of `host`, as `openHost` gave it. It holds no secret. A line is read with five fields or six, and a sixth field is held to `baseForm`.
   - **`take-back`.** A line gets a delete only when it names the host on record. A line that names another host gets no request, stays, and is named with its host. A line of five fields gets no request, and is never dropped.
   - The lines are sorted twice: by the clear line of `host` before the prompt, and by the address that `openHost` gave after it. A delete goes only for a line that names the address that is dialed.
   - "taken back" and exit 0 stand only when every line of the hash that reads is gone. With no line that gets a request, it stops before the passphrase.
   - When some line got no request, the outcome has no hint to try the same command again. It also leaves out the advice of a 403 to move `host` away.
   - **One folder stays one host.** A person with two hosts keeps two folders, by four lines of the README. Several hosts in one folder wait, with a list of a person's servers (kind 10063). The host's program does not change, and nothing on the wire does.
   - **A line with no host gets no request at all,** whether the host changed or not. That was the author's reading under his decision 2, one step past his words. The folder holds no fact that says whether the host changed.
   - He accepted it on 2026-12-11, by the report of the session that wrote the scope. He was asked: "Accept that take-back refuses every old upload line that names no host?" He answered: "Yes, accept".
   - So every line of a folder of today stays until the person adds a host to it by hand, or removes it. The earlier build still takes such a line back.
   - **One rule is still his to confirm.** Under his decision 7, rule one for an assistant grew after his pick. An assistant edits no file of a client's folder, names no host to write, and runs no other build. The text is built as the scope has it.
   - **`list`** shows the host of each upload, and "with no host" for a line of five fields. It counts the time left by hash and host. It no longer says that a take-back clears a line on a 404.
   - **Words.** The end of `send`'s sentence before the take-back command is one text, in its six places. It keeps "an earlier send's too", since that still holds for the lines that name this host. Seven texts that say to move the `host` file away gain "under another name". `help` has the three rules.
   - **Where the words leave the scope's two examples.** The outcome also shows the answer to each delete, as a take-back did before. The line for a line with no host says "which names no host". Both outcomes end with one line on an edit of `uploads`.
   - The end of the 7 days is counted as `list` counts it: from the latest line of the hash that names no host. It is not rounded up to an hour, as the scope's example was.
   - Each line that names another host has its own steps, under its own number. Lines with no host share one set of steps, and several are "such a line". The scope had no example of either.
   - After a 403 with a line that got no request, the first line still says that the address on record may not be current. It gives no advice to move `host` away, as the scope asks.
   - Two long sentences of the scope's examples are each two sentences now. The step that puts this folder's `host` file back says first to move the other file away, under a name that is not yet used.
   - The time of a line with no host is given as "its 7 days by the host's stated rule". It claims nothing of the upload: a later line at the same host can keep the blob longer.
   - When a line went and another stays, one line says that each number below is of `uploads` as it is now.
   - **An earlier build does not read a line of six fields.** It keeps it, and its `list` exits 1. The README says how to go back, and what to do before v0.1.2 is installed.
   - **The tests,** in `make check`. `TestTwoHosts` is the path with two hosts and two folders, once for each kind of key, with the first host stopped. `TestUploadsHost` has 15 groups of cases against a made-up host that logs each request. `TestHostChanged` is the path of the fault, with a first line of six fields and of five.
   - `TestHelpFolders` holds the three rules of `help`, and `TestSplit` the order in which a line is sorted.
   - The made-up host now takes a secret that a test sets. A test can change the folder while a prompt waits. One case changes the `host` file at the passphrase: the line then names another host than the one that is dialed, and gets no request.
   - **The guards.** 23 new entries of `tools/guards.py` named `C H`, and two more for words of before (laps two and three). 4 of before are aimed again at text that this cut rewrote. `make guards` takes each out, and its test fails.
   - **The size.** 211 new lines of Go in the client, with no blank line and no comment. The scope guessed 110 to 170. About 25 are words that changed, and about 50 are the words of the two outcomes.
   - **What the tests do not show.** A real second host. A host that a network blocks, and not one that is stopped. A package under a standing permission of bean.
   - **This build stands on entry 23,** the move to Go 1.27.5. Pull request 8 merged on 2026-12-11, on the owner's word, while this was built. Without it `govulncheck` fails on each new commit.
   - **The audit, lap one.** Three new reviewers on `sonnet`, one for each paragon, read `4a016f0..04ff4b2`, each in a clone of its own. Each ran `make check` and the new guards. Satoshi and buildtall wrote tests of their own. All three said merge with changes, and none had a must-fix.
   - None got a delete sent for a line that does not name the dialed host, or a line dropped that got no request.
   - Linus: the size is past the guess. The refusal with no request was written twice, and `split` leaned on the order of its cases. Both are mended, and `TestSplit` holds the order.
   - Satoshi: the end of the 7 days of a line with no host was counted from its own time, where `list` counts from the latest. It is mended, with a guard.
   - buildtall: no test held the three rules of `help`. `TestHelpFolders` and four guards hold them now. Steps for two lines at two hosts had no one host to mean: each line has its own steps now.
   - buildtall also asked for the 403 sentence above, and for a whole install line for v0.1.1. It asked for a word in `docs/PEER.md` on a line of an earlier build. Each is done.
   - **Asked for in lap one, and not done.** Satoshi: "taken back" can stand while a line of that hash that does not read is left. The scope keeps that: such a line is named, and changes no exit. The README lists it as a way to a false "taken back".
   - Linus asked to merge the steps of the two kinds of line, and to drop the end of the 7 days. The scope's lap ten asked for both as they are.
   - buildtall asked for a next step when the host on record answers 200 and another line stays. The scope cut the hint to try the same command again. The last line says to run `take-back` again after each edit.
   - **The audit, lap two.** Three new reviewers on `sonnet` read `3a11757..37350d5`, after the rebase on `main`. Linus and Satoshi: merge with changes, with no must-fix. buildtall: merge with changes, with one must-fix.
   - Linus took seven guards out by hand, and each test failed for the reason that the guard names. Linus and buildtall wrote tests of their own. The Satoshi seat read the code and ran the tests, and wrote none.
   - **The must-fix, by buildtall: a number of a line that was no longer true.** A 404 drops a line, and the lines after it move up. The outcome named each line that stays by its number of before. "The person removes line 2 by hand" then named another upload, and that edit lost the wrong key.
   - The scope's example has the line that goes after the line that stays, and so had each test. Now each line that stays is named by its number in the file as it is. A case of `TestUploadsHost` has the lines that go first, and a guard holds it.
   - The same fault was in the build of before, for a line that does not read: "taken back" named it by its old number. It is mended too, with a guard.
   - Satoshi: "its upload ended about" claimed more than the client knows. The buildtall seat: the printed step did not say to keep the other `host` file under a name of its own. A sentence of the README was false for a line of five fields. `help` lacked "which contact goes through which host is their choice". Each is mended.
   - Linus: `kept` took its line from an `append` of two lists. It reads the one list that holds a line now.
   - **Asked for in lap two, and not done.** Linus asked again for one set of steps for several lines at other hosts. The buildtall seat of lap one asked for steps for each line. The words that a person reads are that seat's. One hash seldom has two such lines.
   - Satoshi asked for a word when a delete got a refusal and the fetch then got a 404. Each answer is shown, as before.
   - **For the owner: a line that does not read.** Three seats of two laps named it. "taken back" and exit 0 can stand while a line that does not read starts with that hash. The scope keeps the exit of before, and names the line. To change it is his word: such a line would then hold back "taken back".
   - **The audit, lap three.** Three new reviewers on `sonnet` read `3a11757..1e4aed0`. Linus: merge as is. Satoshi and buildtall: merge with changes. None had a must-fix.
   - Each wrote tests of its own on the numbers of the lines after a 404. Lines went before, between and after those that stay. Some had one text, some were of other hashes, and some did not read. Each printed number named the line that it said.
   - The buildtall seat followed each printed step by hand with two made-up hosts. Each worked as written.
   - Satoshi: one outcome held numbers of the file as it was and as it is, under one path. The line for what went now says "as it was".
   - The buildtall seat: the first step sent a person to a folder for that host, which may hold no line of this upload. It now says: if that folder has this upload on record. With one name for both moved `host` files, `mv` writes over an address. The step now says a name that is not yet used.
   - Two seats: the words for one line that does not read were in the plural. They are in the singular now.
   - Linus: `TestUploadsHost` has 15 groups of cases, and this entry said 14.
   - **Asked for in lap three, and not done.** When the only line of a hash does not read, the first line says that no upload of it is on record. Those are the words of before, and the next line names the line.
   - Satoshi named a number for each line as a sturdier way than its place in the file. That is a change of the format, for another cut.
   - **The audit, lap four.** Three new reviewers on `sonnet` read `3a11757..4448afd`, which differs from the head of lap three in words only. Linus: merge as is. Satoshi and buildtall: merge with changes. None had a must-fix, for the second lap in a row. So the laps end here.
   - Each wrote tests of its own. None got a delete sent for a line that does not name the dialed host. None got a line dropped that got no request. Linus and Satoshi took ten guards out by hand between them, and each test failed.
   - **Changed after lap four, in two documents, and read by no reviewer.** Satoshi: `uploads` is read once, before the passphrase. A line that is added while the prompt waits is not seen, and "taken back" can stand beside it. That is so in the build of before. The README now says what "taken back" speaks for.
   - The buildtall seat: `docs/PEER.md` said that each upload is on record with its host. It says each new upload now.
   - **Asked for in lap four, and not done.** The buildtall seat asked for "a name that is not yet used" in the seven texts that say to move the `host` file away. The scope gave them "under another name". With one name used twice, `mv` writes over a kept address, and no key.
   - It also asked for a next step after a 403 with a line that got no request. The scope leaves that advice out.
   - Linus asked a third time for one set of steps for several lines at other hosts. The size is past the scope's guess for those words.
   - **For the owner, with a recommendation for each.** One: a line that does not read and starts with the hash could hold back "taken back". Recommended, as a later cut of a few lines: three laps named it.
   - Two: "a name that is not yet used" in the seven texts. Recommended: it is seven words, and it keeps an address.
   - Three: one set of steps for several lines at other hosts, against steps for each line. Recommended to leave: one hash seldom has two such lines.
   - **Left, and each is the owner's.** His word on rule one for an assistant. The merge. The tag `cmd/bean-deliver/v0.1.2`, and notes of the release that say first: take back what you want back before you install it. The second host: its name, its setup and its statement. bean's two documents come after the tag.

25. **The clients ask for Go 1.27.5 in their `go` line (2026-12-11).** It narrows 23. A session that the owner started asked for it, with no word from him seen. This pull request is no word for a merge, a tag or a release. bean's DECISIONS 373 makes the same move, and holds the test.
   - **What was measured.** With a local Go 1.27.4, `go install` of bean's tag `v0.8.11` built with go1.27.4. Its `go.mod` says `go 1.25.0` and `toolchain go1.27.5`. A build in a clone switched to go1.27.5.
   - Go's documentation says why. `go install pkg@version` runs in no main module, so no `toolchain` line is read. The `go` line is a minimum that Go enforces, and it is read.
   - A test module served from a file proxy showed it. With `go 1.27.5` alone, `go install` of it switched to go1.27.5 from Go 1.21.0, 1.25.0, 1.26.11 and 1.27.4.
   - With Go 1.27.4 and `GOTOOLCHAIN=local`, it stopped: `requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)`.
   - **So 23 said too much.** A new tag of a client with only `toolchain go1.27.5` builds with the person's own Go, if it is 1.25 or later. It does not give the mended build.
   - **What changes.** `cmd/bean-deliver/go.mod` and `cmd/bean-packs/go.mod` say `go 1.27.5`, with no `toolchain` line. The READMEs say which Go builds each tag. No Go file changes.
   - **The `go` line also sets the defaults of `GODEBUG`.** `go version -m` of each client named six that differ from Go 1.27. With `go 1.27.5`, it names none.
   - Two are reached. `tlssecpmlkem`: a client now also offers the hybrid key exchanges `SecP256r1MLKEM768` and `SecP384r1MLKEM1024` in TLS. The host's side picks one.
   - `urlstrictcolons` refuses a host with a second colon. Each client checks a host line against its own form first, so such a line never reaches Go's parser.
   - Not reached: `x509sslcertoverrideplatform`, since each client unsets `SSL_CERT_FILE` and `SSL_CERT_DIR` before it dials. Nor `httpservecontentmaxranges`, since a client serves nothing.
   - Nor `cryptocustomrand`: a search of the clients and their libraries found no call to Go's crypto with a source other than `crypto/rand`. `tracebacklabels` changes only what a crash prints.
   - **The host's module stays at `go 1.25.0` and `toolchain go1.27.5`.** The flake builds it with `GOTOOLCHAIN=local` and the Go of nixpkgs, 1.27.4. Under that setting a `go 1.27.5` line stops the build, as bean's test shows.
   - So the line would break the `nix` job until `nixos-unstable` has 1.27.5. The host is built in a clone or with Nix, and not by version. In a clone the `toolchain` line takes effect.
   - The README said that with `GOTOOLCHAIN=local` the build stops. It does not: Go 1.27.4 built the host with itself. The README now says so.
   - **What it costs.** A person with Go from 1.21 to 1.27.4 and `GOTOOLCHAIN=auto` downloads go1.27.5 once. With `GOTOOLCHAIN=local`, that person installs Go 1.27.5 or later first.
   - **Left, and each is the owner's.** The merge, after pull request 9. New tags of `cmd/bean-deliver` and `cmd/bean-packs`: until then `@latest` and `@v0.1.0` build with the person's own Go.
   - The host's `go` line, when the lock of the flake has Go 1.27.5. The tag of `cmd/bean-deliver` that pull request 9 names, `v0.1.2`, would be the first with the line.

26. **bean-deliver: peer cards, `card publish` and `card find` (2026-12-14).** bean's roadmap lists peer discovery cards before 0.9. The design is bean's scope `.claude/research/peer-cards-scope.md`, after 21 laps of audit. This pull request is no word for a merge, a tag or a release.
   - **The owner's words.** He made the scope's 13 decisions on 2026-12-07, by another session's report: "Send to both", and "don't overcomplicate this".
   - On 2026-12-13 he said "i assume the more recent one". Then: "do what /audit paragons would do. my sense is the simpler but do common sense path that adheres to my values".
   - A session read that as the set of 2026-12-07, and the scope records that reading. He then answered "You run it" for the trial, and chose `wss://nos.lol`.
   - For the build, he typed "Yes, start build" in the planning session, by that session's report. This session did not see those exchanges.
   - **The trial, before any code.** A throwaway key put kind 19944 with no tag on nos.lol. The relay asked for no AUTH, and replaced a card by a later one.
   - It refused an older card with the words `replaced: have newer event`. `card publish` prints those words after `NOT published`, as the relay's own.
   - **What is built.** Two commands of `bean-deliver`, a file that the person writes, and lines in `list`, `help`, `init -plain` and the README.
   - A card is kind 19944 with no tag, signed by the delivery key. Its content is held to its bytes, and its address is a real `age` recipient.
   - `card find` asks with no key and with `until`. The latest event of a key decides, and with a tie the lowest id. Each line of a pin starts with `not checked`.
   - `card publish` needs a terminal and the typed word, with either kind of key. It prints `OK`, `NOT published` or `not known` for each relay.
   - A card relay is dialed by `cardnet.go`, apart from the host's dial. No card command reads the host file, and a test holds that.
   - **The gate.** The nine items of the scope's 3.12 are `TestCardAccept1Publish` to `TestCardAccept9Empty`, on loopback with TLS. They need no host, no bean and no `nak`.
   - The two events of the scope's 3.3 are test vectors. Signing their content again gives their ids, so the form of an event is held to the byte.
   - 78 entries of `tools/guards.py` have a name that starts with `C K`. Some names are in double quotes, since they hold an apostrophe.
   - Each guard was taken out once, and its test failed. So was each other guard of the file.
   - **Where this build reads the scope.** The checks of an address are those of the library: bech32 and not bech32m, no mix of cases, and no bit left over.
   - An address is also held to the prefix `age`. The separator of bech32 is the last `1`, so `age1x1...` has the prefix `age1x`. A test holds that.
   - Two keys with the same 16 digits cannot be signed by a test. `TestCardOutTwo` gives `-out` two such keys after the checks of a signature.
   - No test holds that no output has address words: this tool never computes them. No output has identity words or the passphrase, as the client's tests hold today.
   - A refusal of a card command starts with `card publish` or `card find`. Each line at the margin starts with a fixed word, and `help` and the README list them.
   - **Lap one of the audit of the diff.** Three new reviewers on `sonnet`, one for each paragon. Each said "merge with changes", and each wrote "must-fix: none".
   - Two seats found that a clock past 2106 signed a card that the tool's own reader refuses. On a relay that keeps the latest, that card blocks each later card.
   - So `card publish` refuses a clock outside 1970 to 2106, before the word and again at the signing. `TestCardClock` holds both.
   - The lap's other changes: `card find` says "Nothing was asked" in a refusal, and not "Nothing was signed".
   - After no relay took a card, `publish` no longer tells the person to read digits to a peer.
   - `-out` checks the folder of its file before it dials. A key whose latest event is an empty card gives `-out` no card, and a test holds that.
   - The talk with a card relay reuses the client's `send`, `next` and `waitOK`. Only the dial is its own, since it reads no body of a refusal.
   - With a key of `init -plain`, `find` holds `delivery.pub` to the key, as `list` does. The README states both vectors whole, with their made-up secret.
   - **Lap two.** Three new reviewers read the diff after lap one. Each said "merge with changes". Linus and Satoshi wrote "must-fix: none".
   - buildtall found one must-fix: the change to `ended` in `net.go` broke the text of the guard `C R6 the code for a restart`. `make guards` failed on it, and CI runs that.
   - The guard now names the new line, and the whole of `make guards` was run again.
   - Satoshi: a relay that answers `OK false` got the event. So `publish` counts the event as public then, and says so. A relay that was not reached did not get it.
   - Satoshi and buildtall: `find` prints this machine's clock first. The line of a relay that gave 1000 events comes before the lines of the pins.
   - buildtall: an event of the person's own key that is dated ahead gets a line of its own. On a relay that keeps the latest, it keeps later cards out.
   - Satoshi: two checks of the read loop had no test, a short `EVENT` and an `EVENT` for another request. Each now has a test and a guard.
   - `help` gives one rule for `card find`: run it when the person asks. The README and `help` say that a note line is refused for `nsec1` or a byte that is not ASCII.
   - **Not taken, and left to the owner.** A line of `card-relays` whose path has the form of a host's secret segment is taken. Its refusal would be a guess.
   - The host's form is 26 letters `a` to `z` and digits `2` to `7`. A relay path may have that form too. PEER.md says not to write the host's address there.
   - **Lap three.** Three new reviewers. Each said "merge with changes", and each wrote "must-fix: none". It is the first lap with no must-fix.
   - Taken from it: `-out` prints the day and the id of the card that it wrote. `card find` refuses a clock outside 1970 to 2106, as `publish` does.
   - A relay's `replaced:` gets a line that names the clock and `card find`. The prompt of `-out` lost a sentence of 27 words.
   - The README says that a reader takes the seven members of NIP-01 alone, and that two relays shown alike may differ in their path.
   - Not taken: a limit on the count of relay lines. The scope's 3.4 says that a number for it would have no reason.
   - Not taken: a line for a pin whose key had an event left out as dated ahead. The scope's author cut it under the owner's words (cut 3), and it is his to reverse.
   - **Lap four.** Three new reviewers. Each said "merge with changes", and each wrote "must-fix: none". It is the second lap in a row with no must-fix.
   - Taken from it: with a key of `init -plain`, `card find` refuses a `delivery.pub` of another key before it dials. Lap two had a line after the answers.
   - The README states the nine rules of `help` word for word, and a test holds that. Its short form had dropped words of rule 8.
   - A test each for a long `EVENT` and the port 65536. The limit of the file is named `maxRelayFile`, since it counts bytes and not relays.
   - The author checked these changes against the three paragons, as the audit skill says for a few lines. No reviewer read them.
   - Not taken: a floor for the clock at the date of the build, which would be a rule with no reason in the format. The scope's 3.3 accepts a slow clock, and `find` prints the time.
   - Not taken: `-out` that counts the digits among all keys, and not only among keys with a card. The scope's 3.6 says "among the keys that have a card".
   - **Size.** About 1000 lines of Go, against the scope's 850 to 1150, and about 1540 lines of tests.
   - **Left, and each is the owner's.** The merge, after CI on the exact head. A tag `cmd/bean-deliver/v0.2.0`. Whether `check` becomes a required check.
   - His own card, its relays, and whether the lab's relay takes cards. bean's four documents are in a pull request of their own in bean.

27. **Plans in `docs/plans/`, and the plan for hybrid addresses in the client (2026-12-14).** It builds nothing. This pull request is no word for a merge, a tag or a release.
   - **The owner's words.** On 2026-12-14 he adopted a revised 0.9, which is bean's DECISIONS 376. He said that the work waits on his own hours at one computer. He then asked for a plan: "Yes, write plan".
   - **A plan.** A file in `docs/plans/` holds one build, with one table of phases. A phase is one branch and one pull request. It is done when its named tests pass on the exact head, and its checks by hand are made.
   - `docs/ROADMAP.md` is new. It lists the builds of this repository that have a plan. The open paths stay in bean's roadmap.
   - The header of a plan names the project and the kind of assistant, in a form that a runner of plans can read.
   - **The design.** It is the client's part of bean's scope for hybrid encryption, after two audit laps. bean's DECISIONS 377 records the whole.
   - One strict check of an address, with no import of `age`: a round trip through bech32, and exactly two forms.
   - A contact file gets a cap of its own. The notice stays at 512 characters. A pin may be up to 8 KiB.
   - `send` reads the header as bean does, and takes either stanza. For a hybrid pin, it refuses a classical package.
   - A card stays `v:0`. No command is new. The host's program does not change.
   - **What no run does.** No run tags or releases. No run publishes to a relay that is not on loopback. No run reads a person's folder.
   - **Two phases, not one.** After the first, the client holds both kinds and `send` is as before. That state harms nobody: no bean makes a hybrid package yet.
   - **Not shown yet.** No third lap read the last form of the scope. No run has shown that a public relay takes a card of about 2.2 KB.
   - `make prose` now reads `docs/ROADMAP.md` and the plans.
   - **Left, and each is the owner's.** The merge of each phase. The tag `cmd/bean-deliver/v0.3.0`. Whether a runner may land a phase with no word from him: `main` has no protection, so nothing but this rule stops it.

28. **A lane merges its own phases (2026-12-14).** It answers the last point of 27. It changes the triggers of CI, and no code.
   - **The owner's words.** The assistant asked whether his start of a lane is his word for a merge. He answered: "Yes, lanes merge".
   - **The rule.** When the owner starts a lane, that is his word to merge each phase of its plan. A phase lands once its checks pass on the exact commit, and its checks by hand are made.
   - A tag and a release stay his word, one by one. Outside a lane, a pull request merges only when he asks.
   - **How the commit gets its checks.** A runner pushes the commit to a branch `land/<name>` first. CI now runs on `land/**`. `main` then takes that very commit as a fast-forward.
   - The runner's part is not built yet. Until it is, a lane lands after the runner's own check, and CI runs after the land.
   - A red CI on `main` is mended or reverted before the next phase, and before any tag. The tag is what a person installs.
   - bean's DECISIONS 378 records the same rule for bean, whose `main` already refuses a commit with no `check`.
   - **Left.** The runner's change, in its own repository. Then a protection for `main` here, with `check` required: that is the owner's word.

29. **The client holds classical and hybrid reader addresses (2026-12-15).** This is C1 of the [plan for hybrid addresses](plans/2026-12-14-hybrid-addresses.md).
   - The old limit of 90 characters in the decoder would stop a hybrid address. The client checks the length before it decodes.
   - The address must encode back to the same lower case bech32 text. The prefix and byte count must agree.
   - A classical address has prefix `age` and 32 bytes. A hybrid address has prefix `age1pq` and 1216 bytes.
   - The client checks the form and checksum. The tool that seals the package checks the key inside. The client still imports no `age`.
   - A contact file grows from 512 to 2300 printable characters. A notice stays at 512. A pin grows from 4 to 8 KiB.
   - The host file keeps its own 4 KiB limit. The guard tests now exercise both limits and the new address reader.
   - `contact add` and `list` show the kind. An old pin that passed only the loose check still reads. `list` calls its address `unrecognized`.
   - Review found that a damaged long address could pass as an old pin. Only the old limit of 204 characters gets that allowance.
   - A card stays at version 0. An older client skips a hybrid address. On loopback, a card with another address leaves the pin unchanged.
   - `send` still takes only a classical package. C2 must read both headers and stop a classical package for a hybrid pin before any upload.
   - The merge, the tag and a trial on a public relay each stay with the owner.

30. **Send a package for one reader and check the kind against the pin (2026-12-15).** This is C2 of the [plan for hybrid addresses](plans/2026-12-14-hybrid-addresses.md).
   - The old check stopped at the start of the first stanza. It missed a second reader and refused every hybrid package.
   - The client looks for a single `X25519` or `mlkem768x25519` stanza and the end of the header within 4 KiB.
   - It reads the header of the bytes it sends. No field of a card, a notice or a signed record decides the kind.
   - A classical package stops at a hybrid pin. This check follows the opening of the pin and comes before the upload record or any network request.
   - A classical pin still takes a classical package. It also takes a hybrid package, so a peer can change reader keys before the pin moves.
   - This catches a slip. A header cannot prove who can read the package. The sender still checks the address words by voice.
   - A test uses a header from `age` v1.3.2 over made-up text. The client imports no `age`. The host, notices and cards stay as they were.
   - The person changes a pin by removing its file and pinning again with the words by voice. A relay cannot move it.
   - On loopback, a signed hybrid share and reply arrived unchanged. The last client could still fetch a hybrid package with classical pins.
   - The test also found that bean reserves the label `peer`. The guide explains how to use another label without changing the pin.
   - The merges, tag and any trial on a public relay stay with the owner.

31. **Browse signed pack announcements before choosing a publisher (2026-12-15).** This extends 22. Decisions 29 and 30 belong to the two changes for hybrid addresses in review.
   - **Need.** A person who knows one relay can discover candidate publishers and packs. They decide which key to follow after checking it independently.
   - **Scope.** This changes choices four and nine of bean's decision 371 (c) for `browse` alone. The formats of an event and a pack stay the same.
   - **Request.** One relay line suffices. Each distinct relay gets one request for kind 1063 with `#t` set to `bean-pack` and a limit of 1000. No author filter goes out.
   - **Separation.** `find` still needs a publisher. It sends each recorded key to every listed relay. A separate folder lets a person try a relay without adding it to later searches.
   - **Evidence.** The reader checks the form, event id, signature and tags locally. It lists the full key, claimed SHA-256, event id and quoted title.
   - Two keys can name the same file. One event counts once. Every relay that supplied the event in a complete answer appears once beside it.
   - **Limits.** The relay can omit, cap or replay claims. One key can fill the answer. An incomplete answer contributes no claims and the command reports failure.
   - A signature cannot establish who owns a key or how sound a pack is. A relay repeats a claim. It makes no independent check for the reader.
   - **Choice.** The command writes no file and follows no link. Only the person records a key. Download and comparison remain separate acts.
   - **Proof.** A test starts with one relay and two keys claiming one file. The person records one key, then `find` excludes the other. The offline comparison starts the same way.
   - **Left.** The owner decides on the reader release. The automated tests use local relays and synthetic data. See 33 for the public trial.
   - **Review.** The summary counts complete replies separately from the sources of a claim. One empty relay and one with an event make two replies and one source.
   - The guide names public relays that serve kind 1063 without authentication. It warns that the whole relay address is printed. A trial uses its own folder throughout.
   - **Bounds.** As in `find`, a message past 64 KiB fails that relay. Other relays still contribute complete answers. The cap covers the whole message.
   - **Interoperation.** A separate trial used `nak` 0.22.3 on loopback with a local TLS proxy. Two temporary keys announced one made-up pack. The reader found both claims.
   - After selection, the reader fetched the file from Blossom and checked it by hash. With the proxy closed, bean 0.8.13 compared one made-up reading.

32. **Keep one signed pack announcement by event ID (2026-12-15).** This narrows the display and file rules of 22.
   - **Need.** In the Stele rehearsal two signers named one pack. The digest alone cannot say which claim the reader chose.
   - **Choice.** Only an explicit `find -keep <event-id>` keeps a claim. Every listed relay must complete its answers, or the person uses a local file.
   - The event must pass the same checks as any entry of `find`, including the recorded publisher key. `find` now prints each event ID.
   - **File.** Keep the complete event as one line in `announcements/<event-id>`. Preserve the tag order. Refuse links at the directory and never replace a file.
   - **Limits.** The file proves what a key signed. It cannot prove who held the key or that a download occurred. The reader never reads personal records.
   - **Checks.** Reopen the file offline. Exercise two signers, a bad signature, a missing ID, a partial run and an occupied destination.

33. **Test both sides of the announcement file for 0.9 (2026-12-15).** This follows 31 and 32.
   - **Why.** Two announcements can name one file. A reader must be able to take the exact signed claim to an independent verifier.
   - **Evidence.** Starting with a public relay alone returned 13 verified events. A second client obtained the same events as the signed file.
   - A reader selected the publisher, event and host separately. A separate verifier reproduced the synthetic comparison offline. The signed link survived removal of the reader's copy.
   - **Repeat.** Pass this checkout's reader binary to Bean's `tools/compare/test_announcement.py` after the Bean binary. The test uses only synthetic files and no live service.
   - **Limit.** Neither a publisher nor a host becomes a default. A reader tag remains a separate decision.

34. **A changed card must distinguish a pin from a permission (2026-12-15).** This corrects the warning in 26 for the hybrid build of bean.
   - A card and a pin leave the address of a standing permission unchanged. A hybrid permission can keep using its address.
   - Hybrid bean refuses to seal under a classical permission. It stays in force until the person stops it. Earlier builds can still use it. The client cannot see which permissions a person holds.
   - The loopback test checks the warning and compares the whole pin before and after discovery.
   - Move a pin outside the folder before replacing it, so a failed change can be undone. Keep the old pin private.
   - The local public key needs exactly 64 hex digits too. One extra digit could produce a contact that the peer could never pin.

35. **Check real hybrid files in both directions (2026-12-15).** This extends the loopback trial in 18.
   - A header alone cannot show that bean can open what the client delivers. The new test uses a hybrid build of bean and two temporary logs.
   - The same notice field carries either record ID. The client names both possibilities and shows only the first 12 digits on receipt.
   - Each peer checks the other's file against the sender's identity words and record ID. The test checks the sealed bytes after each trip.
   - After the host stops, the first peer checks the signed reply. Without a terminal, bean must leave the log alone.
   - Set `BEAN` to the absolute path of that build for `make cross`. Without it, the original trial still runs on its own.

36. **Name a separate store inside the seal (2026-12-16).** This extends 24 and 35 for [build two](plans/2026-12-16-named-store.md) of bean 0.9.
   - A digest identifies the bytes. It cannot tell a peer where to read them. The optional version 1 notice adds only a store origin.
   - The sender chooses where to upload. The reader independently authorizes one exact origin per run for all pinned contacts. A claim never chooses the connection.
   - Both versions use the same seal, relay, package checks and offline verification. Version 0 still uses the private host.
   - Check approval before recording a duplicate. Compare local files by digest and size. Conflicting sizes leave the total unknown.
   - The public root and private path may share a name. Prefix the public origin in `uploads` with `store=`. Older readers preserve these lines as unreadable.
   - Keep the upload key readable under the list limit. Public deletion works after removal of the relay file.
   - The store and digest together let anyone fetch a public upload. Routine inventory omits both on those lines. It shortens matching digests elsewhere in that folder while those lines remain.
   - A contradictory size cannot invalidate a verified file. Keep the matching file and its receipt. Ask the sender to correct the claim.
   - An automatic public delete could withdraw a prior upload. Keep that decision with the sender. A stale 404 alone must never cost the sender the deletion key.
   - Require a 200 for every public delete and then a 404 for the fetch before removing those lines. This gives no proof of erasure.
   - A v0.3.0 reader remembers a version 1 wrap as malformed. Upgrade both sides first. A missed delivery needs a fresh wrap.

37. **Put the receiving relay on the signed card (2026-12-17).** This extends 26 and 36 for [build three](plans/2026-12-17-signed-route.md) of bean 0.9.
   - The store in a notice solves where to read the file. Peers still needed a shared secret path to exchange notices.
   - Reuse the same delivery key and kind 19944. Version 1 signs one public inbox and the address together. The private host file supplies neither.
   - Keep both version 0 forms. A newer address alone can withdraw a route. An empty card withdraws both claims where replacement works.
   - Verify ID and signature first. Pick the latest event before parsing its content. A newer unknown form leaves no usable route.
   - For a route, show one answering relay, the local observation time, the signed time, the signer and the full ID. Hide discovery paths.
   - Recheck at send time with no contact filter. A partial or full answer stops the send. So does an observed event too far ahead for that key.
   - Compare the winning claim with the opened pin and the locally approved inbox before recording any upload. Never fall back to the private path.
   - Reader AUTH names the exact WSS origin. The relay must challenge on connection. It must take a wrap without learning the sender's delivery key through AUTH.
   - A public read without a store shows claims from pinned senders. It fetches no packages. Check approval before recording any receipt, even for local files.
   - Keep the store choice independent. A public inbox never supplies a missing store. A private run still handles old notices.
   - A relay may omit a later event. Receipt of an OK proves no delivery. The inbox sees network addresses, timing and the recipient key.
   - In a test the inbox kept a wrap and answered false. Report its answer. It may still deliver the notice.
   - Keep public inbox refusal text out of assistant output, including a CLOSED after AUTH. A public refusal never calls for changing a private host.
   - An OK needs a boolean and a string. A null for either leaves delivery unknown. Keep the public upload key in both cases.
   - The existing pin stores entered identity words. It cannot attest to a call, the holder of a key or who can read a package.
   - A separate first-contact design must cover a key entered alone, the basis for each pin and the address words required by bean.
   - The hybrid test exchanges a share and signed reply over two loopback inboxes and separate stores. The host binary and offline bean stay unchanged.

38. **Review requests and block a delivery key locally (2026-12-17).** [Build four](plans/2026-12-17-requests-and-blocks.md) extends 37 for bean 0.9.
   - An unknown sender could cause repeated refusals. A pinned contact could cause a fetch at an approved store. The reader needs control of both.
   - Reuse the inbox query and signed seal. A new command makes viewing unknown senders a separate choice. It accepts no store or output folder.
   - Show sorted delivery public keys and counts of distinct unseen wraps. A count measures neither people nor packages. Hide claims and relay refusal text.
   - The relay still sees AUTH. A full answer can hide older notices. Listing requests keeps receipts unchanged, including old and unreadable entries.
   - A failed export could look like an empty set. Fail both listing commands on output errors. Stop before dialing if the AUTH warning fails.
   - A block applies to a verified seal signer in one folder. Apply it before consulting a pin, considering a store or checking a local file.
   - Match the signer only. A valid outer key looks the same at entry. Warn the person that blocking it leaves the sender unblocked.
   - Never write a receipt for a blocked delivery. A block alone causes no failure. Check expiry again when the relay answers.
   - Only the person adds or removes a full key at the terminal. Warn that unblocking can allow a later fetch. Keep pins unchanged.
   - Keep one sorted set sealed to the existing delivery key. A thousand keys fit one NIP-44 message. Check the same seal in plain mode.
   - Use the folder lock. Sync, rename and sync the folder. Report an uncertain save. Refuse unreadable lists before querying or pruning.
   - An absent file means no blocks for existing folders. Losing the file or restoring an old one can undo a block.
   - Anyone with the plain key can replace the list. Other folders and older clients ignore it. A different sender key has its own standing.
   - Nothing is published. A block changes no remote copy, protocol message, card, outgoing send or saved file.
   - Test a request, a block, a later pin and a retry after unblocking in the hybrid exchange. Keep the trial with two people separate.

39. **Run an open reference host alongside private service (2026-12-20).** This extends 36 to 38 for [build five](plans/2026-12-20-open-host.md) of bean 0.9.
   - The client can name public origins. Our private path could serve neither origin without disclosing the shared secret.
   - Use the same relay and store with an explicit open gate. Keep private startup, its addresses and its statement. Deploy neither change here.
   - The 560-line check still measures `relay.go` and `store.go` together. They now have 558 lines by that rule.
   - Socket admission moved to `host.go` for both gates. Startup and locking moved to `state.go` so both modes check layout before cleanup.
   - That count excludes these moves and the new policy in `open.go`. Review those files too.
   - Across those five files, the count grew from 726 to 1030. This also excludes the command and HTTP handlers in `main.go` and `blob.go`.
   - Separate the processes and state trees. Allow only an empty folder or an empty lock alone at first start. Refuse a mode conflict before sweeping. Existing private roots retain their lock file.
   - Check ancestors before creating the folder and again under lock. An interrupted start can leave just a lock above another service.
   - Check the full layout before sweeping either mode. A missing directory could otherwise cost every surviving upload.
   - Refuse old nested stores. A running upload can remove its temporary file. Report other cleanup failures. Only omitted private options inherit service paths. An explicitly empty path stops startup.
   - An operator must choose named readers or all readers at startup. Named readers can be probed. An empty file suspends service to readers.
   - Anyone can submit a signed wrap for a hosted key. Check the exact relay and challenge for reads. Each reader sees only their own inbox.
   - A file hash lets anyone fetch the bytes. Keep the write code separate. Require a fresh sender choice, even with a plain key.
   - Use one origin and code on a private line. The client sends only the code on PUT. Never echo public store refusals.
   - A shared code lets its holders fill the store. Replace it on restart. A signed upload names a hostname, without its port.
   - A separate upload key lets the sender request deletion after rotation. Other live records preserve the file. A refused retry may leave unconfirmed keys.
   - In either mode, never infer absence from a failed directory read. Check the record limit again under the commit lock. Report failed removal.
   - Publish a [separate statement](OPEN-HOST.md#public-statement-for-an-open-host). The operator and TLS endpoint can link traffic. The seal protects the package.
   - The loopback trial uses synthetic records and distinct routes. Another tool signs test events. The trial with two people remains open.

40. **Read the public store's upload and delete replies (2026-12-21).** This amends 36 for public stores.
   - One store returned 201 for a new file and 204 for a delete. A fetch after that delete returned 404.
   - Allow 200 or 201 for a public upload. Read back the bytes by hash at the chosen origin before sending any notice.
   - Require 200 or 204 for every public delete and then a 404 for the fetch. Show each actual answer. Any other result keeps the upload keys.
   - Another store returned 200 for a delete and still served the bytes on the next fetch. A later 404 cannot prove erasure.
   - The private path, the notice and the choice of store stay as in 36.

41. **Let a sender choose one disposable inbox key (2026-12-21).** This extends 37 and 40.
   - Two outside inboxes accepted reader AUTH but refused the default write. One took a notice after a fresh key signed its challenge.
   - Choose `send -disposable-auth` for one public inbox and store. No card, saved option, failure or relay response makes that choice.
   - Show the choice before opening a key or contacting services. Check the route and the stored bytes as before.
   - Open the inbox after read-back. A slow upload would otherwise hold an idle socket. On failure the sender keeps the upload key.
   - Sign one challenge with a fresh independent key. Use the exact origin and current time. Require a matching positive reply before sending once.
   - The notice still identifies its sender by the inner seal. The relay sees the network address, timing and recipient key.
   - Reader AUTH, cards, private delivery and file formats stay unchanged. A relay acknowledgement cannot prove receipt.
   - In a synthetic test the receiving client checked a share and a signed reply. The local card fixture supplied both routes.
   - The trial still needs real participants, live card checks and evidence for each inbox's reader policy.

42. **Use one mode per hostname (2026-12-22).** This clarifies 39.
   - A trial paused an idle private service, ran a named-reader host on the same hostname and restored private service.
   - [Keep the hostname](OPEN-HOST.md#choose-the-hostname) for a replacement. Keep separate processes, configuration, credentials and state.
   - Use different hostnames when both services must run together. The signed `server` tag omits the port and path.
   - This changes no wire format, client choice or default. The trial with two people remains open.

43. **A reader may use an inbox that challenges late (2026-12-31).** This changes 37 in one point.
   - Of six public relays checked, one sent a challenge on connection. So a reader had few inboxes to choose from.
   - After three silent seconds on a public inbox, the client asks for one notice by the reader's key. Then it signs the challenge as before.
   - The request shows the relay the reader's key a moment before AUTH shows the same key.
   - An answer without a challenge ends the run, and so does a notice that comes before the sign-in. Anyone could ask such an inbox for the same notices.
   - The private host and the sender's disposable AUTH do not change.

44. **Fix what the audit before v0.4.0 found (2026-12-31).** Three reviewers read the code and attacked local builds of it. None found a leak, a bypass of a pin or a block, or a downgrade.
   - An empty `-dir` meant the person's own folder. Now it is refused, as in bean and bean-packs.
   - `take-back` gave the client's own words as words of a public store. Now only a private host's words are what "it said".
   - The next step after `card find -out` left out `-dir` and printed any path. Now it names the folder, and prints only a path that is safe to copy.
   - The host took a wrap that no client reads: a signature in upper case, an expiration with a leading zero, or a time before 1970. A stranger could make each `receive` exit 1 for a week. The host now refuses the three forms.
   - The reader signs no challenge that is over 1 KiB or that did not come whole.
   - Left for later: repeated flags that take the last value, and a FIFO as a contact file. Another tool's wrap on an outside relay makes `receive` exit 1. It stops no good package.

45. **One mailbox on an open host holds one answer (2026-12-31).** A second lap of the audit looked at a host that serves every key.
   - A stranger could send 1000 notices dated five minutes ahead. They came first in each answer, and hid each good notice for two days with no word to anyone.
   - Now an open host refuses a notice for a mailbox that holds 1000. The sender hears that it is full, and still has the file. A private host does not change.
   - A stranger can still fill one mailbox, all 10,000 notices or all 64 sockets. That delays delivery. It reads and changes nothing. The way out is another inbox on a new card.
   - A request with a limit of 0 reads no file.
   - The lap also found three faults in 43 and 44. The probe could go out after the challenge. A notice before the sign-in was passed over. A failed dial to a private host was given as its words. All three are fixed.
   - A third lap broke the first form of the cap: senders at one moment passed it together. The count now runs under the lock of the store, and skips what has expired.

46. **The help says the order of flags (2026-12-31).** An audit before bean 0.9.0 found one wrong line in `bean-deliver help`. It said to put `-store` first, and the program then refused the command with exit 2. Nothing was sent. The help now gives the order for `send` and `receive`, and says that a card may state an inbox. No tag is needed for this alone. Entry 47 changes the program, and needs one.

47. **One stranger cannot stop an inbox, and no notice waits unseen (2026-12-31).** A reviewer read the delivery side as the author of Nostr would. This corrects a line of 44.
   - **A wrap that grows.** The host wrote each byte that is not UTF-8 as six. A stranger's wrap of 16 KB then passed the reader's 64 KiB. Each `receive` stopped until it expired, and the sender still heard "OK". The host now refuses a wrap that it would not store as it was signed, or that would not fit in an answer.
   - **A large wrap elsewhere.** An outside relay can hold an event past 64 KiB. The client now passes over that one event, and reads the rest. A message can be 1 MiB there. A private host keeps its 64 KiB.
   - **Pages.** NIP-01 lets a relay give fewer events than were asked for, and many give 300 or 500. An older notice then stayed there with no word. The client now asks for older ones, up to about 5000. When more may wait, or the relay fails after its first answer, it says so and reads what came.
   - **Left as it is.** BUD-11 now asks for base64url with no padding in the header of an upload, and BUD-02 for a 201. The client sends the older form, which the stores of the trial take. A strict store would refuse with an error, and nothing would be lost.

48. **The host builds with Go 1.27.5 (2026-12-31).** Entry 23 left the flake at Go 1.27.4, since no branch of nixpkgs had 1.27.5. Now nixos-unstable has it, so `flake.lock` moves. A host that is built with Nix gets the two fixes of the standard library with its next release.

49. **The guards run in six parts, and `accept` runs on bean 0.9.0 (2026-12-31).** CI took out the guards one by one on one machine. That came to 29 minutes of its 30, and four runs of today were stopped. Now six machines take a part each. `make guards` alone still runs them all. `make accept` moves from bean 0.8.9 to the release of today.

50. **Four small faults at the relays (2026-12-31).** A second reviewer read the delivery side as the author of Nostr would. Nothing was lost by any of them.
   - **"More may wait" only where it may.** Two notices of one second, with nothing older, gave that warning. A full answer at time zero gave none. The client now warns for a repeated answer of 20 or more, or when older notices show that the relay had left some out. A relay that gives fewer than 20 at a time, all of one second and with nothing older, still gets no warning.
   - **A large event keeps no bytes.** The client kept 64 KiB for each event that it passed over. About 1000 of them then used up the room for the inbox. Now it keeps the place alone.
   - **The lower id first.** NIP-01 orders events of one second by id. The host ordered them by expiration.
   - **One large event no longer hides a relay's packs.** `bean-packs` stopped at a message past 64 KiB, and so lost the whole answer. As in 47, it now passes over that one event, and a message can be 1 MiB.
