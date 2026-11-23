import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { useEffect, type ReactNode } from "react";
import { MemoryRouter, Routes, Route, useLocation } from "react-router-dom";
import { QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";

import {
  makeTestQueryClient,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import LibrarySeedWizard from "@/pages/LibrarySeedWizard";

// Tracks the path inside MemoryRouter so each test can assert URL transitions
// without piping out a `history` object.
let currentPath = "/onboard";
function PathRecorder() {
  const location = useLocation();
  useEffect(() => {
    currentPath = location.pathname;
  }, [location.pathname]);
  return null;
}

function Stub({ label }: { label: string }) {
  return <div data-testid={`stub-${label}`}>{label}</div>;
}

function mount() {
  currentPath = "/onboard";
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={["/onboard"]}>
        <PathRecorder />
        {children}
      </MemoryRouter>
    </QueryClientProvider>
  );

  const utils = render(
    <Routes>
      <Route path="/onboard" element={<LibrarySeedWizard />} />
      <Route path="/" element={<Stub label="dashboard" />} />
      <Route path="/books/new" element={<Stub label="book-new" />} />
      <Route
        path="/calibre/libraries"
        element={<Stub label="calibre-libraries" />}
      />
      <Route path="/import-export" element={<Stub label="import-export" />} />
    </Routes>,
    { wrapper: Wrapper },
  );
  return { ...utils, queryClient };
}

describe("LibrarySeedWizard", () => {
  it("renders the three offer cards plus the skip button", () => {
    const { container } = mount();

    expect(screen.getByTestId("library-seed-wizard-root")).toBeInTheDocument();
    expect(
      container.querySelector('[data-onboarding-shell="library-seed"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Lit Ledger")).toHaveClass("ll-eyebrow");
    expect(screen.getByRole("heading", { level: 1 })).toHaveClass("ll-serif");
    expect(screen.getByTestId("seed-offer-manual")).toBeInTheDocument();
    expect(screen.getByTestId("seed-offer-calibre")).toBeInTheDocument();
    expect(screen.getByTestId("seed-offer-import")).toBeInTheDocument();
    expect(screen.getByTestId("seed-skip-button")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: /welcome to your library/i }),
    ).toBeInTheDocument();
  });

  it("clicking 'Add a book manually' marks library seeded and navigates to /books/new", async () => {
    let putKey = "";
    let putValue = "";
    server.use(
      http.put("/api/config/:key", async ({ params, request }) => {
        putKey = params.key as string;
        const body = (await request.json()) as { value: string };
        putValue = body.value;
        return HttpResponse.json({ data: { key: putKey, value: putValue } });
      }),
    );

    const user = userEvent.setup();
    mount();

    await user.click(screen.getByTestId("seed-offer-manual"));

    await waitFor(() => {
      expect(screen.getByTestId("stub-book-new")).toBeInTheDocument();
    });
    expect(currentPath).toBe("/books/new");
    expect(putKey).toBe("library_seeded");
    expect(putValue).toBe("true");
  });

  it("clicking 'Connect a Calibre library' marks library seeded and navigates to /calibre/libraries", async () => {
    let putKey = "";
    let putValue = "";
    server.use(
      http.put("/api/config/:key", async ({ params, request }) => {
        putKey = params.key as string;
        const body = (await request.json()) as { value: string };
        putValue = body.value;
        return HttpResponse.json({ data: { key: putKey, value: putValue } });
      }),
    );

    const user = userEvent.setup();
    mount();

    await user.click(screen.getByTestId("seed-offer-calibre"));

    await waitFor(() => {
      expect(screen.getByTestId("stub-calibre-libraries")).toBeInTheDocument();
    });
    expect(currentPath).toBe("/calibre/libraries");
    expect(putKey).toBe("library_seeded");
    expect(putValue).toBe("true");
  });

  it("clicking 'Import from CSV or JSON' marks library seeded and navigates to /import-export", async () => {
    let putKey = "";
    let putValue = "";
    server.use(
      http.put("/api/config/:key", async ({ params, request }) => {
        putKey = params.key as string;
        const body = (await request.json()) as { value: string };
        putValue = body.value;
        return HttpResponse.json({ data: { key: putKey, value: putValue } });
      }),
    );

    const user = userEvent.setup();
    mount();

    await user.click(screen.getByTestId("seed-offer-import"));

    await waitFor(() => {
      expect(screen.getByTestId("stub-import-export")).toBeInTheDocument();
    });
    expect(currentPath).toBe("/import-export");
    expect(putKey).toBe("library_seeded");
    expect(putValue).toBe("true");
  });

  it("skip button marks library seeded and navigates to /", async () => {
    let putValue = "";
    server.use(
      http.put("/api/config/:key", async ({ request }) => {
        const body = (await request.json()) as { value: string };
        putValue = body.value;
        return HttpResponse.json({
          data: { key: "library_seeded", value: putValue },
        });
      }),
    );

    const user = userEvent.setup();
    mount();

    await user.click(screen.getByTestId("seed-skip-button"));

    await waitFor(() => {
      expect(screen.getByTestId("stub-dashboard")).toBeInTheDocument();
    });
    expect(currentPath).toBe("/");
    expect(putValue).toBe("true");
  });

  it("surfaces a DataErrorState when the seed mutation fails and the wizard remains usable", async () => {
    let putCount = 0;
    server.use(
      http.put("/api/config/:key", async ({ request }) => {
        putCount += 1;
        if (putCount === 1) {
          return HttpResponse.json(
            { error: { code: 500, message: "boom" } },
            { status: 500 },
          );
        }
        const body = (await request.json()) as { value: string };
        return HttpResponse.json({
          data: { key: "library_seeded", value: body.value },
        });
      }),
    );

    const user = userEvent.setup();
    mount();

    await user.click(screen.getByTestId("seed-skip-button"));

    // The DataErrorState surface (degraded, not blocking) appears once the
    // mutation rejects and the wizard root stays mounted so the user can retry.
    await waitFor(() => {
      expect(screen.getByTestId("seed-mutation-error")).toBeInTheDocument();
    });
    expect(screen.getByTestId("library-seed-wizard-root")).toBeInTheDocument();
    expect(screen.getByTestId("seed-offer-manual")).toBeEnabled();
    expect(screen.getByTestId("seed-skip-button")).toBeEnabled();

    // A second click succeeds and the wizard navigates away — proving the
    // user is not locked out by the prior failure.
    await user.click(screen.getByTestId("seed-skip-button"));

    await waitFor(() => {
      expect(screen.getByTestId("stub-dashboard")).toBeInTheDocument();
    });
    expect(currentPath).toBe("/");
    expect(putCount).toBe(2);
  });

  it("post-completion redirect: only one PUT fires and the wizard does not re-mount", async () => {
    let putCount = 0;
    server.use(
      http.put("/api/config/:key", async ({ request }) => {
        putCount += 1;
        const body = (await request.json()) as { value: string };
        return HttpResponse.json({
          data: { key: "library_seeded", value: body.value },
        });
      }),
    );

    const user = userEvent.setup();
    mount();

    await user.click(screen.getByTestId("seed-skip-button"));

    await waitFor(() => {
      expect(screen.getByTestId("stub-dashboard")).toBeInTheDocument();
    });

    // After landing on `/`, the wizard root must be unmounted and stay
    // unmounted — no re-render flash.
    const settleStart = Date.now();
    while (Date.now() - settleStart < 100) {
      expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 10));
    }

    expect(putCount).toBe(1);
    expect(currentPath).toBe("/");
  });
});
