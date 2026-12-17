// store.jsx — the live state for the whole prototype.
// One React context shared by admin, patron, and mobile apps so a checkout
// on the patron side shows up on the admin side, a request spawns a sync job,
// approving the job fulfills the loan, etc.

const StoreContext = React.createContext(null);
const useStore = () => React.useContext(StoreContext);

const LS_KEY = "litledger.proto.v2";
const uid = (p) => p + "_" + Math.random().toString(36).slice(2, 6);
const nowStamp = () => {
  const d = new Date();
  const mm = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  const hh = String(d.getHours()).padStart(2, "0");
  const mi = String(d.getMinutes()).padStart(2, "0");
  return `2026-${mm}-${dd} ${hh}:${mi} PT`;
};
const addDays = (n) => {
  const d = new Date(2026, 4, 26);
  d.setDate(d.getDate() + n);
  return d.toISOString().slice(0, 10);
};

function buildInitial() {
  return {
    settings: { ...DEFAULT_SETTINGS },
    books: BOOKS.map((b) => ({ ...b })),
    loans: LOANS.map((l) => ({ ...l })),
    requests: REQUESTS.map((r) => ({ ...r })),
    syncJobs: SYNC_JOBS.map((j) => ({ ...j })),
    activity: ACTIVITY.map((a) => ({ ...a })),
    shelf: { reading: ["bk_5e7b", "bk_3d52"], want: ["bk_8e45", "bk_f7b2", "bk_3d52", "bk_2c83"], finished: ["bk_8e45", "bk_7f23", "bk_c5f1", "bk_9c4e", "bk_e6c8"] },
    acquisitions: ACQUISITIONS.map((a) => ({ ...a })),
    prefs: {
      reader: { theme: "paper", font: "serif", size: 19, leading: 1.7, width: 660 },
      notifications: { dueReminders: true, holdReady: true, newArrivals: false, teamActivity: true },
    },
  };
}

function loadPersisted() {
  try {
    const raw = localStorage.getItem(LS_KEY);
    if (!raw) return null;
    const p = JSON.parse(raw);
    if (!p || !p.settings || !Array.isArray(p.books)) return null;
    return p;
  } catch (e) { return null; }
}

function StoreProvider({ children }) {
  const [state, setState] = React.useState(() => {
    const base = buildInitial();
    const persisted = loadPersisted();
    if (!persisted) return base;
    const pr = persisted.prefs || {};
    return {
      ...base, ...persisted,
      settings: { ...base.settings, ...persisted.settings },
      shelf: { ...base.shelf, ...(persisted.shelf || {}) },
      acquisitions: persisted.acquisitions || base.acquisitions,
      prefs: {
        reader: { ...base.prefs.reader, ...(pr.reader || {}) },
        notifications: { ...base.prefs.notifications, ...(pr.notifications || {}) },
      },
    };
  });
  const [toasts, setToasts] = React.useState([]);
  const timers = React.useRef([]);
  const stateRef = React.useRef(state);

  React.useEffect(() => {
    stateRef.current = state;
  }, [state]);

  const applyStateTransition = (transition) => {
    const current = stateRef.current;
    const result = transition(current) || {};
    const hasNextState = Object.prototype.hasOwnProperty.call(result, "nextState");
    const nextState = hasNextState ? result.nextState : current;
    const committed = result.committed ?? nextState !== current;
    if (!committed || nextState === current) {
      return { ...result, committed: false, nextState: current };
    }
    stateRef.current = nextState;
    setState(nextState);
    return { ...result, committed: true, nextState };
  };

  const updateState = (produce) => applyStateTransition((s) => ({ nextState: produce(s) }));

  // persist core state (not toasts / timers)
  React.useEffect(() => {
    try { localStorage.setItem(LS_KEY, JSON.stringify(state)); } catch (e) {}
  }, [state]);

  React.useEffect(() => () => timers.current.forEach(clearTimeout), []);

  const toast = (msg, tone = "ok") => {
    const id = uid("t");
    setToasts((t) => [...t, { id, msg, tone }]);
    const h = setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 4200);
    timers.current.push(h);
  };

  const pushActivity = (actor, action, target, kind) => {
    const event = { id: uid("ev"), at: nowStamp(), actor, action, target, kind };
    updateState((s) => ({ ...s, activity: [event, ...s.activity] }));
  };

  // ── actions ───────────────────────────────────────────────────────────────
  const api = {
    setSetting: (k, v) => updateState((s) => ({ ...s, settings: { ...s.settings, [k]: v } })),

    setStorageBackend: (id) => {
      updateState((s) => ({ ...s, settings: { ...s.settings, storageBackend: id } }));
      toast(`storage backend → ${STORAGE_BACKENDS[id].label}`, "info");
    },

    // patron checks out a physical copy
    checkoutPhysical: (bookId, userId = CURRENT_PATRON) => {
      const result = applyStateTransition((s) => {
        const book = s.books.find((b) => b.id === bookId);
        if (!book || book.available <= 0) return { nextState: s };
        const loan = { id: uid("ln"), bookId, userId, kind: "physical", checkedOut: addDays(0), dueDate: addDays(s.settings.physicalLoanDays), status: "active", copy: `copy ${book.physical - book.available + 1} of ${book.physical}`, progress: 0 };
        const books = s.books.map((b) => b.id === bookId ? { ...b, available: b.available - 1 } : b);
        return { nextState: { ...s, books, loans: [loan, ...s.loans] } };
      });
      if (!result.committed) {
        toast("no copies available", "warn");
        return false;
      }
      pushActivity(userId, "checked out", bookId, "loan");
      toast("checked out · pick up on floor 3");
      return true;
    },

    returnLoan: (loanId) => {
      const result = applyStateTransition((s) => {
        const loan = s.loans.find((l) => l.id === loanId);
        if (!loan) return { nextState: s };
        const books = loan.kind === "physical"
          ? s.books.map((b) => b.id === loan.bookId ? { ...b, available: Math.min(b.physical, b.available + 1) } : b)
          : s.books;
        return { nextState: { ...s, books, loans: s.loans.filter((l) => l.id !== loanId) }, loan };
      });
      if (!result.committed || !result.loan) return;
      pushActivity(result.loan.userId, "returned", result.loan.bookId, "loan");
      toast("returned · thanks");
    },

    renewLoan: (loanId) => {
      updateState((s) => ({ ...s, loans: s.loans.map((l) => l.id === loanId ? { ...l, dueDate: addDays(l.kind === "digital" ? s.settings.digitalLoanDays : s.settings.physicalLoanDays), status: "active" } : l) }));
      toast("renewed · due date extended");
    },

    // patron requests a digital copy → may auto-approve (→ sync job) or queue
    requestDigital: (bookId, format = "epub", userId = CURRENT_PATRON) => {
      const reqId = uid("rq");
      const requested = nowStamp();
      const result = applyStateTransition((s) => {
        const auto = s.settings.digitalAutoApprove;
        const queued = s.requests.filter((r) => r.bookId === bookId && r.status === "queued").length;
        const req = { id: reqId, bookId, userId, format, requested, status: auto ? "approved" : "queued", position: auto ? undefined : queued + 1 };
        return { nextState: { ...s, requests: [req, ...s.requests] }, auto };
      });
      pushActivity(userId, "requested digital", bookId, "request");
      if (result.auto) { api._spawnFulfillJob(bookId, userId, format, reqId); toast("requested · auto-approved, syncing now", "info"); }
      else toast("request received · you're in the queue", "info");
      return reqId;
    },

    // patron asks the library to ACQUIRE a title it doesn't own yet
    requestAcquisition: ({ title, author = "", isbn = "", format = "ebook", note = "", userId = CURRENT_PATRON }) => {
      const id = uid("aq");
      const requested = nowStamp();
      updateState((s) => ({ ...s, acquisitions: [{ id, userId, title, author, isbn, format, note, status: "review", requested }, ...s.acquisitions] }));
      pushActivity(userId, "requested acquisition", title, "request");
      toast("request submitted · the librarian will review it", "info");
      return id;
    },

    // admin moves an acquisition along: review → approved → ordered → available
    setAcquisitionStatus: (id, status) => {
      const result = applyStateTransition((s) => {
        const acquisition = s.acquisitions.find((a) => a.id === id);
        if (!acquisition) return { nextState: s };
        const pals = [["#3a4a2e", "#d6c39a"], ["#1f2d44", "#cfdfe8"], ["#7a3a4c", "#f3dcc6"], ["#264a4a", "#e0d6b4"], ["#1b2a40", "#caa24a"]];
        const newBook = status === "available" && !acquisition.bookId
          ? { id: uid("bk"), title: acquisition.title, author: acquisition.author || "—", year: 2025, genre: "New arrival", pages: 320, isbn: acquisition.isbn || "—", physical: acquisition.format === "ebook" ? 0 : 2, digital: acquisition.format === "physical" ? 0 : 2, available: acquisition.format === "ebook" ? 0 : 2, rating: 0, palette: pals[Math.floor(Math.random() * pals.length)], style: "minimal", isNew: true }
          : null;
        let books = s.books;
        const acquisitions = s.acquisitions.map((a) => {
          if (a.id !== id) return a;
          let bookId = a.bookId;
          if (status === "available" && !bookId && newBook) {
            bookId = newBook.id;
            books = [newBook, ...books];
          }
          return { ...a, status, bookId };
        });
        return { nextState: { ...s, acquisitions, books } };
      });
      if (!result.committed) return;
      const msg = { approved: "approved for acquisition", ordered: "marked as ordered", available: "now available · patron notified" }[status] || ("status → " + status);
      toast(msg, status === "available" ? "ok" : "info");
    },

    declineAcquisition: (id) => { updateState((s) => ({ ...s, acquisitions: s.acquisitions.map((a) => a.id === id ? { ...a, status: "declined" } : a) })); toast("acquisition declined", "warn"); },

    // admin approves a queued request → hands a fulfill job to the sync engine
    approveRequest: (reqId) => {
      const result = applyStateTransition((s) => {
        const info = s.requests.find((x) => x.id === reqId);
        if (!info) return { nextState: s };
        return { nextState: { ...s, requests: s.requests.map((x) => x.id === reqId ? { ...x, status: "approved", position: undefined } : x) }, info };
      });
      if (!result.committed || !result.info) return;
      api._spawnFulfillJob(result.info.bookId, result.info.userId, result.info.format, reqId);
      toast("approved · sync job dispatched", "info");
    },

    declineRequest: (reqId) => {
      updateState((s) => ({ ...s, requests: s.requests.map((x) => x.id === reqId ? { ...x, status: "declined", position: undefined } : x) }));
      toast("request declined", "warn");
    },

    // create a fulfillment job and run it through the engine (simulated async)
    _spawnFulfillJob: (bookId, userId, format, reqId) => {
      const jobId = uid("job");
      const queuedAt = nowStamp();
      updateState((s) => ({ ...s, syncJobs: [{ id: jobId, kind: "fulfill", bookId, userId, format, state: "queued", at: queuedAt, attempt: 1, reqId }, ...s.syncJobs] }));
      const t1 = setTimeout(() => updateState((s) => ({ ...s, syncJobs: s.syncJobs.map((j) => j.id === jobId ? { ...j, state: "syncing" } : j) })), 1100);
      const t2 = setTimeout(() => {
        const loanId = uid("ln");
        updateState((s) => {
          const loan = { id: loanId, bookId, userId, kind: "digital", checkedOut: addDays(0), dueDate: addDays(s.settings.digitalLoanDays), status: "active", copy: `${format} · device 1`, progress: 0 };
          return {
            ...s,
            syncJobs: s.syncJobs.map((j) => j.id === jobId ? { ...j, state: "fulfilled", ms: 2600 } : j),
            requests: s.requests.map((r) => r.id === reqId ? { ...r, status: "ready" } : r),
            loans: [loan, ...s.loans],
          };
        });
        pushActivity(userId, "fulfilled digital", bookId, "request");
        toast("sync complete · copy delivered");
      }, 3200);
      timers.current.push(t1, t2);
    },

    retryJob: (jobId) => {
      updateState((s) => ({ ...s, syncJobs: s.syncJobs.map((j) => j.id === jobId ? { ...j, state: "syncing", attempt: (j.attempt || 1) + 1, error: undefined } : j) }));
      const t = setTimeout(() => {
        updateState((s) => ({ ...s, syncJobs: s.syncJobs.map((j) => j.id === jobId ? { ...j, state: "fulfilled", ms: 1900 } : j) }));
        toast("retry succeeded");
      }, 2400);
      timers.current.push(t);
    },

    syncNow: () => {
      toast("manual sync started · reconciling licenses", "info");
      const id = uid("job");
      const startedAt = nowStamp();
      updateState((s) => ({ ...s, syncJobs: [{ id, kind: "reconcile", state: "syncing", at: startedAt, attempt: 1 }, ...s.syncJobs] }));
      const t = setTimeout(() => {
        updateState((s) => ({ ...s, syncJobs: s.syncJobs.map((j) => j.id === id ? { ...j, state: "fulfilled", ms: 1450 } : j) }));
        toast("sync complete · catalogue reconciled");
      }, 2600);
      timers.current.push(t);
    },

    saveToShelf: (bookId, shelf = "want") => {
      updateState((s) => {
        if (s.shelf[shelf].includes(bookId)) return s;
        return { ...s, shelf: { ...s.shelf, [shelf]: [bookId, ...s.shelf[shelf]] } };
      });
      toast("saved to your shelf");
    },

    // patron borrows a digital copy instantly when a license is free
    borrowDigital: (bookId, format = "epub", userId = CURRENT_PATRON) => {
      const result = applyStateTransition((s) => {
        const book = s.books.find((b) => b.id === bookId);
        if (!book) return { nextState: s };
        const out = s.loans.filter((l) => l.bookId === bookId && l.kind === "digital").length;
        if (out >= (book.digital || 0)) return { nextState: s };
        const loan = { id: uid("ln"), bookId, userId, kind: "digital", checkedOut: addDays(0), dueDate: addDays(s.settings.digitalLoanDays), status: "active", copy: `${format} · device 1`, format, progress: 0, readerPage: 0, downloaded: false };
        return { nextState: { ...s, loans: [loan, ...s.loans] } };
      });
      if (!result.committed) {
        toast("no licenses free — request instead", "warn");
        return false;
      }
      pushActivity(userId, "borrowed digital", bookId, "loan");
      toast("borrowed · read now or download");
      return true;
    },

    // download a borrowed digital copy for offline reading
    downloadLoan: (loanId) => {
      updateState((s) => ({ ...s, loans: s.loans.map((l) => {
        if (l.id !== loanId) return l;
        const fmt = l.format || (l.copy || "").split(" ")[0] || "epub";
        return { ...l, downloaded: true, fileSize: fmt === "pdf" ? "8.4 MB" : fmt === "audio" ? "182 MB" : "2.6 MB" };
      }) }));
      toast("downloaded for offline reading");
    },

    // persist reading position / progress
    setProgress: (loanId, patch) => updateState((s) => ({ ...s, loans: s.loans.map((l) => l.id === loanId ? { ...l, ...patch } : l) })),

    setReaderPref: (k, v) => updateState((s) => ({ ...s, prefs: { ...s.prefs, reader: { ...s.prefs.reader, [k]: v } } })),
    setNotif: (k, v) => updateState((s) => ({ ...s, prefs: { ...s.prefs, notifications: { ...s.prefs.notifications, [k]: v } } })),

    runImport: (providerId) => {
      const p = PROVIDERS.find((x) => x.id === providerId);
      toast(`import from ${p ? p.label : providerId} started`, "info");
    },

    resetAll: () => {
      const nextState = buildInitial();
      stateRef.current = nextState;
      setState(nextState);
      toast("prototype reset");
    },

    // selectors
    bookById: (id) => stateRef.current.books.find((b) => b.id === id),
    userById: (id) => USERS.find((u) => u.id === id),
    loansFor: (userId) => stateRef.current.loans.filter((l) => l.userId === userId),
    pendingRequests: () => stateRef.current.requests.filter((r) => r.status === "queued"),
    activeSyncCount: () => stateRef.current.syncJobs.filter((j) => j.state === "syncing" || j.state === "queued").length,
    digitalFree: (book) => Math.max(0, (book.digital || 0) - stateRef.current.loans.filter((l) => l.bookId === book.id && l.kind === "digital").length),
    myLoan: (bookId, userId = CURRENT_PATRON) => stateRef.current.loans.find((l) => l.bookId === bookId && l.userId === userId),
    myDigitalLoan: (bookId, userId = CURRENT_PATRON) => stateRef.current.loans.find((l) => l.bookId === bookId && l.userId === userId && l.kind === "digital"),
    acquisitionsFor: (userId) => stateRef.current.acquisitions.filter((a) => a.userId === userId),
    pendingAcquisitions: () => stateRef.current.acquisitions.filter((a) => a.status === "review"),
  };

  return (
    <StoreContext.Provider value={{ ...state, ...api, toast, toasts }}>
      {children}
      <ToastStack toasts={toasts} />
    </StoreContext.Provider>
  );
}

function ToastStack({ toasts }) {
  return (
    <div style={{ position: "fixed", right: 20, bottom: 20, zIndex: 9999, display: "flex", flexDirection: "column", gap: 8, pointerEvents: "none" }}>
      {toasts.map((t) => (
        <div key={t.id} className="ll-mono" style={{
          minWidth: 240, maxWidth: 360, padding: "11px 14px",
          background: "var(--bg-elevated)", color: "var(--fg-1)",
          border: "1px solid var(--border)", borderLeft: `2px solid var(--${t.tone === "warn" ? "warn-500" : t.tone === "info" ? "info-500" : "ok-500"})`,
          borderRadius: "var(--r-control)", boxShadow: "var(--shadow-3)",
          fontSize: 12.5, display: "flex", alignItems: "center", gap: 10,
          animation: "ll-toast-in 240ms var(--ease-out) both",
        }}>
          <span style={{ width: 6, height: 6, borderRadius: 999, background: `var(--${t.tone === "warn" ? "warn-500" : t.tone === "info" ? "info-500" : "ok-500"})`, flex: "0 0 6px" }} />
          {t.msg}
        </div>
      ))}
    </div>
  );
}

Object.assign(window, { StoreProvider, useStore, StoreContext });
