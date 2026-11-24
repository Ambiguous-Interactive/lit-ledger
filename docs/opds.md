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

A web bearer session can issue, list, and revoke its owner's credentials
through the [JSON API](openapi.yaml). The creation response reveals the password
once. Out-of-scope or unpublished copy IDs return 404. Missing, invalid, or
revoked credentials receive 401 with a Basic challenge.

[OPDS Catalog 1.2 specification](https://specs.opds.io/opds-1.2.html) ·
[KOReader OPDS client source](https://github.com/koreader/koreader/blob/master/plugins/opds.koplugin/opdsbrowser.lua)
