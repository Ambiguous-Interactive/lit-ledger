#!/usr/bin/env node
// Cross-platform launcher for `npm run hooks:install`.
//
// On Windows: invokes scripts/install-hooks.ps1 via `pwsh` so the Windows
// PATH (e.g. scoop-installed `make`, `git`) is honored. The previous
// implementation invoked `bash scripts/install-hooks.sh` directly, which
// resolved to whatever bash npm found first — frequently WSL bash, whose
// /mnt/c view of the working tree does NOT inherit Windows-native PATH
// entries, producing `make: command not found` despite the user having
// installed make in PowerShell via scoop.
//
// On every other platform: invokes scripts/install-hooks.sh via `bash`
// exactly as before. The .sh script remains the source of truth for the
// install-hooks contract tests (scripts/install-hooks-contracts.test.sh).
//
// We deliberately do NOT auto-fall-back to bash on Windows: if `pwsh` is
// missing we want a clear, actionable error that points at the right
// runtime, not a silent retry that re-introduces the original failure.

import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import fs from 'node:fs';

const scriptsDir = path.dirname(fileURLToPath(import.meta.url));
const isWindows = process.platform === 'win32';

const shell = isWindows ? 'pwsh' : 'bash';
const scriptPath = path.join(
    scriptsDir,
    isWindows ? 'install-hooks.ps1' : 'install-hooks.sh',
);

if (!fs.existsSync(scriptPath)) {
    console.error(`hooks:install: launcher script not found: ${scriptPath}`);
    process.exit(1);
}

const args = isWindows
    ? ['-NoProfile', '-NonInteractive', '-File', scriptPath]
    : [scriptPath];

const result = spawnSync(shell, args, { stdio: 'inherit' });

if (result.error) {
    const hint = isWindows
        ? "PowerShell 7+ is required to run install-hooks on Windows. Install it via 'scoop install pwsh' (or 'winget install Microsoft.PowerShell') and re-run: npm run hooks:install"
        : "bash is required to run install-hooks. Install via: 'sudo apt-get install bash' (Debian/Ubuntu) or 'brew install bash' (macOS), then re-run: npm run hooks:install";
    console.error(
        `hooks:install: failed to launch '${shell}': ${result.error.message}\n${hint}`,
    );
    process.exit(1);
}

// Propagate child termination signals (e.g. Ctrl-C / SIGINT) so npm and the
// invoking shell observe the correct exit reason instead of a synthetic 1.
// spawnSync sets result.signal when the child was terminated by a signal,
// and result.status is null in that case.
if (result.signal) {
    // Re-raise the same signal against ourselves so the parent sees the
    // canonical 128+signal exit code. Fall back to a non-zero exit if the
    // platform refuses the signal (Windows maps a small set of signals).
    try {
        process.kill(process.pid, result.signal);
    } catch {
        process.exit(1);
    }
    // process.kill above will terminate this process; the next line is a
    // belt-and-suspenders fallback in case the signal is swallowed.
    process.exit(1);
}

process.exit(result.status ?? 1);
