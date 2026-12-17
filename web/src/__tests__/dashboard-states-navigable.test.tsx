import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { delay } from "msw/utils/delay";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { AppBody } from "@/App";

// -----------------------------------------------------------------------------
// Dashboard "never trap a user" invariant.
//
// Under every query-state permutation (all loading, all error, all empty),
// the Dashboard route must still render:
//   - a <nav> landmark (the sidebar),
//   - a Dashboard heading,
//   - at least one <a> OR <button> element in the DOM,
// so an empty / errored dashboard never leaves a user without a way out.
//
// Mounting via <AppBody /> (not just <Dashboard />) is deliberate: the
// sidebar <nav> lives in Layout, not Dashboard, and the invariant under
// test is that the full page chrome remains navigable.
// -----------------------------------------------------------------------------

async function assertNavigablePage() {
  // Dashboard heading — proves the Dashboard route mounted.
  await waitFor(
    () => {
      expect(
        screen.getByRole("heading", { name: /Dashboard/i }),
      ).toBeInTheDocument();
    },
    { timeout: 5_000 },
  );
  // Sidebar <nav> landmark.
  const navs = document.querySelectorAll("nav");
  expect(navs.length).toBeGreaterThan(0);
  // At least one actionable anchor or button somewhere.
  const anchors = document.querySelectorAll("a");
  const buttons = document.querySelectorAll("button");
  expect(anchors.length + buttons.length).toBeGreaterThan(0);
}

describe("dashboard states navigable", () => {
  it("loading state still renders sidebar nav + heading + actionable element", async () => {
    server.use(
      http.get("/api/books", async () => {
        await delay("infinite");
        return HttpResponse.json({ data: [], meta: { total: 0 } });
      }),
      http.get("/api/authors", async () => {
        await delay("infinite");
        return HttpResponse.json({ data: [], meta: { total: 0 } });
      }),
      http.get("/api/loans", async () => {
        await delay("infinite");
        return HttpResponse.json({ data: [], meta: { total: 0 } });
      }),
      http.get("/api/contacts", async () => {
        await delay("infinite");
        return HttpResponse.json({ data: [], meta: { total: 0 } });
      }),
    );
    renderWithProviders(<AppBody />, { initialEntries: ["/"] });
    await assertNavigablePage();
  });

  it("error state still renders sidebar nav + heading + actionable element", async () => {
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
      http.get("/api/authors", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
      http.get("/api/loans", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
      http.get("/api/contacts", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
    );
    renderWithProviders(<AppBody />, { initialEntries: ["/"] });
    await assertNavigablePage();
  });

  it("empty state still renders sidebar nav + heading + actionable element", async () => {
    // Defaults from msw-handlers already return empty lists; no overrides
    // necessary, but make the intent explicit so a future change to the
    // defaults doesn't silently retire this case.
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({ data: [], meta: { total: 0 } }),
      ),
      http.get("/api/authors", () =>
        HttpResponse.json({ data: [], meta: { total: 0 } }),
      ),
      http.get("/api/loans", () =>
        HttpResponse.json({ data: [], meta: { total: 0 } }),
      ),
      http.get("/api/contacts", () =>
        HttpResponse.json({ data: [], meta: { total: 0 } }),
      ),
    );
    renderWithProviders(<AppBody />, { initialEntries: ["/"] });
    await assertNavigablePage();
  });
});
