import { afterEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import { server } from "@/test/msw-server";
import {
  fireEvent,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { DependencyStatusCard } from "@/components/DependencyStatusCard";
import type { DepStatus, DependencyPhase } from "@/lib/types";

// -----------------------------------------------------------------------------
// DependencyStatusCard
//
// Coverage:
//   - Phase-pill rendering for each lifecycle state (Wave 2).
//   - Test/Restart button gating while reconciler is mid-attempt.
//   - Click → ensure/restart API + invalidation contract (MSW-driven).
//   - dev-no-supervisor remediation banner (Wave 1).
// -----------------------------------------------------------------------------

const baseUnhealthyDep: DepStatus = {
  id: "calibre",
  enabledKey: "dep.calibre.enabled",
  modeKey: "dep.calibre.mode",
  mode: "auto",
  health: {
    reportedMode: "auto",
    effectiveMode: "auto",
    healthy: false,
    reason:
      "auto-host enabled but supervisor RPC unreachable: dial unix /run/lit-ledger/supervisor.sock: connect: no such file or directory",
  },
  endpoint: {
    url: "",
    ready: false,
    reason: "supervisor RPC client cannot resolve endpoint",
  },
};

const healthyRunningDep: DepStatus = {
  id: "calibre",
  enabledKey: "dep.calibre.enabled",
  modeKey: "dep.calibre.mode",
  mode: "auto",
  health: {
    reportedMode: "auto",
    effectiveMode: "auto",
    healthy: true,
    phase: "running",
  },
  endpoint: { url: "https://localhost:8181", ready: true },
};

function depWithPhase(phase: DependencyPhase): DepStatus {
  return {
    ...baseUnhealthyDep,
    health: { ...baseUnhealthyDep.health, phase },
  };
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("DependencyStatusCard phase pill", () => {
  it("renders pulling pill with spinner when phase=pulling", () => {
    renderWithProviders(<DependencyStatusCard dep={depWithPhase("pulling")} />);

    const pill = screen.getByTestId("dep-phase-pill-calibre");
    expect(pill).toHaveTextContent(/Pulling/);
    // The Loader2 icon ships with `lucide-pulling` class — assert on the
    // animate-spin class which is the canonical Tailwind spin marker.
    expect(pill.querySelector(".animate-spin")).toBeTruthy();
    expect(pill).toHaveAttribute("aria-label", "Dependency phase: pulling");
  });

  it("renders failed pill when phase=failed", () => {
    renderWithProviders(<DependencyStatusCard dep={depWithPhase("failed")} />);

    const pill = screen.getByTestId("dep-phase-pill-calibre");
    expect(pill).toHaveTextContent(/Failed/);
    expect(pill).toHaveAttribute("aria-label", "Dependency phase: failed");
  });

  it("renders running pill when phase=running", () => {
    renderWithProviders(<DependencyStatusCard dep={healthyRunningDep} />);

    const pill = screen.getByTestId("dep-phase-pill-calibre");
    expect(pill).toHaveTextContent(/Running/);
    expect(pill).toHaveAttribute("aria-label", "Dependency phase: running");
  });

  it("falls back to Idle when phase is undefined", () => {
    renderWithProviders(<DependencyStatusCard dep={baseUnhealthyDep} />);

    const pill = screen.getByTestId("dep-phase-pill-calibre");
    expect(pill).toHaveTextContent(/Idle/);
  });

  it("disables Test and Restart buttons during pulling phase", () => {
    renderWithProviders(<DependencyStatusCard dep={depWithPhase("pulling")} />);

    expect(screen.getByTestId("dep-test-calibre")).toBeDisabled();
    expect(screen.getByTestId("dep-restart-calibre")).toBeDisabled();
    // Both buttons collapse to the "In progress…" hint while the
    // reconciler is mid-attempt.
    expect(screen.getByTestId("dep-test-calibre")).toHaveTextContent(
      /In progress/,
    );
    expect(screen.getByTestId("dep-restart-calibre")).toHaveTextContent(
      /In progress/,
    );
  });

  it("disables Test and Restart buttons during starting phase", () => {
    renderWithProviders(
      <DependencyStatusCard dep={depWithPhase("starting")} />,
    );

    expect(screen.getByTestId("dep-test-calibre")).toBeDisabled();
    expect(screen.getByTestId("dep-restart-calibre")).toBeDisabled();
  });

  it("enables Test and Restart in non-in-flight phases", () => {
    renderWithProviders(<DependencyStatusCard dep={depWithPhase("failed")} />);

    expect(screen.getByTestId("dep-test-calibre")).not.toBeDisabled();
    expect(screen.getByTestId("dep-restart-calibre")).not.toBeDisabled();
  });
});

describe("DependencyStatusCard mutations", () => {
  it("calls ensure mutation on Test click", async () => {
    let ensureCalls = 0;
    server.use(
      http.post("/api/deps/calibre/ensure", () => {
        ensureCalls += 1;
        return HttpResponse.json({ data: { phase: "starting" } });
      }),
    );

    renderWithProviders(<DependencyStatusCard dep={baseUnhealthyDep} />);
    const user = userEvent.setup();
    await user.click(screen.getByTestId("dep-test-calibre"));

    await waitFor(() => {
      expect(ensureCalls).toBe(1);
    });
  });

  it("calls restart mutation on Restart click", async () => {
    let restartCalls = 0;
    server.use(
      http.post("/api/deps/calibre/restart", () => {
        restartCalls += 1;
        return HttpResponse.json({ data: { phase: "starting" } });
      }),
    );

    renderWithProviders(<DependencyStatusCard dep={baseUnhealthyDep} />);
    const user = userEvent.setup();
    await user.click(screen.getByTestId("dep-restart-calibre"));

    await waitFor(() => {
      expect(restartCalls).toBe(1);
    });
  });

  it("shows error inline when restart fails (502 envelope reason)", async () => {
    server.use(
      http.post("/api/deps/calibre/restart", () =>
        HttpResponse.json(
          { data: { phase: "failed", reason: "supervisor unreachable" } },
          { status: 502 },
        ),
      ),
    );

    renderWithProviders(<DependencyStatusCard dep={baseUnhealthyDep} />);
    const user = userEvent.setup();
    await user.click(screen.getByTestId("dep-restart-calibre"));

    await waitFor(() => {
      expect(
        screen.getByTestId("dep-restart-error-calibre"),
      ).toBeInTheDocument();
    });
    expect(screen.getByTestId("dep-restart-error-calibre")).toHaveTextContent(
      /supervisor unreachable/,
    );
  });

  it("delegates to onTest prop when supplied (parent owns mutation)", async () => {
    const onTest = vi.fn();
    renderWithProviders(
      <DependencyStatusCard dep={baseUnhealthyDep} onTest={onTest} />,
    );

    const user = userEvent.setup();
    await user.click(screen.getByTestId("dep-test-calibre"));

    expect(onTest).toHaveBeenCalledTimes(1);
  });
});

describe("DependencyStatusCard remediation banner", () => {
  it("renders the dev-no-supervisor banner when remediation matches", () => {
    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          remediation: {
            kind: "dev-no-supervisor",
            command: "scripts/dev.sh --with-deps",
          },
        }}
      />,
    );

    const banner = screen.getByTestId(
      "dep-remediation-dev-no-supervisor-calibre",
    );
    expect(banner).toBeInTheDocument();
    // The command must appear verbatim inside the banner so a user can
    // visually confirm what the Copy button will hand them.
    expect(banner.textContent).toContain("scripts/dev.sh --with-deps");
    // The original red-error reason must remain visible — the banner is
    // additive, not a replacement.
    expect(
      screen.getByText(/dial unix \/run\/lit-ledger\/supervisor\.sock/),
    ).toBeInTheDocument();
  });

  it("calls navigator.clipboard.writeText with the command on Copy click", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });

    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          remediation: {
            kind: "dev-no-supervisor",
            command: "scripts/dev.sh --with-deps",
          },
        }}
      />,
    );

    const copyBtn = screen.getByTestId("dep-remediation-copy-calibre");
    fireEvent.click(copyBtn);

    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith("scripts/dev.sh --with-deps");
    });
  });

  it("renders nothing remediation-related when remediation is absent", () => {
    renderWithProviders(<DependencyStatusCard dep={baseUnhealthyDep} />);
    expect(
      screen.queryByTestId("dep-remediation-dev-no-supervisor-calibre"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("dep-remediation-copy-calibre"),
    ).not.toBeInTheDocument();
  });

  it("ignores remediation kinds other than dev-no-supervisor", () => {
    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          remediation: {
            kind: "future-unknown-kind",
            command: "do-not-render",
          },
        }}
      />,
    );

    expect(
      screen.queryByTestId("dep-remediation-dev-no-supervisor-calibre"),
    ).not.toBeInTheDocument();
    // And the unknown kind's command must not leak into the DOM.
    expect(screen.queryByText("do-not-render")).not.toBeInTheDocument();
  });
});

describe("DependencyStatusCard host-bind-missing remediation", () => {
  // Stable doc URL fixture so each assertion can hit the literal value
  // — the wire payload's `remediation.doc` is plumbed straight through
  // to the anchor's href without rewriting, so the fixture and the DOM
  // attribute MUST match exactly.
  const docURL =
    "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/docs/runbooks/supervisor-host-bind.md";

  it("renders HostBindMissingBanner when remediation.kind === 'host-bind-missing'", () => {
    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          remediation: { kind: "host-bind-missing", doc: docURL },
        }}
      />,
    );

    const banner = screen.getByTestId(
      "dep-remediation-host-bind-missing-calibre",
    );
    expect(banner).toBeInTheDocument();
    // The dep id must appear in the banner's testid so multiple rows on
    // the same Settings page address distinct banners deterministically.
    expect(banner.getAttribute("data-testid")).toContain("calibre");
    // The banner explains the host-bind-missing failure mode in
    // operator-facing language; confirm the load-bearing phrases.
    expect(banner.textContent).toMatch(/host docker daemon/i);
    expect(banner.textContent).toMatch(/SUPERVISOR_\*_HOST_PATH/);
  });

  it("does not render the host-bind banner when remediation.kind is something else", () => {
    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          remediation: {
            kind: "dev-no-supervisor",
            command: "scripts/dev.sh --with-deps",
          },
        }}
      />,
    );

    expect(
      screen.queryByTestId("dep-remediation-host-bind-missing-calibre"),
    ).not.toBeInTheDocument();
    // And the dev-no-supervisor banner DOES render — sanity check that
    // the test isn't passing because the whole remediation branch is
    // dead.
    expect(
      screen.getByTestId("dep-remediation-dev-no-supervisor-calibre"),
    ).toBeInTheDocument();
  });

  it("doc anchor href equals the remediation.doc URL exactly", () => {
    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          remediation: { kind: "host-bind-missing", doc: docURL },
        }}
      />,
    );

    const anchor = screen.getByTestId("dep-remediation-doc-calibre");
    expect(anchor).toHaveAttribute("href", docURL);
    // External-link hardening: the anchor opens in a new tab and the
    // referrer is suppressed so the runbook host can't sniff the
    // launching page URL.
    expect(anchor).toHaveAttribute("target", "_blank");
    expect(anchor).toHaveAttribute(
      "rel",
      expect.stringContaining("noreferrer"),
    );
  });

  it("banner contains the dep name and host-bind-missing language", () => {
    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          id: "ollama",
          remediation: { kind: "host-bind-missing", doc: docURL },
        }}
      />,
    );

    // The testid suffix MUST mirror the dep id so a multi-card Settings
    // page can address each banner uniquely.
    const banner = screen.getByTestId(
      "dep-remediation-host-bind-missing-ollama",
    );
    expect(banner).toBeInTheDocument();
    // Load-bearing operator-facing language: the banner names the env
    // var family AND mentions the in-container view as the typical
    // misconfig, so the operator does not have to click through to the
    // runbook to understand the fix shape.
    expect(banner.textContent).toMatch(/in-container view|in-container/i);
    expect(banner.textContent).toMatch(/\/var\/lib\/lit-ledger/);
  });
});

describe("DependencyStatusCard runbook remediations", () => {
  const docURL =
    "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/docs/runbooks/example.md";

  it.each([
    {
      kind: "dep-runtime-spec-incompatible" as const,
      text: /runtime profile|supported container profile/i,
    },
    {
      kind: "dep-data-dir-unwritable" as const,
      text: /bootstrap state|writable paths/i,
    },
    {
      kind: "dep-restart-loop" as const,
      text: /restart loop|container logs/i,
    },
  ])("renders a runbook banner for $kind", ({ kind, text }) => {
    renderWithProviders(
      <DependencyStatusCard
        dep={{
          ...baseUnhealthyDep,
          remediation: { kind, doc: docURL },
        }}
      />,
    );

    const banner = screen.getByTestId("dep-remediation-runbook-calibre");
    expect(banner).toBeInTheDocument();
    expect(banner.textContent).toMatch(text);
    expect(screen.getByTestId("dep-remediation-doc-calibre")).toHaveAttribute(
      "href",
      docURL,
    );
  });
});
