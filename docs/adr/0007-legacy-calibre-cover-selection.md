# ADR 0007 — Legacy Calibre cover selection

## Decision

A legacy catalog path can survive a move even when its Calibre mapping has
neither a UUID nor a previously observed ebook digest. Recovery requires the
server operator to verify the original UUID independently, then match it
against the current entry in the registered library. The current catalog
cover must still match the previous Calibre path. The normal sync threshold
for adopting a legacy mapping stays in place. An offline SQLite command uses
the operator's existing access to the catalog database and Calibre mount.

The cover path and selected mapping are saved with the verified source UUID
in one transaction. A relative path can occur in several registered
libraries, so the catalog keeps the selected mapping ID alongside the path.
The cover endpoint uses only that mapping while the selection is in effect.
It still requires access to the catalog book. If the selected source is
withdrawn, the cover is unavailable until that source is verified again.
Deleting the selected mapping clears the catalog cover and invalidates its
cached image in the same transaction. A curator edit to either cover field
clears the selection.

Recovery observes the cover alone. When it reactivates or changes an asset
root, it withdraws the mapping's tracked formats in the same transaction.
The next normal sync verifies those files before making them available.
