#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

contract_init "editor safety contracts"

assert_pattern_in_file '^\.vscode/$' \
    ".gitignore must keep local VS Code workspace settings out of git by default" \
    ".gitignore"

if git check-ignore -q --no-index -- ".vscode/settings.json"; then
    :
else
    contract_record_failure \
        ".vscode/settings.json must be ignored so local editor/AI preferences are not committed by default" \
        ".gitignore" \
        "ignore" \
        ".vscode/settings.json"
fi

if ! command -v python3 >/dev/null 2>&1; then
    contract_record_failure \
        "editor safety contracts require python3 to parse JSON/JSONC editor settings" \
        "scripts/editor-safety-contracts.test.sh" \
        "tooling" \
        "python3"
    contract_finish
fi

scan_output=""
if ! scan_output="$(python3 - "$REPO_ROOT" <<'PY' 2>&1
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

repo_root = sys.argv[1]
EDITOR_CONFIG_GLOBS = (
    ".vscode/*",
    ".claude/*.json",
    ".cursor/*",
    ".continue/*",
    ".windsurf/*",
    ".zed/*",
)


def strip_jsonc_comments(value):
    out = []
    i = 0
    in_string = False
    escaped = False
    while i < len(value):
        ch = value[i]
        nxt = value[i + 1] if i + 1 < len(value) else ""
        if in_string:
            out.append(ch)
            if escaped:
                escaped = False
            elif ch == "\\":
                escaped = True
            elif ch == '"':
                in_string = False
            i += 1
            continue
        if ch == '"':
            in_string = True
            out.append(ch)
            i += 1
            continue
        if ch == "/" and nxt == "/":
            while i < len(value) and value[i] not in "\r\n":
                i += 1
            continue
        if ch == "/" and nxt == "*":
            i += 2
            while i + 1 < len(value) and value[i : i + 2] != "*/":
                out.append("\n" if value[i] in "\r\n" else " ")
                i += 1
            i += 2 if i + 1 < len(value) else 0
            continue
        out.append(ch)
        i += 1
    return "".join(out)


def remove_trailing_commas(value):
    out = []
    i = 0
    in_string = False
    escaped = False
    while i < len(value):
        ch = value[i]
        if in_string:
            out.append(ch)
            if escaped:
                escaped = False
            elif ch == "\\":
                escaped = True
            elif ch == '"':
                in_string = False
            i += 1
            continue
        if ch == '"':
            in_string = True
            out.append(ch)
            i += 1
            continue
        if ch == ",":
            j = i + 1
            while j < len(value) and value[j].isspace():
                j += 1
            if j < len(value) and value[j] in "}]":
                i += 1
                continue
        out.append(ch)
        i += 1
    return "".join(out)


def git(repo, *args, text=True):
    return subprocess.run(
        ["git", "-C", repo, *args],
        check=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=text,
    ).stdout


def git_z(repo, *args):
    raw = git(repo, *args, text=False)
    return [item.decode("utf-8") for item in raw.split(b"\0") if item]


def scan_bytes(data, path, source):
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError as exc:
        return [("ERROR", path, source, f"invalid utf-8: {exc}")]

    findings = []
    parsed = None
    for candidate in (text, remove_trailing_commas(strip_jsonc_comments(text))):
        try:
            parsed = json.loads(candidate)
            break
        except json.JSONDecodeError:
            parsed = None

    if isinstance(parsed, dict):
        if parsed.get("claudeCode.allowDangerouslySkipPermissions") is True:
            findings.append(
                (
                    "FINDING",
                    path,
                    source,
                    "claudeCode.allowDangerouslySkipPermissions=true",
                )
            )
        if parsed.get("claudeCode.initialPermissionMode") == "bypassPermissions":
            findings.append(
                (
                    "FINDING",
                    path,
                    source,
                    "claudeCode.initialPermissionMode=bypassPermissions",
                )
            )

    whole_file_checks = (
        (
            "claudeCode.allowDangerouslySkipPermissions=true",
            r'"claudeCode\.allowDangerouslySkipPermissions"\s*:\s*true\b',
        ),
        (
            "claudeCode.initialPermissionMode=bypassPermissions",
            r'"claudeCode\.initialPermissionMode"\s*:\s*"bypassPermissions"',
        ),
    )
    for label, pattern in whole_file_checks:
        if re.search(pattern, text, flags=re.MULTILINE):
            findings.append(("FINDING", path, source, label))

    return sorted(set(findings))


def candidate_blobs(repo):
    seen_index = set()
    staged = git_z(
        repo,
        "diff",
        "--cached",
        "--name-only",
        "-z",
        "--diff-filter=ACMR",
        "--",
        *EDITOR_CONFIG_GLOBS,
    )
    for path in staged:
        try:
            data = git(repo, "show", f":{path}", text=False)
            seen_index.add(path)
            yield path, "index", data
        except subprocess.CalledProcessError as exc:
            detail = (exc.stderr or b"").decode("utf-8", errors="replace").strip()
            yield path, "index", None, detail or "git show failed"

    tracked = git_z(repo, "ls-files", "-z", "--", *EDITOR_CONFIG_GLOBS)
    seen_worktree = set()
    for path in tracked:
        if path not in seen_index:
            try:
                data = git(repo, "show", f":{path}", text=False)
                yield path, "index", data
            except subprocess.CalledProcessError as exc:
                detail = (exc.stderr or b"").decode("utf-8", errors="replace").strip()
                yield path, "index", None, detail or "git show failed"

        absolute = os.path.join(repo, path)
        if os.path.isfile(absolute):
            seen_worktree.add(path)
            try:
                with open(absolute, "rb") as fh:
                    yield path, "worktree", fh.read()
            except OSError as exc:
                yield path, "worktree", None, str(exc)

    untracked = git_z(
        repo,
        "ls-files",
        "--others",
        "--exclude-standard",
        "-z",
        "--",
        *EDITOR_CONFIG_GLOBS,
    )
    for path in untracked:
        if path in seen_worktree:
            continue
        absolute = os.path.join(repo, path)
        if not os.path.isfile(absolute):
            continue
        try:
            with open(absolute, "rb") as fh:
                yield path, "worktree", fh.read()
        except OSError as exc:
            yield path, "worktree", None, str(exc)


def run_scanner_self_tests():
    errors = []
    dangerous = b'{"claudeCode.allowDangerouslySkipPermissions": true}\n'
    if not any(item[0] == "FINDING" for item in scan_bytes(dangerous, "fixture.json", "self-test")):
        errors.append("dangerous JSON fixture did not produce a finding")
    invalid = dangerous + b"\xff"
    if not any(item[0] == "ERROR" for item in scan_bytes(invalid, "fixture.json", "self-test")):
        errors.append("invalid UTF-8 fixture did not fail closed")

    tmp = tempfile.mkdtemp(prefix="editor-safety-contract-")
    try:
        git(tmp, "init")
        os.makedirs(os.path.join(tmp, ".vscode"), exist_ok=True)
        with open(os.path.join(tmp, ".gitignore"), "w", encoding="utf-8") as fh:
            fh.write(".vscode/\n")
        settings_path = os.path.join(tmp, ".vscode", "settings.json")
        with open(settings_path, "wb") as fh:
            fh.write(dangerous)
        git(tmp, "add", ".gitignore")
        git(tmp, "add", "-f", ".vscode/settings.json")
        with open(settings_path, "w", encoding="utf-8") as fh:
            fh.write('{"editor.formatOnSave": true}\n')
        staged_findings = []
        for candidate in candidate_blobs(tmp):
            path, source, data, *rest = candidate
            if data is None:
                continue
            staged_findings.extend(scan_bytes(data, path, source))
        if not any(item[1] == ".vscode/settings.json" and item[2] == "index" for item in staged_findings):
            errors.append("staged dangerous editor settings were not scanned from the index")

        git(tmp, "config", "user.email", "contracts@example.com")
        git(tmp, "config", "user.name", "Editor Safety Contracts")
        git(tmp, "commit", "-m", "dangerous baseline")
        os.remove(settings_path)
        tracked_deleted_findings = []
        for candidate in candidate_blobs(tmp):
            path, source, data, *rest = candidate
            if data is None:
                continue
            tracked_deleted_findings.extend(scan_bytes(data, path, source))
        if not any(
            item[1] == ".vscode/settings.json" and item[2] == "index"
            for item in tracked_deleted_findings
        ):
            errors.append("tracked dangerous editor settings were not scanned when deleted only from the worktree")
    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    return errors


results = []
for error in run_scanner_self_tests():
    results.append(("ERROR", "<editor-safety-self-test>", "self-test", error))

for candidate in candidate_blobs(repo_root):
    path, source, data, *rest = candidate
    if data is None:
        results.append(("ERROR", path, source, rest[0] if rest else "unreadable"))
        continue
    results.extend(scan_bytes(data, path, source))

for row in sorted(set(results)):
    print("\t".join(row))
PY
)"
then
    contract_record_failure \
        "editor safety scanner must fail closed instead of crashing or dropping findings" \
        "scripts/editor-safety-contracts.test.sh" \
        "scanner-fatal" \
        "$scan_output"
    contract_finish
fi

while IFS=$'\t' read -r finding_type config_path source detail; do
    [[ -z "$finding_type" ]] && continue
    case "$finding_type" in
        ERROR)
            contract_record_failure \
                "tracked, staged, or stageable editor/AI config could not be scanned for permission-bypass settings" \
                "$config_path" \
                "scanner-error:${source}" \
                "$detail"
            ;;
        FINDING)
            contract_record_failure \
                "tracked, staged, or stageable editor/AI config must not relax permission prompts for all contributors" \
                "$config_path" \
                "permission-bypass-setting:${source}" \
                "$detail"
            ;;
        *)
            contract_record_failure \
                "editor safety scanner emitted an unknown result type" \
                "scripts/editor-safety-contracts.test.sh" \
                "scanner-output" \
                "$finding_type"
            ;;
    esac
done <<< "$scan_output"

contract_finish
