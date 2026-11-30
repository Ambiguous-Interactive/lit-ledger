# ADR 0008 — Private local EPUB staging

## Decision

Scope a staging session to the uploader and the destination library. The
uploader generates a UUID and uses it for both reservation and transfer.
Repeating a reservation with the same file name, size, and SHA-256 returns
its current state. An interrupted transfer can be resent from the start.
This follows the retry semantics of PUT.
[HTTP Semantics §9.2.2](https://www.rfc-editor.org/rfc/rfc9110.html#section-9.2.2)

The reservation commits to an immutable byte count and digest. The
server verifies both while streaming bytes through the local provider.
That provider places a complete file at its final private key by atomic
rename. A database error after the rename leaves the session
`uploading`. A retry writes the same verified bytes to the same key
and completes the database transition. Replaying a completed transfer
also repairs a missing or replaced file. Rejected sessions keep a record
until the bytes have been discarded and their reservation released.

Catalog, format, search, and download queries have no connection to
staged sessions. `uploaded` reports transfer integrity. The status
includes owner-only title and first creator suggestions after the
background format check. Malware scanning and edition review are still
required before publication. Status,
transfer, and discard require current write access and matching uploader
identity. Audit events carry the session ID, actor, library, and transition.

A single staging file is limited to 50 MiB. A library can reserve up to
32 pending sessions and 512 MiB. Reservation checks happen inside a short
database transaction. PostgreSQL takes a row lock on the target library.
SQLite starts the write transaction immediately. File transfer runs
outside the transaction. Content operations for the same session are
serialized across processes that share the local root. Linux and macOS
use advisory file locks, and Windows uses exclusive byte-range locks.
Each session has its own lock outside the staging directory. A brief
registry lock serializes opening and removing those files and is released
before any transfer. Releasing a session lock removes its file. The
startup and hourly sweeps also remove unused locks that survived a
process interruption. A transfer has a ten-minute read deadline.
[PostgreSQL locking clauses](https://www.postgresql.org/docs/current/sql-select.html#SQL-FOR-UPDATE-SHARE)
· [Advisory file locks](https://man7.org/linux/man-pages/man2/flock.2.html)
· [Windows file locks](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-lockfileex)

The local server keeps the staging root across restarts. A transfer has
its own private directory so retry and discard can remove scratch files
from an interrupted process. A successful account erasure scrubs upload
metadata in the account transaction and retains a cleanup record until the
files are removed. The startup and hourly sweeps also reclaim reservations
from contributors who have lost their write grant and retry failed
discards. Failed file cleanup keeps the reservation charged. The owner's
data export includes upload status and metadata.

Uploaded rows without suggestions form the durable format-check queue.
Local validation runs at startup, after a completed transfer, and on a
one-minute retry. It holds the session's existing file guard, verifies
the stored byte count and SHA-256, and reads the EPUB identification,
container XML, and default package metadata with bounded ZIP reads.
Validation leaves book content compressed. An invalid format rejects the
session. Missing or changed bytes return the session to `uploading` so
the uploader can restore the reserved bytes using the same upload ID.
Temporary processing errors leave the row eligible for a background retry.
A write grant is required when recording
the result. The [W3C EPUB 3.3 container specification](https://www.w3.org/TR/epub-33/#sec-ocf)
defines identification and the package lookup.

An opt-in malware worker scans format-checked bytes through a private local
ClamAV socket. It streams the same bytes it verifies against the reserved
digest, holds the session guard, and rechecks write access when recording the
verdict. New uploads wake the worker for first scans. Interrupted or failed
scans run again on startup or on the next minute tick.
Only a complete clean reply records a clean result. A detection rejects the
session, which makes it eligible for the existing private cleanup. The worker
records terminal verdicts without daemon diagnostics or detection names.
[ClamAV streaming protocol](https://docs.clamav.net/manual/Usage/ClamdProtocol.html)

An uploader can save an explicit catalog choice after a clean scan. The
book must belong to the upload's library. An existing edition must be a
digital EPUB of that book. A distinct edition choice is recorded on the
private session for later publication. Deleting a target clears its
foreign key. An existing-edition choice never becomes a new-edition
choice through deletion. Discarding the upload or erasing the uploader
clears the stored choice.

Publication records a pending asset before copying to an independent
library object key. It verifies length and digest again and holds the
stage guard through the final database commit. That transaction rechecks
the write grant and current choice, attaches the asset, and completes the
staging receipt. A distinct edition and the asset commit together. The
receipt's terminal staging state lets older binaries remove the old staged
bytes without touching the library-owned copy. Cleanup removes unfinished
copies and objects whose library or edition was deleted. Account erasure
clears attribution and the private receipt for a published asset. The
cleanup worker also clears attribution for accounts erased during a
rollback to a version without publication support.

The copy is synced on a writable, root-relative handle before the
catalog commits. Unix storage syncs the containing directory after
creation and removal. Publication uses synchronous PostgreSQL commits
and a pinned SQLite writer with full WAL synchronization, then restores
the existing SQLite setting for other writes.
[Filesystem synchronization](https://man7.org/linux/man-pages/man2/fsync.2.html)
· [SQLite synchronous setting](https://www.sqlite.org/pragma.html#pragma_synchronous)

Publication also checks the newly copied EPUB for a declared JPEG or PNG
cover. A valid ZIP member path commits with the attachment. OPDS opens the
same authorized EPUB for a cover request and re-encodes the raster as JPEG.
The verified EPUB stays the only media object, so backup and detach cover
both uses of the file. Two concurrent raster operations share a process-wide
budget within the upload service. Missing and invalid images leave publication
available. A temporary read failure leaves the copy eligible for publication
retry.

After upgrades, a background worker checks older clean attachments using the
same parser. It verifies the catalog size and SHA-256 before reading the
cover. An atomic update records either the member path or a completed check
without a usable cover. Failed reads or verification leave the copy eligible
for a later pass. A conditional update rechecks the current attachment and
the verified storage identity before writing either result.

S3 requires its own multipart lifecycle.
