# Roadmap

The open paths of this repository are in bean's roadmap: `docs/ROADMAP.md` of `Conscious-Repository/bean`. This file lists the builds of this repository that have a plan, in order. A person or an assistant can run a plan, one phase at a time. The reasons are in [DECISIONS.md](DECISIONS.md).

**Public packs for bean 0.9.** [Browse from one relay](../cmd/bean-packs/README.md#start-with-one-relay) is in `cmd/bean-packs/v0.2.0` (decision 31).

**Keep a public claim (decision 32).** `find -keep` can save one signed event from a file or a fresh relay search. The person chooses its full ID. Bean can link that event to a private comparison separately.

**Live check on 2026-12-15.** A fresh reader with one public relay found 13 announcements. After a separate key check, `find` confirmed them. The reader kept one event, then fetched its pack from a separately chosen HTTPS host. Bean compared synthetic readings offline. A separate verifier checked the signed link and reproduced both results.

The loopback trial also used a second signer and a separate Blossom mirror. The public run used one publisher. The reader tag `cmd/bean-packs/v0.2.0` includes both `browse` and `find -keep`. It changes no delivery client or host.

**Changing addresses (decision 34).** A card never moves a pin. Check standing permissions in bean separately. Both peers need bean 0.8.13 or later and `bean-deliver` v0.3.0 or later to send hybrid packages.

**Test a hybrid exchange (decision 35).** Run `make cross BEAN=/absolute/path/to/bean` with a hybrid build of bean. See the [test requirements](../README.md#check-the-code). Two test peers use a host on loopback. They exchange a sealed share and reply. The first peer checks the reply offline and stops before accepting it.

**Released on 2026-12-15.** The [two client changes](plans/2026-12-14-hybrid-addresses.md) shipped together in `cmd/bean-deliver/v0.3.0`. A hybrid pin stops a classical package before upload. The host and the card format stay the same.

**Separate stores (decision 36).** [Name a store in the notice](plans/2026-12-16-named-store.md) adds an optional origin inside the seal.
The reader must choose that origin independently. The hybrid loopback test now also uses a different store in each direction.

**Separate inboxes (decision 37).** [Put a route on the signed card](plans/2026-12-17-signed-route.md).
Each reader can name one public relay. Senders check the latest returned claim against the opened pin and their own relay choice.
A reader can see store claims before choosing where to fetch. The loopback test uses two inboxes, two stores and a separate card relay.

**Requests and local blocks (decision 38).** [Review requests and block a delivery key locally](plans/2026-12-17-requests-and-blocks.md).
The reader can list unpinned senders without fetching packages. A local block wins over a pin.
Upgrade each reader and set blocks in each folder. The hybrid test now checks the block before allowing a pending share through.

**Open host (decisions 39 and 42).** [Run an open reference host](plans/2026-12-20-open-host.md) with separate state.
[Keep one hostname](OPEN-HOST.md#choose-the-hostname) when one service replaces the other. Use different hostnames to run both at once.
The operator chooses hosted readers and gives writers a separate grant. Anyone who knows the file hash can fetch its bytes.
Use the [open statement](OPEN-HOST.md#public-statement-for-an-open-host) for that service. Private mode remains the default.

**Public stores and sender AUTH (decisions 40 and 41).** Accept both public Blossom success replies and verify read-back.
A sender can choose a fresh authentication key for one public inbox connection. The default still sends without AUTH.
A synthetic exchange checked the share and reply through outside services. The test used a local card relay.

**Any key can read (decisions 43 to 45).** The client signs in at public relays that wait for a request before they challenge.
One mailbox of an open host holds one full answer, so a flood cannot hide a notice behind it.

**Released on 2026-12-31.** `cmd/bean-deliver/v0.4.0` holds decisions 36 to 38, 40, 41, 43 and 44. Decisions 39, 42 and 45 are in the host.
`cmd/bean-deliver/v0.4.1` holds the client's part of decision 47: a large event on a public relay, and older notices. The host's part needs a restart.
A synthetic exchange ran on this client with a third-party card relay, inbox and store. It used no server of this project.

**Released on 2027-01-01.** `cmd/bean-deliver/v0.4.2` and `cmd/bean-packs/v0.2.1` hold the clients' parts of decision 50. The order of notices is in the host. No peer has to update for it.

**Bean 0.9.** Its checks are in [bean's roadmap](https://github.com/Conscious-Repository/bean/blob/main/docs/ROADMAP.md).
Keep the check by voice until a separate design covers pins by key alone.
