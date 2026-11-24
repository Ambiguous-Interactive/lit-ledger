# Session 237 — KOReader OPDS handoff

Main was clean at `97024d4` and
[CI Success passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45474722138/job/138734837474).
[PR #230](https://github.com/Ambiguous-Interactive/lit-ledger/pull/230) closed the
local reviewed EPUB intake issue. [Issue #188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188)
still needs catalog discovery, acquisition, and exact progress sync on a
second client. This handoff records the starting point at the work-session limit.

The next observable outcome is an invited reader adding an OPDS catalog
in KOReader and downloading an authorized clean EPUB using a revocable
credential for that library. KOReader recognizes Atom acquisition links
and the EPUB media type. Use the generic OPDS acquisition relation for an
authenticated download and use Basic authentication over HTTPS.
[KOReader OPDS browser](https://github.com/koreader/koreader/blob/master/plugins/opds.koplugin/opdsbrowser.lua)
· [OPDS Catalog 1.2](https://specs.opds.io/opds-1.2.html)

The existing published EPUB routes require web bearer sessions. Introduce a
dedicated reader credential with library and capability scope and validate it
against current membership on every OPDS request. Reuse the clean publication
predicate and existing byte-serving and download audit path. Update the
route-classification contract for the separate authentication boundary.

Implementation and live KOReader verification are outstanding. Progress sync,
offline replay, intentional backward movement, and locator isolation after
edition replacement also remain open in #188.
