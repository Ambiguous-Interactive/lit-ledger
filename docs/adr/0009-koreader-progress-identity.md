# ADR-0009 · KOReader progress identity

## Context

[Issue #188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188)
needs exact resume on a device using a published EPUB. A KOReader request
sends a sampled MD5, an XPointer, a percentage, and device details. Reusing
the book ID for a locator would put a position from one edition into
another edition. Matching by file name would depend on how the client
names its download. [KOReader document matching](https://github.com/koreader/koreader/blob/v2026.07.1/plugins/kosync.koplugin/main.lua)

## Decision

Use the immutable published asset ID for exact positions. Compute the
stock KOReader binary digest from verified bytes for new publications.
Index earlier publications, including detached copies that still have
stored bytes, and leave their aliases in place after removal. Progress
requires a complete index for the credential’s library and a checksum
that identifies one copy. A collision stays ambiguous after either copy
is removed. Files removed before the upgrade cannot be indexed.

Opt in at credential creation. Hash the random OPDS password as before
and, when opted in, store a separate SHA-256 hash of the KOReader wire
key. Authorize access using the current credential, user, grant, library,
and clean published attachment in the same database snapshot as the
position. Record credential issue and revocation with their capability.

Keep the private current position and retry receipts in separate tables.
A client-generated update ID distinguishes retries from a later return to
the same location. Stock KOReader requests use an exact payload identity.
Receipts stay for 35 days, covering the stock client’s 28-day queue, and
new updates share a daily per-reader limit with room for the client’s
200-entry backlog. PostgreSQL serializes writes from one reader before
the transaction snapshot so an asynchronous queue drain can complete
without exhausting serialization retries.
Start work-level reading status only when no status exists and retain all
subsequent explicit work-level changes.

The SQLite and PostgreSQL migrations are additive. An earlier binary can
still handle existing catalogs and credentials when rolled back. The
aliases persist for the life of the library. Current positions and receipts are
owned by the reader and can outlive the corresponding published copy. The
reader’s account erasure or removal of the library deletes those records.
