# Roadmap

The open paths of this repository are in bean's roadmap: `docs/ROADMAP.md` of `Conscious-Repository/bean`. This file lists the builds of this repository that have a plan, in order. A person or an assistant can run a plan, one phase at a time. The reasons are in [DECISIONS.md](DECISIONS.md).

| # | Bet | Plan | Why now |
|---|---|---|---|
| 1 | `bean-deliver` holds a reader address of either kind, and `send` takes a package sealed either way. | [The client takes hybrid addresses](plans/2026-12-14-hybrid-addresses.md) | bean 0.8.13 will make hybrid reader keys. C1 adds the addresses. C2 still needs to read hybrid packages and refuse a classical package for a hybrid pin. |
