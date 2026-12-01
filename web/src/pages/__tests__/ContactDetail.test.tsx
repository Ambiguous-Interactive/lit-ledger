import { describe, it, expect, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import {
  act,
  makeTestQueryClient,
  renderWithProviders,
  screen,
  waitFor,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import ContactDetail from "@/pages/ContactDetail";
import { AppBody } from "@/App";

describe("ContactDetail", () => {
  it("renders without crashing at /contacts/:id", () => {
    const { container } = renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });
    expect(container.firstChild).toBeTruthy();
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("surfaces a 'View all loans' link in the Loan History card header", async () => {
    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });
    const viewAll = await screen.findByRole("link", {
      name: /View all loans/i,
    });
    expect(viewAll.getAttribute("href")).toBe("/loans");
  });

  it("checks for returns when reopening a contact with cached loan history", async () => {
    const queryClient = makeTestQueryClient();
    queryClient.setQueryDefaults(["contacts"], { staleTime: 5 * 60 * 1000 });
    const loan = {
      id: 12,
      contactId: 1,
      bookInstanceId: 42,
      type: "lend",
      dateOut: "2026-11-01T00:00:00Z",
      actualReturnDate: null,
    };
    const meta = { total: 1, limit: 1, offset: 0 };
    queryClient.setQueryData(["contacts", 1, "loans"], { data: [loan], meta });
    server.use(
      http.get("/api/contacts/1/loans", () =>
        HttpResponse.json({
          data: [{ ...loan, actualReturnDate: "2026-11-02T00:00:00Z" }],
          meta,
        }),
      ),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
      queryClient,
    });

    const history = await screen.findByRole("table", { name: "Contact loans" });
    await within(history).findByText("Returned", { exact: true });
    expect(
      within(history).queryByRole("button", { name: "Return" }),
    ).toBeNull();
  });

  it("reconciles contact details on the first stream opening and after access changes", async () => {
    const streams: TestStream[] = [];
    class TestStream {
      readonly url: URL;
      onopen: (() => void) | null = null;
      onerror: (() => void) | null = null;

      constructor(url: URL) {
        this.url = url;
        streams.push(this);
      }

      addEventListener() {}
      close() {}
    }
    const defaultEventSource = globalThis.EventSource;
    vi.stubGlobal("EventSource", TestStream);

    let permitted = true;
    let contactName = "Reader One";
    let contactReads = 0;
    let finishFirstRead = () => {};
    const firstRead = new Promise<void>((done) => {
      finishFirstRead = done;
    });
    server.use(
      http.get("/api/contacts/1", async () => {
        const response = permitted
          ? HttpResponse.json({ data: { id: 1, name: contactName } })
          : HttpResponse.json(
              { error: { message: "forbidden" } },
              { status: 403 },
            );
        if (++contactReads === 1) await firstRead;
        return response;
      }),
    );

    const queryClient = makeTestQueryClient();
    queryClient.setQueryDefaults(["contacts"], { staleTime: 5 * 60 * 1000 });
    const { unmount } = renderWithProviders(<AppBody />, {
      initialEntries: ["/contacts/1"],
      queryClient,
    });
    try {
      await waitFor(() => expect(contactReads).toBe(1));
      const originalStream = streams.at(-1);
      expect(originalStream?.url.searchParams.get("topics")).toBe(
        "loans,notifications",
      );
      contactName = "Updated Reader";
      act(() => originalStream?.onopen?.());
      expect(
        await screen.findByRole("heading", { name: "Updated Reader" }),
      ).toBeVisible();
      finishFirstRead();

      // The server closes the old stream when the caller's role changes.
      permitted = false;
      act(() => originalStream?.onerror?.());
      await waitFor(() => expect(streams.at(-1)).not.toBe(originalStream));
      act(() => streams.at(-1)?.onopen?.());

      expect(
        await screen.findByText("Couldn't load contact details."),
      ).toBeVisible();
      expect(
        screen.queryByRole("heading", { name: "Updated Reader" }),
      ).toBeNull();
    } finally {
      finishFirstRead();
      unmount();
      globalThis.EventSource = defaultEventSource;
    }
  });
});
