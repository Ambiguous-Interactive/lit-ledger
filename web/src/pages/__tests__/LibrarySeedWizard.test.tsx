import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import type { ReactNode } from "react";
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

function Destination({ label }: { label: string }) {
  const { pathname } = useLocation();
  return (
    <div data-testid={`stub-${label}`} data-pathname={pathname}>
      {label}
    </div>
  );
}

function mount() {
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={["/onboard"]}>{children}</MemoryRouter>
    </QueryClientProvider>
  );

  const utils = render(
    <Routes>
      <Route path="/onboard" element={<LibrarySeedWizard />} />
      <Route path="/" element={<Destination label="dashboard" />} />
      <Route path="/books/new" element={<Destination label="book-new" />} />
      <Route
        path="/calibre/libraries"
        element={<Destination label="calibre-libraries" />}
      />
      <Route
        path="/import-export"
        element={<Destination label="import-export" />}
      />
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

  it.each([
    ["seed-offer-manual", "book-new", "/books/new"],
    ["seed-offer-calibre", "calibre-libraries", "/calibre/libraries"],
    ["seed-offer-import", "import-export", "/import-export"],
    ["seed-skip-button", "dashboard", "/"],
  ])(
    "marks the library seeded from %s and opens %s at %s",
    async (offer, destination, path) => {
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

      await user.click(screen.getByTestId(offer));

      expect(await screen.findByTestId(`stub-${destination}`)).toHaveAttribute(
        "data-pathname",
        path,
      );
      expect(putKey).toBe("library_seeded");
      expect(putValue).toBe("true");
    },
  );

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

    expect(await screen.findByTestId("stub-dashboard")).toHaveAttribute(
      "data-pathname",
      "/",
    );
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

    await screen.findByTestId("stub-dashboard");

    // After landing on `/`, the wizard root must be unmounted and stay
    // unmounted — no re-render flash.
    const settleStart = Date.now();
    while (Date.now() - settleStart < 100) {
      expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 10));
    }

    expect(putCount).toBe(1);
    expect(screen.getByTestId("stub-dashboard")).toHaveAttribute(
      "data-pathname",
      "/",
    );
  });
});
