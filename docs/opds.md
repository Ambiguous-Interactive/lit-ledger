# EPUB catalogs for reading devices

Open **Reading devices** in the signed-in account menu. Select a library, name
the credential for your device, and select **Create credential**. Save the
displayed URLs, username, and password before leaving the page. You can create
a separate credential for each device or library.

In KOReader, open **OPDS catalog** from the file manager, choose **Add catalog**,
and enter **Catalog URL**, the username, and the password. Use the server's
HTTPS address for a remote catalog. An empty catalog means the selected
library has no published EPUB copies to download. **Revoke** in Lit Ledger
removes a credential and blocks future catalog and download requests from
devices using it.

## Sync newly published EPUBs in KOReader

To download new EPUBs in bulk, add **KOReader download sync URL** as a
catalog with the same username and password. Select **Sync catalog** for that
entry. In the OPDS menu, choose **Set sync folder**, then **Sync all
catalogs**.

If you already have a credential, append `?sort=recent` to its `/opds` URL.
For an existing sync catalog, edit its URL to use the newest-first feed.
KOReader stops when it reaches the copy that was first in the previous
sync, so it can miss new EPUBs in an alphabetical feed.

Before syncing a large batch, use **Set max number of files to sync** to
raise KOReader's default limit of 50. Later syncs can skip copies beyond the
limit. Download any missed copies directly from the catalog.

## Resume reading on another KOReader device

Turn on **Sync reading positions in KOReader** when creating a credential.
In each KOReader client, open **Progress sync**, set **Custom sync server**
to the **Progress sync server** URL from Reading devices, then log in with
that device’s credential. Choose **Binary matching** and download the same
published EPUB from OPDS on both devices. Download the copy again if you
acquired it before turning on progress sync. Push progress on the first
device and pull progress on the second to resume at the exact position.
Your profile data export includes your saved positions, including positions
for editions that are no longer available to download.

Each device can use its own credential for the same Lit Ledger account
and library. Revoking a credential also disables progress reads and writes
from that device. Published editions have independent positions. When a
sampled checksum matches more than one present or former published copy,
progress sync for that checksum is unavailable. After an upgrade, the
server indexes existing copies in the background. A missing or changed
copy, including a detached copy, keeps progress sync unavailable for its
library until the original bytes are restored. The server logs the affected
asset ID and retries indexing. Files removed before the upgrade have no
checksum record. Use a current OPDS download on both devices.

KOReader’s stock protocol sends no update ID. Lit Ledger recognizes exact
replays of updates the server already accepted and preserves any newer
position. A different position can move backward. Clients that need to
revisit a previously sent position on the same device can send a fresh
UUID in the `Idempotency-Key` header and reuse it on retries. Lit Ledger
retains retry receipts for at least 35 days and accepts up to 2,000
new updates per reader in a rolling day. This accommodates the stock
client’s 200-entry offline queue.

KOReader v2026.07.1 can treat positions with the same rounded percentage
as already synchronized, even when their exact locators differ.
[KOReader progress plugin](https://github.com/koreader/koreader/blob/v2026.07.1/plugins/kosync.koplugin/main.lua)

## Browse and search

To find an EPUB, open the catalog menu in KOReader and select **Search**.
Enter part of its title, an author's name, or words from its curated
description. A search with no results means
the current library has no published EPUBs with a matching title, author, or
description.
Open the catalog menu and choose **Sort** → **Recently added** to see the
newest copies published to the library first. Choose **Title** to return to
alphabetical order. Both options also work in title-search results. Starting
a new search keeps the selected order.

To browse curated collections, use **Add catalog** again and enter
**Collections URL** with the same username and password. If you already
have an OPDS credential, append `/browse` to its `/opds` URL to get the
Collections URL.
Select **All EPUBs** to open the full catalog, or select a collection to see
its published EPUB copies. Search within a collection matches titles,
authors, and descriptions in that collection. A collection can be empty if
none of its books has a published
EPUB.

## Protocol

`GET /opds/browse` serves an OPDS 1.2 Atom navigation feed. Its first page
links to **All EPUBs**, followed by up to 50 curated collections from the
credential's library. Follow `next` to browse more collections.
Collection names sort alphabetically using the database's lowercase rules.
Each collection links to `/opds?collection={id}`. A collection ID with no
match in the credential's library returns 404. The navigation feed
and collection views support HEAD and use the same Basic authentication and
cache policy as the acquisition feed. The acquisition feed's `start` link
points to the navigation feed.

`GET /opds` serves an OPDS 1.2 Atom acquisition feed for one library, with up to
50 copies per page and a `next` link when another page is available. Each entry
has a copy ID, the book's authors, the book's description when one is curated,
and an acquisition link to
`/opds/epubs/{id}`. Author elements carry the author-role names in the
library's author order (sort name, then ID), so devices show who wrote the
book; books without author records list none. Acquisitions
serve `application/epub+zip` and support byte ranges. Both routes support HEAD.
Feed titles and acquisition filenames carry a copy ID so devices can
distinguish editions and separate downloads that share a title.
The feed's `updated` timestamp is the newest publication or book edit time
across the whole filtered catalog or collection, so a copy that lands on a
later page still bumps it, an out-of-range page still carries it, and a
curator's title or description edit moves it even without a new
publication. The navigation feed's timestamp covers the newest collection
edit the same way. Feeds, the OpenSearch description and covers send an `ETag` derived from their exact
bytes, and all of them honor `If-None-Match` with a `304 Not Modified` answer; only the feeds
carry a `Last-Modified` and therefore honor `If-Modified-Since`. Responses are
`Cache-Control: private, no-cache`, so a client may store them but must
revalidate before each use. The `Last-Modified` comparison uses whole-second
HTTP-date precision, and the timestamp does not follow author-role or
collection-membership changes, nor membership changes inside search results
— a title, author, or description edit can move a copy into or out of the
matches without moving the feed's timestamp. A device that must observe
those immediately should revalidate with the ETag it stored —
the ETag changes with every byte of the response, so a copy whose presence
in the results changed never revalidates as unchanged when the client sends
`If-None-Match`. The server indexes each
served cover's digest where the bytes are first produced, so a cover
revalidation that matches is answered from that one indexed row without
opening the stored EPUB again — on object-storage deployments, the repeat
read that would otherwise be billed per catalog refresh simply does not
happen. Downloads stay uncacheable and are sent with
`Cache-Control: private, no-store`. Credentials are
sent via HTTP Basic authentication with username `lit-ledger` and the generated
password. The server checks current library access on each request.

Published local EPUBs with a supported embedded cover include an
`http://opds-spec.org/image` link to `/opds/epubs/{id}/cover` in catalog,
collection, and search results. The server recognizes JPEG, PNG, GIF, and
static WebP covers declared in the EPUB package and serves them as JPEG.
For GIF covers, it uses the first frame. GET and HEAD use the
same private cache policy and library credential as the EPUB download.
Publication succeeds when a cover is absent, invalid, or exceeds the cover
processing limits. This upgrade lets the server recheck earlier publications
without a recognized cover in the background at startup. If a stored EPUB is
unreadable or differs from the catalog's size or checksum, the server retries
it on a later pass. Refresh the OPDS catalog after the files have been checked.

The feed's `search` link points to `/opds/search.xml`, an OpenSearch
description that supports GET and HEAD with the same credential. The URL
template sends `q` to the acquisition feed. The feed matches literal text
within titles, author-role names, and curated descriptions, including
punctuation, and trims
surrounding whitespace. An author matches under either the displayed name
or its sort spelling, in any ASCII letter case; editors and other roles do
not match. Case matching follows the database's rules, which ignore ASCII
case in
default configurations. A nonempty query can contain up to 1,024 bytes after
trimming. An empty query returns all published EPUB copies in the current
collection or, from the full catalog, all published EPUB copies in the
library. Pagination links carry the active query and collection. The search
description advertised by the feed keeps the selected sort and collection in
the template. A malformed query or collection ID returns 400.

Acquisition feeds advertise a **Sort** facet with **Title** and **Recently
added**. The default is alphabetical using the database's lowercase rules.
`sort=recent` orders by the time each copy was published to Lit Ledger,
newest first. Copies with the same publication time retain title order.
Original titles, book IDs, and copy IDs break ties.
Switching sort resets the page and keeps `q`. The `self` and `next` links
include the selected sort. Unsupported nonempty `sort` values return 400.

## Absolute search URLs

For readers that require an absolute OpenSearch template, set
`OPDS_PUBLIC_ORIGIN` in the server environment to the scheme, hostname, and
port used by reading devices. Use the ASCII spelling for an internationalized
hostname and four decimal octets for an IPv4 address. For example, set
`OPDS_PUBLIC_ORIGIN=https://books.example.com:8443` if devices connect to
`https://books.example.com:8443/opds`. Use the public HTTPS origin when a
reverse proxy terminates TLS. With the bundled Docker Compose setup, set
the variable in the Compose environment and recreate the Lit Ledger container.

Reading devices uses the configured origin for its URLs when you create a
credential.
The configured origin supplies the destination for authenticated search
requests regardless of incoming host or proxy headers. Leave the variable
unset to keep relative templates for KOReader, including deployments reached
at multiple addresses. Clients that require an absolute template may skip
search discovery with that default.

## Credential API

A web bearer session can issue, list, and revoke its owner's credentials
through the [JSON API](openapi.yaml). The creation response reveals the password
once. Out-of-scope or unpublished copy IDs return 404. Missing, invalid, or
revoked credentials receive 401 with a Basic challenge.

[OPDS Catalog 1.2 specification](https://specs.opds.io/opds-1.2.html) ·
[KOReader OPDS client source](https://github.com/koreader/koreader/blob/master/plugins/opds.koplugin/opdsbrowser.lua)
