// Seed data for Lit Ledger. Books, members, loans, requests, sync jobs,
// storage backends, import/export providers, and default library settings.

const BOOKS = [
  { id: "bk_4af2", title: "The Phoenix Project", author: "Gene Kim", year: 2013, genre: "Tech", pages: 432, isbn: "978-0988262508", physical: 2, digital: 1, available: 1, rating: 4.5, palette: ["#1a3a52", "#e8a23a"], style: "oreilly" },
  { id: "bk_9d11", title: "Project Hail Mary", author: "Andy Weir", year: 2021, genre: "Sci-Fi", pages: 476, isbn: "978-0593135204", physical: 1, digital: 2, available: 0, rating: 4.7, palette: ["#0d0d20", "#f8a35b"], style: "starfield" },
  { id: "bk_2c83", title: "Pride and Prejudice", author: "Jane Austen", year: 1813, genre: "Classic", pages: 432, isbn: "978-0141439518", physical: 3, digital: 1, available: 2, rating: 4.6, palette: ["#7a3a4c", "#f3dcc6"], style: "classic" },
  { id: "bk_5e7b", title: "Designing Data-Intensive Applications", author: "Martin Kleppmann", year: 2017, genre: "Tech", pages: 616, isbn: "978-1449373320", physical: 1, digital: 1, available: 0, rating: 4.8, palette: ["#3a4a2e", "#d6c39a"], style: "oreilly" },
  { id: "bk_a1c4", title: "The Midnight Library", author: "Matt Haig", year: 2020, genre: "Fiction", pages: 304, isbn: "978-0525559474", physical: 2, digital: 2, available: 1, rating: 4.2, palette: ["#1f2d44", "#cfdfe8"], style: "minimal" },
  { id: "bk_7f23", title: "Sapiens", author: "Yuval Noah Harari", year: 2014, genre: "History", pages: 464, isbn: "978-0062316097", physical: 2, digital: 1, available: 1, rating: 4.4, palette: ["#d9c897", "#2b2a26"], style: "minimal" },
  { id: "bk_3b91", title: "Dune", author: "Frank Herbert", year: 1965, genre: "Sci-Fi", pages: 688, isbn: "978-0441172719", physical: 4, digital: 2, available: 3, rating: 4.7, palette: ["#a8531e", "#1c0d05"], style: "epic" },
  { id: "bk_8e45", title: "Educated", author: "Tara Westover", year: 2018, genre: "Memoir", pages: 352, isbn: "978-0399590504", physical: 1, digital: 1, available: 1, rating: 4.5, palette: ["#5d6b3a", "#f0ecd8"], style: "minimal" },
  { id: "bk_6d12", title: "The Pragmatic Programmer", author: "David Thomas, Andrew Hunt", year: 1999, genre: "Tech", pages: 352, isbn: "978-0135957059", physical: 2, digital: 0, available: 2, rating: 4.6, palette: ["#9a3a3a", "#f0e1c4"], style: "classic-tech" },
  { id: "bk_b4d8", title: "Mountains Beyond Mountains", author: "Tracy Kidder", year: 2003, genre: "Biography", pages: 336, isbn: "978-0812973013", physical: 1, digital: 1, available: 0, rating: 4.4, palette: ["#264a4a", "#e0d6b4"], style: "minimal" },
  { id: "bk_e2a7", title: "Klara and the Sun", author: "Kazuo Ishiguro", year: 2021, genre: "Fiction", pages: 304, isbn: "978-0593318171", physical: 2, digital: 1, available: 1, rating: 4.0, palette: ["#e8a23a", "#1f2d3b"], style: "minimal" },
  { id: "bk_c5f1", title: "Atomic Habits", author: "James Clear", year: 2018, genre: "Self-help", pages: 320, isbn: "978-0735211292", physical: 3, digital: 2, available: 2, rating: 4.5, palette: ["#f4e2bd", "#1a1a1a"], style: "bold-type" },
  { id: "bk_4a09", title: "Cloud Atlas", author: "David Mitchell", year: 2004, genre: "Fiction", pages: 528, isbn: "978-0375507250", physical: 1, digital: 0, available: 1, rating: 4.3, palette: ["#4a6a8a", "#f0e8d4"], style: "minimal" },
  { id: "bk_d3e6", title: "The Soul of a New Machine", author: "Tracy Kidder", year: 1981, genre: "Tech", pages: 304, isbn: "978-0316491976", physical: 1, digital: 0, available: 1, rating: 4.5, palette: ["#1c2638", "#d6b76a"], style: "vintage-tech" },
  { id: "bk_f7b2", title: "Becoming", author: "Michelle Obama", year: 2018, genre: "Memoir", pages: 448, isbn: "978-1524763138", physical: 2, digital: 1, available: 1, rating: 4.7, palette: ["#2a2825", "#e8d4a6"], style: "portrait" },
  { id: "bk_1f8c", title: "The Three-Body Problem", author: "Liu Cixin", year: 2008, genre: "Sci-Fi", pages: 400, isbn: "978-0765382030", physical: 2, digital: 2, available: 0, rating: 4.3, palette: ["#1a1a3a", "#d8c886"], style: "starfield" },
  { id: "bk_9c4e", title: "Thinking, Fast and Slow", author: "Daniel Kahneman", year: 2011, genre: "Psychology", pages: 512, isbn: "978-0374533557", physical: 1, digital: 1, available: 1, rating: 4.4, palette: ["#f0e6d2", "#1a1a1a"], style: "bold-type" },
  { id: "bk_5b73", title: "Norwegian Wood", author: "Haruki Murakami", year: 1987, genre: "Fiction", pages: 296, isbn: "978-0375704024", physical: 2, digital: 0, available: 2, rating: 4.2, palette: ["#3a5d3a", "#f0e8d4"], style: "watercolor" },
  { id: "bk_8a91", title: "Crafting Interpreters", author: "Robert Nystrom", year: 2021, genre: "Tech", pages: 640, isbn: "978-0990582939", physical: 1, digital: 1, available: 0, rating: 4.9, palette: ["#7a3a8a", "#f0e1c4"], style: "oreilly" },
  { id: "bk_3d52", title: "The Overstory", author: "Richard Powers", year: 2018, genre: "Fiction", pages: 502, isbn: "978-0393635522", physical: 1, digital: 1, available: 1, rating: 4.1, palette: ["#3a5d3a", "#d8c886"], style: "nature" },
  { id: "bk_e6c8", title: "Bad Blood", author: "John Carreyrou", year: 2018, genre: "Tech", pages: 352, isbn: "978-1524731656", physical: 1, digital: 1, available: 1, rating: 4.6, palette: ["#9a1a1a", "#1a1a1a"], style: "bold-type" },
  { id: "bk_2b14", title: "Circe", author: "Madeline Miller", year: 2018, genre: "Fiction", pages: 400, isbn: "978-0316556347", physical: 2, digital: 1, available: 2, rating: 4.5, palette: ["#c2862b", "#1f0a0a"], style: "classic" },
  { id: "bk_7e30", title: "The Body Keeps the Score", author: "Bessel van der Kolk", year: 2014, genre: "Psychology", pages: 464, isbn: "978-0143127741", physical: 1, digital: 2, available: 0, rating: 4.6, palette: ["#5a6a7a", "#e0d6b4"], style: "minimal" },
  { id: "bk_a8d5", title: "Hyperion", author: "Dan Simmons", year: 1989, genre: "Sci-Fi", pages: 482, isbn: "978-0553283686", physical: 1, digital: 1, available: 1, rating: 4.5, palette: ["#0a1e3a", "#c2862b"], style: "starfield" },
  { id: "bk_b2f9", title: "Station Eleven", author: "Emily St. John Mandel", year: 2014, genre: "Fiction", pages: 352, isbn: "978-0804172448", physical: 2, digital: 1, available: 1, rating: 4.3, palette: ["#13343b", "#e7c878"], style: "nature" },
  { id: "bk_c1a3", title: "The Name of the Wind", author: "Patrick Rothfuss", year: 2007, genre: "Fantasy", pages: 662, isbn: "978-0756404741", physical: 2, digital: 2, available: 2, rating: 4.6, palette: ["#1b2a40", "#caa24a"], style: "epic" },
];

const USERS = [
  { id: "u_01", name: "Maya Okonkwo", email: "maya@theambiguous.co", role: "admin", joined: "2024-02-14", loans: 3, avatar: "M", color: "#9a5224" },
  { id: "u_02", name: "Theo Larsen", email: "theo@theambiguous.co", role: "member", joined: "2024-03-02", loans: 2, avatar: "T", color: "#5f7d3f" },
  { id: "u_03", name: "Priya Raman", email: "priya@theambiguous.co", role: "member", joined: "2024-03-15", loans: 3, avatar: "P", color: "#4f6e9f" },
  { id: "u_04", name: "Jasper Wu", email: "jasper@theambiguous.co", role: "member", joined: "2024-04-01", loans: 1, avatar: "J", color: "#b07d12" },
  { id: "u_05", name: "Nadia Voss", email: "nadia@theambiguous.co", role: "member", joined: "2024-04-22", loans: 4, avatar: "N", color: "#7a3a8a" },
  { id: "u_06", name: "Felix Brand", email: "felix@theambiguous.co", role: "member", joined: "2024-05-10", loans: 2, avatar: "F", color: "#3a5d3a" },
  { id: "u_07", name: "Ines Park", email: "ines@theambiguous.co", role: "member", joined: "2024-06-04", loans: 6, avatar: "I", color: "#b3402b" },
  { id: "u_08", name: "Owen Vasquez", email: "owen@theambiguous.co", role: "member", joined: "2024-07-19", loans: 0, avatar: "O", color: "#1f5d8e" },
  { id: "u_09", name: "Riley Mensah", email: "riley@theambiguous.co", role: "member", joined: "2024-09-01", loans: 3, avatar: "R", color: "#864618" },
  { id: "u_10", name: "Sage Mori", email: "sage@theambiguous.co", role: "member", joined: "2024-11-12", loans: 1, avatar: "S", color: "#4a6a8a" },
  { id: "u_11", name: "Drew Hollis", email: "drew@theambiguous.co", role: "member", joined: "2025-01-08", loans: 2, avatar: "D", color: "#7a5b3d" },
  { id: "u_12", name: "Adya Bose", email: "adya@theambiguous.co", role: "member", joined: "2025-02-21", loans: 4, avatar: "A", color: "#557a48" },
];

// loans seed (active library state)
const LOANS = [
  { id: "ln_a1", bookId: "bk_9d11", userId: "u_03", kind: "physical", checkedOut: "2026-05-12", dueDate: "2026-06-09", status: "active", copy: "copy 2 of 1", progress: 0.62, page: 296 },
  { id: "ln_a2", bookId: "bk_5e7b", userId: "u_02", kind: "physical", checkedOut: "2026-05-03", dueDate: "2026-06-01", status: "overdue", copy: "copy 1 of 1", progress: 0.3 },
  { id: "ln_a3", bookId: "bk_1f8c", userId: "u_07", kind: "digital", checkedOut: "2026-05-20", dueDate: "2026-06-03", status: "active", copy: "epub · device 1" },
  { id: "ln_a4", bookId: "bk_c5f1", userId: "u_05", kind: "physical", checkedOut: "2026-05-18", dueDate: "2026-06-15", status: "active", copy: "copy 2 of 3" },
  { id: "ln_a5", bookId: "bk_7e30", userId: "u_03", kind: "digital", checkedOut: "2026-05-19", dueDate: "2026-06-02", status: "active", copy: "epub · device 2", format: "epub", progress: 0.45, readerPage: 4, downloaded: true, fileSize: "2.6 MB" },
  { id: "ln_a6", bookId: "bk_b4d8", userId: "u_06", kind: "physical", checkedOut: "2026-04-28", dueDate: "2026-05-26", status: "overdue", copy: "copy 1 of 1" },
  { id: "ln_a7", bookId: "bk_8a91", userId: "u_12", kind: "digital", checkedOut: "2026-05-21", dueDate: "2026-06-04", status: "active", copy: "pdf" },
  { id: "ln_a8", bookId: "bk_3b91", userId: "u_05", kind: "physical", checkedOut: "2026-05-15", dueDate: "2026-06-12", status: "active", copy: "copy 3 of 4" },
  { id: "ln_a9", bookId: "bk_d3e6", userId: "u_03", kind: "physical", checkedOut: "2026-05-22", dueDate: "2026-06-19", status: "active", copy: "copy 1 of 1", progress: 0.18, page: 54 },
];

// digital requests (the request feature → coordinates with sync engine)
const REQUESTS = [
  { id: "rq_01", bookId: "bk_9d11", userId: "u_04", format: "epub", requested: "2026-05-24 09:12 PT", status: "queued", position: 2 },
  { id: "rq_02", bookId: "bk_5e7b", userId: "u_11", format: "pdf", requested: "2026-05-23 16:40 PT", status: "approved" },
  { id: "rq_03", bookId: "bk_1f8c", userId: "u_05", format: "epub", requested: "2026-05-22 11:05 PT", status: "queued", position: 1 },
];

// ebook sync jobs — fulfillment work handed to the third-party engine.
// states: queued → syncing → fulfilled | failed (retrying)
const SYNC_JOBS = [
  { id: "job_7f3a", kind: "fulfill", bookId: "bk_5e7b", userId: "u_11", format: "pdf", state: "fulfilled", at: "2026-05-25 13:58 PT", attempt: 1, ms: 2140 },
  { id: "job_91c2", kind: "fulfill", bookId: "bk_7e30", userId: "u_03", format: "epub", state: "syncing", at: "2026-05-25 14:31 PT", attempt: 1 },
  { id: "job_3b8e", kind: "return", bookId: "bk_a1c4", userId: "u_11", format: "epub", state: "fulfilled", at: "2026-05-25 12:02 PT", attempt: 1, ms: 880 },
  { id: "job_d521", kind: "fulfill", bookId: "bk_b4d8", userId: "u_09", format: "epub", state: "failed", at: "2026-05-25 11:40 PT", attempt: 3, error: "engine timeout · license server" },
  { id: "job_a07f", kind: "metadata", bookId: "bk_c1a3", state: "fulfilled", at: "2026-05-25 09:15 PT", attempt: 1, ms: 410 },
];

const ACTIVITY = [
  { id: "ev_01", at: "2026-05-25 14:32 PT", actor: "u_03", action: "checked out", target: "bk_9d11", kind: "loan" },
  { id: "ev_02", at: "2026-05-25 14:18 PT", actor: "u_01", action: "added", target: "bk_a8d5", kind: "catalog" },
  { id: "ev_03", at: "2026-05-25 11:04 PT", actor: "u_07", action: "returned", target: "bk_f7b2", kind: "loan" },
  { id: "ev_04", at: "2026-05-25 09:51 PT", actor: "u_05", action: "requested digital", target: "bk_5e7b", kind: "request" },
  { id: "ev_05", at: "2026-05-24 17:22 PT", actor: "u_11", action: "renewed", target: "bk_a1c4", kind: "loan" },
  { id: "ev_06", at: "2026-05-24 16:45 PT", actor: "u_06", action: "overdue 3d", target: "bk_b4d8", kind: "alert" },
];

// ── Cloud / storage backends ────────────────────────────────────────────────
const STORAGE_BACKENDS = {
  local: {
    id: "local", label: "Local disk", sub: "node filesystem · /var/lib/litledger",
    fields: [["path", "/var/lib/litledger/assets"], ["free space", "284 GB"]],
    health: "ok", note: "fine for a single box. no redundancy.",
  },
  s3: {
    id: "s3", label: "AWS S3", sub: "s3://litledger-prod-assets · us-west-2",
    fields: [["bucket", "litledger-prod-assets"], ["region", "us-west-2"], ["encryption", "SSE-KMS"], ["cdn", "CloudFront d2x…"]],
    health: "ok", note: "recommended for cloud deploys. versioned, encrypted at rest.",
  },
  s3compat: {
    id: "s3compat", label: "S3-compatible", sub: "Cloudflare R2 / MinIO / Backblaze",
    fields: [["endpoint", "r2.cloudflarestorage.com"], ["bucket", "litledger"], ["encryption", "SSE-C"]],
    health: "ok", note: "any S3 API. bring your own endpoint.",
  },
};

// what lives in storage
const ASSET_BREAKDOWN = [
  { label: "epub / pdf files", count: "1,284", size: "21.4 GB", color: "var(--accent)" },
  { label: "cover images", count: "3,247", size: "1.9 GB", color: "var(--info-500)" },
  { label: "nightly backups", count: "30", size: "8.2 GB", color: "var(--ok-500)" },
];

// ── Import / export providers ───────────────────────────────────────────────
const PROVIDERS = [
  { id: "librarything", label: "LibraryThing", colorVar: "--p-librarything", glyph: "LT", kind: "service", state: "connected", last: "imported 3,102 · may 18", formats: "TSV / JSON API" },
  { id: "goodreads", label: "Goodreads", colorVar: "--p-goodreads", glyph: "GR", kind: "service", state: "available", last: "shelf export (csv)", formats: "CSV export" },
  { id: "storygraph", label: "The StoryGraph", colorVar: "--p-storygraph", glyph: "SG", kind: "service", state: "available", last: "csv export", formats: "CSV export" },
  { id: "calibre", label: "Calibre", colorVar: "--p-calibre", glyph: "Cal", kind: "service", state: "connected", last: "synced metadata.db · may 24", formats: "metadata.db / OPDS" },
  { id: "openlibrary", label: "Open Library", colorVar: "--p-openlibrary", glyph: "OL", kind: "service", state: "connected", last: "isbn enrichment on", formats: "JSON API" },
];

const RAW_FORMATS = [
  { id: "csv", label: "CSV", sub: "spreadsheet-friendly, one row per title" },
  { id: "json", label: "JSON", sub: "full records incl. copies & licenses" },
  { id: "sqlite", label: "SQLite .db", sub: "the whole catalogue as a portable database" },
];

// ── Default library settings ────────────────────────────────────────────────
const DEFAULT_SETTINGS = {
  requestsEnabled: true,         // library-level toggle for the request feature
  digitalAutoApprove: false,     // approve digital requests without a human
  physicalLoanDays: 28,
  digitalLoanDays: 14,
  maxConcurrentLoans: 4,
  reminderDays: 3,
  allowRenewals: true,
  storageBackend: "s3",          // local | s3 | s3compat
  syncEngineConnected: true,
  syncIntervalMin: 15,
  deployTarget: "aws",           // aws | self-hosted  (drives the smart S3 hint)
};

const SYNC_ENGINE = {
  name: "Thorium Fulfillment Engine",
  protocol: "OPDS 2.0 + LCP",
  endpoint: "https://fulfil.litledger.dev/v2",
  region: "us-west-2",
  credential: "kms:alias/litledger-sync",
};

// ── Acquisition requests (patron asks the library to ADD a title it doesn't own) ──
// lifecycle: review → approved → ordered → available | declined
const ACQUISITIONS = [
  { id: "aq_01", userId: "u_05", title: "The Creative Act: A Way of Being", author: "Rick Rubin", isbn: "978-0593652886", format: "ebook", note: "keeps coming up in design reviews", status: "review", requested: "2026-05-24 10:20 PT" },
  { id: "aq_02", userId: "u_07", title: "Tomorrow, and Tomorrow, and Tomorrow", author: "Gabrielle Zevin", isbn: "", format: "physical", note: "", status: "ordered", requested: "2026-05-20 15:02 PT" },
  { id: "aq_03", userId: "u_03", title: "A Pattern Language", author: "Christopher Alexander", isbn: "978-0195019193", format: "physical", note: "studio reference", status: "approved", requested: "2026-05-22 09:14 PT" },
];

const CURRENT_PATRON = "u_03"; // Priya, for the patron + mobile apps

Object.assign(window, {
  BOOKS, USERS, LOANS, REQUESTS, SYNC_JOBS, ACTIVITY, ACQUISITIONS,
  STORAGE_BACKENDS, ASSET_BREAKDOWN, PROVIDERS, RAW_FORMATS,
  DEFAULT_SETTINGS, SYNC_ENGINE, CURRENT_PATRON,
});
