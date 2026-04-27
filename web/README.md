# React + TypeScript + Vite

This template provides a minimal setup to get React working in Vite with HMR and some ESLint rules.

Currently, two official plugins are available:

- [@vitejs/plugin-react](https://github.com/vitejs/vite-plugin-react/blob/main/packages/plugin-react) uses [Oxc](https://oxc.rs)
- [@vitejs/plugin-react-swc](https://github.com/vitejs/vite-plugin-react/blob/main/packages/plugin-react-swc) uses [SWC](https://swc.rs/)

## React Compiler

The React Compiler is not enabled on this template because of its impact on dev & build performances. To add it, see [this documentation](https://react.dev/learn/react-compiler/installation).

## Expanding the ESLint configuration

If you are developing a production application, we recommend updating the configuration to enable type-aware lint rules:

```js
export default defineConfig([
  globalIgnores(["dist"]),
  {
    files: ["**/*.{ts,tsx}"],
    extends: [
      // Other configs...

      // Remove tseslint.configs.recommended and replace with this
      tseslint.configs.recommendedTypeChecked,
      // Alternatively, use this for stricter rules
      tseslint.configs.strictTypeChecked,
      // Optionally, add this for stylistic rules
      tseslint.configs.stylisticTypeChecked,

      // Other configs...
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

## Testing

The frontend uses [Vitest](https://vitest.dev/) + [React Testing Library](https://testing-library.com/docs/react-testing-library/intro) for unit / component tests, [MSW](https://mswjs.io/) for API mocking, and [Playwright](https://playwright.dev/) for end-to-end tests.

### Scope of the baseline suite

The initial suite is **intentionally smoke-only**: roughly 30 tests that verify each route mounts, renders something non-empty, and doesn't throw against default MSW handlers. It deliberately does NOT exercise:

- form submission, validation, or edit flows,
- mutation success / error paths,
- keyboard navigation, accessibility, or focus management,
- visual / style assertions.

Coverage sits at ~27% lines / ~18% functions after this baseline. The thresholds in `vitest.config.ts` are set just under the measured floor so CI blocks regressions without demanding coverage we don't yet have. **Future workstreams are expected to raise both the threshold and the reality** by adding substantive interaction tests — the project's long-term target is 70% lines / 65% branches.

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
