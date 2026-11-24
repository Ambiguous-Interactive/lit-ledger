# Recover a moved Calibre cover

Older Lit Ledger imports can store a path to `cover.jpg` without enough
information to identify the Calibre copy that supplied it. If the cover has
since moved and a sync leaves it missing, a server operator can recover it from
an independently verified copy.

1. Open the catalog book and note its Lit Ledger ID from the page URL. Open
   **Edit book** and copy the previous **Cover Image Path**. Proceed only if you
   can verify that this was the old Calibre cover and the book has no cover
   selected by a curator.
2. As a site admin, find the registered source ID and path in
   `GET /api/calibre/libraries`. Identify the original book in a pre-move
   Calibre backup or other historical record. Compare its UUID with the current
   book in that registered source and check that the current cover is the one
   to restore. Calibre's listing shows the book ID, UUID, and cover. Run it
   against each copy you are comparing. [Calibre CLI manual](https://manual.calibre-ebook.com/generated/en/calibredb.html#list)

   ```bash
   calibredb list --with-library '/path/to/calibre-library' \
     --for-machine --fields title,authors,uuid,cover
   ```

   Calibre IDs are local to their libraries and can be reused. A matching title
   and ID alone are insufficient. If you cannot verify the original UUID,
   leave the mapping as it is.

3. Back up Lit Ledger's database and stop the server before running recovery.
   Pause edits in Calibre until recovery finishes. Use the upgraded Lit Ledger
   binary and the same database file and Calibre mounts the server uses. The
   database must already have been migrated by the upgraded server. Substitute
   the values you verified for the examples below.

   ```bash
   lit-ledger recover-calibre-cover \
     --db /path/to/lit-ledger.db \
     --calibre-library 4 --calibre-book 27 --book 135 \
     --source-uuid 'b4ad6abe-0fdb-4c66-bedb-b34d81f4a3d5' \
     --previous-cover 'Author/Old Title (27)/cover.jpg'
   ```

   For Docker, run the same command with the upgraded image and the server's
   existing database and Calibre volume mounts. Use paths as seen inside the
   container.

4. Restart Lit Ledger. Open the book as a library member to confirm that its
   cover matches the verified copy. Sync the selected Calibre library and
   check the cover again.

The command checks the registered mapping, the current Calibre UUID and
readable cover, and the book's saved cover path before writing. It refuses a
source UUID that conflicts with an existing binding. Recovery records the
verified UUID for future syncs and selects that mapping for the cover. A later
edit to the catalog cover path or URL clears the selection. Removing the
chosen Calibre source clears its recovered cover. You can then select a new
cover in **Edit book**.
