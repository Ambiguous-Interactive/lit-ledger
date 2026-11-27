# EPUB catalogs for reading devices

Open **Reading devices** in the signed-in account menu. Select a library, name
the credential for your device, and select **Create credential**. Save the
displayed URL, username, and password before leaving the page. You can create
a separate credential for each device or library.

In KOReader, open **OPDS catalog** from the file manager, choose **Add catalog**,
and enter those three values. Use the server's HTTPS address for a remote
catalog. An empty catalog means the selected library has no published EPUB
copies to download. **Revoke** in Lit Ledger removes a credential and blocks
future catalog and download requests from devices using it.

To find an EPUB, open the catalog menu in KOReader and select **Search**.
Enter part of its title. A search with no results means the current library
has no published EPUBs with matching titles. Open the catalog menu and
choose **Sort** → **Recently added** to see the newest copies published to
the library first. Choose **Title** to return to alphabetical order. Both
options also work in title-search results.

## Protocol

`GET /opds` serves an OPDS 1.2 Atom acquisition feed for one library, with up to
50 copies per page and a `next` link when another page is available. Each entry
has a copy ID and an acquisition link to `/opds/epubs/{id}`. Acquisitions
serve `application/epub+zip` and support byte ranges. Both routes support HEAD.
Feed titles and acquisition filenames carry a copy ID so devices can
distinguish editions and separate downloads that share a title.
The feed and downloads are private and disable HTTP caching. Credentials are
sent via HTTP Basic authentication with username `lit-ledger` and the generated
password. The server checks current library access on each request.

The feed's `search` link points to `/opds/search.xml`, an OpenSearch
description that supports GET and HEAD with the same credential. The URL
template sends `q` to the acquisition feed. The feed matches literal text
within titles, including punctuation, and trims surrounding whitespace.
Case matching follows the database's rules, which ignore ASCII case in
default configurations. A nonempty query can contain up to 1,024 bytes after
trimming. An empty query returns the full catalog. Pagination links carry the
active query. A malformed query returns 400.

Acquisition feeds advertise a **Sort** facet with **Title** and **Recently
added**. The default is alphabetical. `sort=recent` orders by the time each
copy was published to Lit Ledger, newest first. Copies with the same
publication time retain title order, with book and copy IDs breaking ties.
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

Reading devices displays the configured catalog URL when you create a
credential. Use that same URL when adding the catalog to each reader.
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
