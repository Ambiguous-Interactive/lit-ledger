# Session 298 · Vite React plugin 6.3.1

The npm registry published `@vitejs/plugin-react` 6.3.1 during the
PostgreSQL work. Updated the web workspace's dependency floor and the npm
12.2.3 lockfile. The new package still accepts Vite 8. Its newer pluginutils
range resolves to the version already installed by the workspace.

The [upstream release](https://github.com/vitejs/vite-plugin-react/releases/tag/plugin-react%406.3.1)
registers `/@react-refresh` for Vite 8.4's extended filesystem policy.
An isolated server using that policy served the refresh runtime with both
6.3.0 and 6.3.1 for this checkout. The probe confirms the upgrade preserves
runtime access in this setup.

```bash
npm ci --workspaces --include-workspace-root
npm run build:packages
npm run build --workspace web
npm run lint --workspace web
npm run typecheck:test --workspace web
npm run typecheck:e2e --workspace web
npm run test --workspace web
npm audit --json
```

The clean install resolved 6.3.1. All 1,639 web tests passed. The build
outputs matched the 6.3.0 baseline byte for byte. Lint, type checks and the
npm audit passed. The audit reported zero vulnerabilities.
