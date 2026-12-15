# Roadmap

The open paths of this repository are in bean's roadmap: `docs/ROADMAP.md` of `Conscious-Repository/bean`. This file lists the builds of this repository that have a plan, in order. A person or an assistant can run a plan, one phase at a time. The reasons are in [DECISIONS.md](DECISIONS.md).

**Public packs for bean 0.9.** [Browse from one relay](../cmd/bean-packs/README.md#start-with-one-relay) is in the source tree (decision 31). The tag `cmd/bean-packs/v0.1.1` predates this command.

**Keep a public claim (decision 32).** `find -keep` can save one signed event from a file or a fresh relay search. The person chooses its full ID. The feature awaits a reader release. Bean can link that event to a private comparison separately.

The loopback test covers discovery, a choice of publisher, a fetch and an offline comparison. A public announcement and a live run still need a publisher and a relay. The reader needs a new tag before a versioned install includes `browse`.

| # | Bet | Plan | Why now |
|---|---|---|---|
| 1 | `bean-deliver` holds a reader address of either kind, and `send` takes a package sealed either way. | [The client takes hybrid addresses](plans/2026-12-14-hybrid-addresses.md) | bean 0.8.13 will make hybrid reader keys. The client of today refuses their addresses and their packages. |
