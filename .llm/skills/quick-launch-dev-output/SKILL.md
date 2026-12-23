---
name: "quick-launch-dev-output"
description: "Terminal output contracts for the lit-ledger dev launchers: OSC-8 clickable URL escape sequences for Bash and PowerShell, terminal compatibility matrix and graceful degradation, the bundled OTLP collector fail-loud startup, and planned future extensions. Use when changing launcher console output or collector bring-up."
metadata:
  trigger: "OSC-8, clickable URL, hyperlink terminal, escape sequence, OTel collector, OTLP, dev output, future extensions"
  category: "feature"
---

# Skill: Quick-Launch Dev — Output & OTel Collector

Child of [quick-launch-dev](../quick-launch-dev/SKILL.md); the reliability policy lives
in the parent.

## OSC-8 Clickable URL Escape Sequence

```bash
printf '\e]8;;%s\e\\%s\e]8;;\e\\\n' "$url" "$url"
```

```powershell
$esc = [char]27
"${esc}]8;;${Url}${esc}\${Url}${esc}]8;;${esc}\"
```

### Terminal Compatibility

- Supported: VS Code terminal, Windows Terminal (1.9+), iTerm2,
  GNOME Terminal (VTE 0.50+), Kitty, Hyper, WezTerm, Alacritty (0.13+)
- Not supported: older macOS Terminal.app, some SSH multiplexers
- Graceful degradation: unsupported terminals display the raw URL
  text without the hyperlink — still usable

## Bundled OTel collector

`scripts/dev.sh` brings up the bundled OTLP collector before backend
launch. A `docker compose up` failure is fatal unless the operator
passed `--no-otel`. See
[otel-first-logging](../otel-first-logging/SKILL.md)
("Bundled collector startup must fail loud") for rationale.

## Future Extensions

- Live-reload via `air` (when `.air.toml` is present); `--air` flag.
- `--open` flag for `xdg-open`/`open` browser auto-launch.

## Related Skills

- [quick-launch-dev](../quick-launch-dev/SKILL.md) — parent skill: reliability policy.
- [otel-first-logging](../otel-first-logging/SKILL.md) — bundled OTLP
  collector startup contract.
