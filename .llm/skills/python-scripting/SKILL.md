---
name: "python-scripting"
description: "Writing Python automation and utility scripts"
metadata:
  trigger: "python, script, automation, pip"
  category: "feature"
---

# Skill: Python Scripting

**Trigger**: When writing Python scripts for automation, tooling, or utilities.

---

## When to Use

- Build and deployment scripts
- Code generation tools
- Data processing utilities
- LLM infrastructure scripts (alternative to PowerShell)

## When NOT to Use

- Core application logic (use Go)

---

## Script Template

```python
#!/usr/bin/env python3
"""Brief description of what this script does."""

from __future__ import annotations

import argparse
import sys
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verbose", action="store_true")
    args = parser.parse_args()

    # Script logic here

    return 0


if __name__ == "__main__":
    sys.exit(main())
```

## Rules

1. **Type hints on all functions** — use `from __future__ import annotations`
2. **Use `pathlib.Path`** — never `os.path.join`
3. **Use `argparse`** for CLI arguments
4. **Return exit codes** — 0 for success, non-zero for failure
5. **Format with `ruff format`** and **lint with `ruff check`**
6. **Use `if __name__ == "__main__":` guard** — always

## Formatting

```bash
ruff format script.py
ruff check --fix script.py
```

---

## Related Skills

- [shell-scripting](../shell-scripting/SKILL.md)
- [formatting](../formatting/SKILL.md)
