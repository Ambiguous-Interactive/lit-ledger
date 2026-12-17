import { onlineManager } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Loans from "@/pages/Loans";
import { server } from "@/test/msw-server";
import {
  act,
  makeTestQueryClient,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

function holdLoanPage() {
  let release = () => {};
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { pending, release };
}

function loanPagesQueryClient() {
  const queryClient = makeTestQueryClient();
  queryClient.setDefaultOptions({
    ...queryClient.getDefaultOptions(),
    queries: {
      ...queryClient.getDefaultOptions().queries,
      gcTime: Infinity,
      staleTime: 5 * 60 * 1000,
    },
  });
  return queryClient;
}

function seedActiveLoans(
  beforePage?: (
    offset: number,
    returnedIds: readonly number[],
  ) => Promise<Response | undefined>,
  beforeReturn?: Promise<void>,
  loanCount = 21,
) {
  const dateOut = "2024-03-04T00:00:00Z";
  const loans = Array.from({ length: loanCount }, (_, index) => ({
    id: index + 1,
    bookInstanceId: index + 1,
    contactId: index + 1,
    type: "lend",
    dateOut,
    actualReturnDate: null as string | null,
    createdAt: dateOut,
  }));
  const requests: Array<{ limit: number; offset: number }> = [];
  const returnedIds: number[] = [];
  server.use(
    http.get("/api/loans", async ({ request }) => {
      const params = new URL(request.url).searchParams;
      const limit = Number(params.get("limit") ?? "20");
      const offset = Number(params.get("offset") ?? "0");
      requests.push({ limit, offset });
      const response = await beforePage?.(offset, returnedIds);
      if (response) return response;
      const active = loans.filter((loan) => !loan.actualReturnDate);
      return HttpResponse.json({
        data: active.slice(offset, offset + limit),
        meta: { total: active.length, limit, offset },
      });
    }),
    http.post("/api/loans/:id/return", async ({ params }) => {
      await beforeReturn;
      const loan = loans.find((item) => item.id === Number(params.id));
      if (!loan) return new HttpResponse(null, { status: 404 });
      loan.actualReturnDate = "2024-03-05T00:00:00Z";
      returnedIds.push(loan.id);
      return HttpResponse.json({ data: loan });
    }),
  );
  return { requests, returnedIds };
}

describe("Loans pagination", () => {
  it("shows the full count and supports paging in both directions by keyboard", async () => {
    const { requests } = seedActiveLoans();
    const user = userEvent.setup();
    renderWithProviders(<Loans />);

    await screen.findByText(/^21 active loans\./);
    const nav = screen.getByRole("navigation", { name: "Active loan pages" });
    const previous = within(nav).getByRole("button", { name: "Previous" });
    const next = within(nav).getByRole("button", { name: "Next" });
    expect(within(nav).getByRole("status")).toHaveTextContent(
      "Showing 1–20 of 21 loans",
    );
    expect(previous).toHaveAttribute("aria-disabled", "true");
    expect(screen.queryByRole("link", { name: "Contact #21" })).toBeNull();

    next.focus();
    await user.keyboard("{Enter}");
    await screen.findByRole("link", { name: "Contact #21" });
    expect(screen.queryByRole("link", { name: "Contact #1" })).toBeNull();
    expect(within(nav).getByRole("status")).toHaveTextContent(
      "Showing 21 of 21 loans",
    );
    expect(next).toHaveAttribute("aria-disabled", "true");
    expect(next).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(requests).toEqual([
      { limit: 20, offset: 0 },
      { limit: 20, offset: 20 },
    ]);

    await user.tab({ shift: true });
    expect(previous).toHaveFocus();
    await user.keyboard("{Enter}");
    await screen.findByRole("link", { name: "Contact #1" });
    expect(requests.at(-1)).toEqual({ limit: 20, offset: 0 });
  });

  it("goes back to the last available page when its final loan is returned", async () => {
    const { pending, release } = holdLoanPage();
    const { returnedIds } = seedActiveLoans(async (offset, returns) => {
      if (offset === 20 && returns.length > 0) await pending;
      return undefined;
    });
    const user = userEvent.setup();
    renderWithProviders(<Loans />);

    const nav = await screen.findByRole("navigation", {
      name: "Active loan pages",
    });
    await user.click(within(nav).getByRole("button", { name: "Next" }));
    const lastLoan = await screen.findByRole("row", { name: /Contact #21/ });
    try {
      await user.click(
        within(lastLoan).getByRole("button", { name: "Mark Returned" }),
      );
      await within(nav).findByText("Loading loans…");
      expect(lastLoan).not.toBeInTheDocument();
    } finally {
      release();
    }
    await screen.findByRole("link", { name: "Contact #1" });
    await waitFor(() => {
      expect(
        screen.queryByRole("navigation", { name: "Active loan pages" }),
      ).toBeNull();
    });
    expect(screen.getByText(/^20 active loans\./)).toBeInTheDocument();
    expect(screen.queryByText("No active loans")).toBeNull();
    expect(returnedIds).toEqual([21]);
  });

  it("keeps the other loans visible while refreshing after a return", async () => {
    const refresh = holdLoanPage();
    const refreshStarted = holdLoanPage();
    seedActiveLoans(async (offset, returns) => {
      if (offset === 0 && returns.length > 0) {
        refreshStarted.release();
        await refresh.pending;
      }
      return undefined;
    });
    const user = userEvent.setup();
    renderWithProviders(<Loans />);

    const firstRow = await screen.findByRole("row", { name: /Contact #1\b/ });
    const secondLoan = { name: "Contact #2" };
    const secondRowLink = screen.getByRole("link", secondLoan);
    try {
      await user.click(
        within(firstRow).getByRole("button", { name: "Mark Returned" }),
      );
      await refreshStarted.pending;
      await waitFor(() => {
        expect(firstRow).not.toBeInTheDocument();
        expect(screen.getByRole("link", secondLoan)).toBe(secondRowLink);
      });
      expect(screen.getByText("Updating active loans…")).toBeInTheDocument();
      expect(screen.queryByText(/^21 active loans\./)).toBeNull();
      expect(screen.queryByText("Showing 1–19 of 21 loans")).toBeNull();
    } finally {
      refresh.release();
    }
    await screen.findByText(/^20 active loans\./);
    expect(screen.getByRole("link", secondLoan)).toBe(secondRowLink);
  });

  it("invalidates the cached loan history for the contact whose loan was returned", async () => {
    seedActiveLoans();
    const queryClient = makeTestQueryClient();
    queryClient.setQueryDefaults(["contacts"], { gcTime: Infinity });
    const contactHistory = ["contacts", 1, "loans"];
    const otherHistory = ["contacts", 2, "loans"];
    const contactDetail = ["contacts", 1];
    for (const key of [contactHistory, otherHistory, contactDetail]) {
      queryClient.setQueryData(key, {});
    }

    const user = userEvent.setup();
    renderWithProviders(<Loans />, { queryClient });

    const row = await screen.findByRole("row", { name: /Contact #1\b/ });
    await user.click(
      within(row).getByRole("button", { name: "Mark Returned" }),
    );
    await screen.findByText(/^20 active loans\./);

    expect(queryClient.getQueryState(contactHistory)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(otherHistory)?.isInvalidated).toBe(false);
    expect(queryClient.getQueryState(contactDetail)?.isInvalidated).toBe(false);
  });

  it("keeps previous-page rows out of view while the next page loads and retries a failure", async () => {
    const { pending, release } = holdLoanPage();
    let failSecondPage = true;
    seedActiveLoans(async (offset) => {
      if (offset !== 20 || !failSecondPage) return undefined;
      failSecondPage = false;
      await pending;
      return HttpResponse.json(
        { error: "Could not load loans" },
        { status: 500 },
      );
    });
    const user = userEvent.setup();
    renderWithProviders(<Loans />);

    const nav = await screen.findByRole("navigation", {
      name: "Active loan pages",
    });
    const next = within(nav).getByRole("button", { name: "Next" });
    try {
      await user.click(next);
      expect(within(nav).getByRole("status")).toHaveTextContent(
        "Loading loans…",
      );
      expect(screen.queryByRole("table")).toBeNull();
      expect(next).toHaveAttribute("aria-disabled", "true");
    } finally {
      release();
    }

    await screen.findByText("Couldn't load loans.");
    expect(
      within(nav).getByRole("button", { name: "Previous" }),
    ).toHaveAttribute("aria-disabled", "false");
    await user.click(screen.getByRole("button", { name: "Retry" }));
    await screen.findByRole("link", { name: "Contact #21" });
  });

  it("waits for refreshed data when revisiting a cached page", async () => {
    const { pending, release } = holdLoanPage();
    let secondPageVisits = 0;
    seedActiveLoans(async (offset) => {
      if (offset === 20 && ++secondPageVisits === 2) await pending;
      return undefined;
    });
    const user = userEvent.setup();
    renderWithProviders(<Loans />, { queryClient: loanPagesQueryClient() });

    const nav = await screen.findByRole("navigation", {
      name: "Active loan pages",
    });
    const secondPageLoan = { name: "Contact #21" };
    const next = within(nav).getByRole("button", { name: "Next" });
    await user.click(next);
    await screen.findByRole("link", secondPageLoan);
    await user.click(within(nav).getByRole("button", { name: "Previous" }));
    await screen.findByRole("link", { name: "Contact #1" });

    try {
      await user.click(next);
      await within(nav).findByText("Loading loans…");
      expect(screen.queryByRole("link", secondPageLoan)).toBeNull();
    } finally {
      release();
    }
    await screen.findByRole("link", secondPageLoan);
  });

  it("keeps a revisited page loading when a return finishes before its response", async () => {
    const pageRefresh = holdLoanPage();
    const returnResponse = holdLoanPage();
    const afterReturnRefresh = holdLoanPage();
    let firstPageVisits = 0;
    seedActiveLoans(async (offset, returnedIds) => {
      if (offset === 0 && ++firstPageVisits > 1) {
        if (returnedIds.length > 0) afterReturnRefresh.release();
        await pageRefresh.pending;
      }
      return undefined;
    }, returnResponse.pending);
    const user = userEvent.setup();
    renderWithProviders(<Loans />, { queryClient: loanPagesQueryClient() });

    const nav = await screen.findByRole("navigation", {
      name: "Active loan pages",
    });
    const firstRow = screen.getByRole("row", { name: /Contact #1\b/ });
    try {
      await user.click(
        within(firstRow).getByRole("button", { name: "Mark Returned" }),
      );
      await user.click(within(nav).getByRole("button", { name: "Next" }));
      await screen.findByRole("link", { name: "Contact #21" });
      await user.click(within(nav).getByRole("button", { name: "Previous" }));
      await within(nav).findByText("Loading loans…");
      await act(async () => {
        returnResponse.release();
        await afterReturnRefresh.pending;
        await new Promise((resolve) => setTimeout(resolve, 0));
      });

      expect(within(nav).getByRole("status")).toHaveTextContent(
        "Loading loans…",
      );
      expect(screen.queryByRole("table")).toBeNull();
    } finally {
      returnResponse.release();
      pageRefresh.release();
    }

    await screen.findByText(/^20 active loans\./);
    expect(firstRow).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Contact #1" })).toBeNull();
  });

  it("waits for reconnection before showing a cached destination page", async () => {
    const { requests } = seedActiveLoans();
    const wasOnline = onlineManager.isOnline();
    const user = userEvent.setup();
    renderWithProviders(<Loans />, { queryClient: loanPagesQueryClient() });

    const nav = await screen.findByRole("navigation", {
      name: "Active loan pages",
    });
    const next = within(nav).getByRole("button", { name: "Next" });
    const previous = within(nav).getByRole("button", { name: "Previous" });
    const secondPageLoan = { name: "Contact #21" };
    await user.click(next);
    await screen.findByRole("link", secondPageLoan);
    await user.click(previous);
    await screen.findByRole("link", { name: "Contact #1" });

    try {
      act(() => onlineManager.setOnline(false));
      await user.click(next);
      await screen.findByText("Reconnect to load active loans.");
      expect(screen.queryByRole("link", secondPageLoan)).toBeNull();
      expect(
        screen.queryByRole("button", { name: "Mark Returned" }),
      ).toBeNull();
      expect(previous).toHaveAttribute("aria-disabled", "false");
      expect(next).toHaveAttribute("aria-disabled", "true");
      expect(requests.filter(({ offset }) => offset === 20)).toHaveLength(1);

      act(() => onlineManager.setOnline(true));
      await screen.findByRole("link", secondPageLoan);
      expect(requests.filter(({ offset }) => offset === 20)).toHaveLength(2);
    } finally {
      act(() => onlineManager.setOnline(wasOnline));
    }
  });

  it("waits for reconnection when the final loan on a page is returned", async () => {
    const returnResponse = holdLoanPage();
    const { returnedIds } = seedActiveLoans(undefined, returnResponse.pending);
    const queryClient = loanPagesQueryClient();
    const wasOnline = onlineManager.isOnline();
    const user = userEvent.setup();
    renderWithProviders(<Loans />, { queryClient });

    const nav = await screen.findByRole("navigation", {
      name: "Active loan pages",
    });
    await user.click(within(nav).getByRole("button", { name: "Next" }));
    const lastRow = await screen.findByRole("row", { name: /Contact #21/ });
    try {
      await user.click(
        within(lastRow).getByRole("button", { name: "Mark Returned" }),
      );
      await screen.findByRole("button", { name: "Returning..." });
      act(() => onlineManager.setOnline(false));
      returnResponse.release();

      await waitFor(() => {
        expect(returnedIds).toEqual([21]);
        expect(
          queryClient.getQueryState(["loans", "active", 20])?.fetchStatus,
        ).toBe("paused");
        expect(queryClient.isMutating()).toBe(0);
      });
      await screen.findByText("Reconnect to load active loans.");
      expect(screen.queryByText("No active loans")).toBeNull();

      act(() => onlineManager.setOnline(true));
      await screen.findByRole("link", { name: "Contact #1" });
      expect(screen.getByText(/^20 active loans\./)).toBeInTheDocument();
    } finally {
      returnResponse.release();
      act(() => onlineManager.setOnline(wasOnline));
    }
  });

  it("keeps remaining loans visible but blocks another return until reconnection refreshes the page", async () => {
    const returnResponse = holdLoanPage();
    const refresh = holdLoanPage();
    const refreshStarted = holdLoanPage();
    const { returnedIds } = seedActiveLoans(
      async (offset, returns) => {
        if (offset === 20 && returns.length > 0) {
          refreshStarted.release();
          await refresh.pending;
        }
        return undefined;
      },
      returnResponse.pending,
      23,
    );
    const queryClient = loanPagesQueryClient();
    const wasOnline = onlineManager.isOnline();
    const user = userEvent.setup();
    renderWithProviders(<Loans />, { queryClient });

    const nav = await screen.findByRole("navigation", {
      name: "Active loan pages",
    });
    await user.click(within(nav).getByRole("button", { name: "Next" }));
    const firstRow = await screen.findByRole("row", { name: /Contact #21/ });
    const secondRow = screen.getByRole("row", { name: /Contact #22/ });
    const secondReturn = within(secondRow).getByRole("button", {
      name: "Mark Returned",
    });
    try {
      await user.click(
        within(firstRow).getByRole("button", { name: "Mark Returned" }),
      );
      await screen.findByRole("button", { name: "Returning..." });
      act(() => onlineManager.setOnline(false));
      returnResponse.release();
      await waitFor(() => {
        expect(returnedIds).toEqual([21]);
        expect(
          queryClient.getQueryState(["loans", "active", 20])?.fetchStatus,
        ).toBe("paused");
        expect(queryClient.isMutating()).toBe(0);
      });

      act(() => onlineManager.setOnline(true));
      await refreshStarted.pending;
      expect(firstRow).not.toBeInTheDocument();
      expect(secondRow).toBeVisible();
      expect(screen.getByRole("row", { name: /Contact #23/ })).toBeVisible();
      expect(secondReturn).toBeDisabled();
      await user.click(secondReturn);
      expect(returnedIds).toEqual([21]);

      refresh.release();
      await screen.findByText(/^22 active loans\./);
      expect(secondReturn).toBeEnabled();
      await user.click(secondReturn);
      await screen.findByText(/^21 active loans\./);
      expect(returnedIds).toEqual([21, 22]);
      expect(screen.queryByRole("link", { name: "Contact #21" })).toBeNull();
    } finally {
      returnResponse.release();
      refresh.release();
      act(() => onlineManager.setOnline(wasOnline));
    }
  });
});
