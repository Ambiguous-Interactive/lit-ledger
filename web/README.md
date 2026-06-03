# Lit Ledger Web

The web app is a React, TypeScript, Vite, and Tailwind v4 workspace for Lit
Ledger. It consumes the shared API/domain workspaces and follows the production
design contract in [`../.llm/design-system.md`](../.llm/design-system.md).

## Development

Run frontend commands from the repository root when possible so npm workspaces
resolve consistently:

```bash
npm run dev --workspace web
npm run build --workspace web
npm test --workspace web
```

The local dev launcher (`npm run dev:quick` at the root) starts the backend and
Vite together.

## Testing

The frontend uses [Vitest](https://vitest.dev/) + [React Testing Library](https://testing-library.com/docs/react-testing-library/intro) for unit / component tests, [MSW](https://mswjs.io/) for API mocking, and [Playwright](https://playwright.dev/) for end-to-end tests.

### Scope of the suite

The suite includes route reachability, dashboard state/density contracts,
component interaction tests, MSW-backed page tests, and Playwright E2E coverage
including axe accessibility checks. It is not yet a complete visual regression
suite; Phase 6.5 in `PLAN.md` tracks the remaining design-system screenshots,
keyboard/focus-order coverage, contrast checks, and mobile parity work.

### Available scripts

| Command                        | What it does                                                                                                                                    |
| ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| `npm test`                     | Run the Vitest suite once.                                                                                                                      |
| `npm run test:watch`           | Watch mode — reruns affected tests on save.                                                                                                     |
| `npm run test:ui`              | Open the Vitest web UI at `http://localhost:51204/__vitest__`.                                                                                  |
| `npm run test:coverage`        | Run the suite with a v8 coverage report and enforce the ratchet thresholds. Use this in CI.                                                     |
| `npm run test:coverage:report` | Same as `test:coverage` but with all thresholds set to 0 — informational output only, never fails. Use locally to see coverage while iterating. |
| `npm run test:e2e`             | Run the Playwright suite (chromium only; see `playwright.config.ts`).                                                                           |
| `npm run test:e2e:ui`          | Open the Playwright UI.                                                                                                                         |

### Writing tests

Use the shared test harness from `src/test/test-utils.tsx`:

```tsx
import { describe, it, expect } from "vitest";
import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import MyPage from "@/pages/MyPage";

describe("MyPage", () => {
  it("renders a heading", async () => {
    renderWithProviders(<MyPage />);
    expect(await screen.findByRole("heading")).toBeInTheDocument();
  });

  it("handles a param route", () => {
    renderWithProviders(<MyPage />, {
      initialEntries: ["/things/42"],
      routePath: "/things/:id",
    });
  });
});
```

`renderWithProviders` wraps the component in:

- a fresh `QueryClientProvider` (retries disabled, cache size 0),
- a `MemoryRouter` pointing at `initialEntries[0]`.

When `routePath` is set, the component is mounted **only** at that path — there is no wildcard fallback, so a mismatched `initialEntries[0]` will render nothing and surface the mistake instead of silently passing.

Test files should live next to the code under test in a `__tests__` folder (e.g. `src/pages/__tests__/MyPage.test.tsx`) or alongside it as `MyPage.test.tsx`.

### Mocking HTTP with MSW

A default MSW server is configured in `src/test/msw-server.ts` and started in `src/test/setup.ts`. It ships handlers for every endpoint the app calls during a normal render, each returning a minimal-but-valid response (empty list, empty item, 404 for optional singletons). Those defaults are **not** meant to simulate realistic data — override them in individual tests:

```ts
import { http, HttpResponse } from "msw";
import { server } from "@/test/msw-server";

it("shows books from the API", async () => {
  server.use(
    http.get("/api/books", () =>
      HttpResponse.json({
        data: [{ id: 1, title: "Test", createdAt: "", updatedAt: "" }],
        meta: { total: 1, limit: 20, offset: 0 },
      }),
    ),
  );
  // ... render + assert
});
```

Handlers are reset after every test (`server.resetHandlers()` in `afterEach`), so overrides don't leak between tests.

Unhandled requests fail the test (`onUnhandledRequest: "error"`) — if you see such a failure, add a default to `src/test/msw-handlers.ts` or a per-test override.

### End-to-end tests

Playwright runs against `vite preview` (see `playwright.config.ts`). The preview server listens on `LIT_LEDGER_PREVIEW_PORT` (default **4173**, Vite's default) so it never collides with the Echo backend on :8080. Because the backend isn't wired in yet, e2e specs that need real API data are limited; a later workstream will add a test-only backend mode. Until then:

- Install browsers once: `npx playwright install --with-deps chromium` (chromium is installed in CI; install `firefox` / `webkit` locally as needed).
- Spec files live under `web/e2e/*.spec.ts`.
- Only the `chromium` project is configured; add `firefox`/`webkit` to `playwright.config.ts` once multi-browser coverage is needed.

### Additional React ESLint plugins

You can also install [eslint-plugin-react-x](https://github.com/Rel1cx/eslint-react/tree/main/packages/plugins/eslint-plugin-react-x) and [eslint-plugin-react-dom](https://github.com/Rel1cx/eslint-react/tree/main/packages/plugins/eslint-plugin-react-dom) for React-specific lint rules:

```js
// eslint.config.js
import reactX from "eslint-plugin-react-x";
import reactDom from "eslint-plugin-react-dom";

export default defineConfig([
  globalIgnores(["dist"]),
  {
    files: ["**/*.{ts,tsx}"],
    extends: [
      // Other configs...
      // Enable lint rules for React
      reactX.configs["recommended-typescript"],
      // Enable lint rules for React DOM
      reactDom.configs.recommended,
    ],
    languageOptions: {
      parserOptions: {
        project: ["./tsconfig.node.json", "./tsconfig.app.json"],
        tsconfigRootDir: import.meta.dirname,
      },
      // other options...
    },
  },
]);
```
