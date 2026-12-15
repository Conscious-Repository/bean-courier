# Roadmap

The open paths of this repository are in bean's roadmap: `docs/ROADMAP.md` of `Conscious-Repository/bean`. This file lists the builds of this repository that have a plan, in order. A person or an assistant can run a plan, one phase at a time. The reasons are in [DECISIONS.md](DECISIONS.md).

**Public packs for bean 0.9.** [Browse from one relay](../cmd/bean-packs/README.md#start-with-one-relay) is in the source tree (decision 31). The tag `cmd/bean-packs/v0.1.1` predates this command.

**Keep a public claim (decision 32).** `find -keep` can save one signed event from a file or a fresh relay search. The person chooses its full ID. The feature awaits a reader release. Bean can link that event to a private comparison separately.

**Live check on 2026-12-15.** A fresh reader with one public relay found 13 announcements. After a separate key check, `find` confirmed them. The reader kept one event, then fetched its pack from a separately chosen HTTPS host. Bean compared synthetic readings offline. A separate verifier checked the signed link and reproduced both results.

The loopback trial also used a second signer and a separate Blossom mirror. The public run used one publisher. The private exchange trial remains separate. A new reader tag must include both `browse` and `find -keep`.

**Changing addresses (decision 34).** A card never moves a pin. Check standing permissions in bean separately. Both peers need C2 to send hybrid packages.

**Test a hybrid exchange (decision 35).** Run `make cross BEAN=/absolute/path/to/bean` with a hybrid build of bean. See the [test requirements](../README.md#check-the-code). Two test peers use a host on loopback. They exchange a sealed share and reply. The first peer checks the reply offline and stops before accepting it.

| # | Bet | Plan | Why now |
|---|---|---|---|
| 1 | `bean-deliver` holds a reader address of either kind, and `send` takes a package sealed either way. | [The client takes hybrid addresses](plans/2026-12-14-hybrid-addresses.md) | bean 0.8.13 will make hybrid reader keys. C1 and C2 are in review. The client tag and any trial on a public relay stay with the owner. |
