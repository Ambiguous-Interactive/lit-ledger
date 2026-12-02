# Session 291 · Vite 8.4.1

The Vite patch published during the npm 12 rollout. The
[upstream release](https://github.com/vitejs/vite/releases/tag/v8.4.1)
includes fixes for development resolution and updates its PostCSS and
Rolldown requirements.

On `4274720a4edf`, all web build and Vitest consumers resolved Vite
8.4.0. A direct workspace install of 8.4.1 left 8.4.0 at the root for
Vitest and several Vite peers. A targeted workspace update moved every
consumer to one 8.4.1 installation.

```bash
npm update vite --save --package-lock-only --workspaces --include-workspace-root
npm ci
npm ls vite --all
npm run build:packages
npm run build --workspace web
npm run lint --workspace web
npm run test --workspace web
```

On Linux ARM64 with Node 26.14.0 and npm 12.2.3, the production web output
matched the Vite 8.4.0 baseline byte for byte. The Vite 8.4.1 build, peer
and ESLint guards, and all 1,636 web tests passed. The lockfile change
retains the previous peer metadata for unrelated packages.

Chromium passed 47 fixture-backed journeys and three SQLite-backed
browser journeys. The SQLite server used the identical embedded assets
from the baseline build. A clean install with the focused lockfile also
resolved one Vite version and reported zero npm audit findings.
