# Session 203 · Dependency and toolchain upgrade

The required vulnerability scan blocked PR #174 on two Echo v4 findings. The upgrade moved the HTTP layer to Echo v5.4.7 and the supervisor to the maintained Moby client and API modules. The current govulncheck, run against Go 1.27.4, reports no called vulnerabilities. The old Moby exceptions were removed after the scan showed they no longer applied.

CI and the devcontainer now use Node 26 LTS. The native workspace uses Expo SDK 58 and its supported React, React Native, and TypeScript versions. The web and shared builds use TypeScript 7. Upgraded browser accessibility checks exposed a book-card accessible-name mismatch. The card now exposes its visible title and footer together to assistive technology.

The upgrade also refreshes production and development images, PostgreSQL migration CI, Go and Python development tools, and the devcontainer's PowerShell feature and Corepack. Workflow and image mirror contracts passed locally. The combined Go suite and all 18 weekly browser checks passed, including creating and searching for the same book after reload against a real SQLite backend.
