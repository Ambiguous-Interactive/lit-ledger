# Skill: Security Review

<!-- trigger: security, owasp, vulnerability, injection, auth | OWASP Top 5 checklist, Go + Python sections | Core -->

**Trigger**: When reviewing code that handles user input, authentication,
authorization, file I/O, or network communication.

---

## When to Use

- Any code touching user input or external data
- Authentication and authorization logic
- File system or database operations
- HTTP handlers and API endpoints
- Before landing changes that affect security boundaries

## When NOT to Use

- Pure internal data transformations with no I/O
- Test-only code with no production impact

---

## OWASP Quick-Scan Checklist

Run through these five categories for every security-relevant change:

### 1. Injection

- [ ] All SQL uses parameterized queries (never string concatenation)
- [ ] Shell commands use `exec.Command` args (never `sh -c` + string)
- [ ] Template rendering uses auto-escaping (`html/template`, not
      `text/template`)
- [ ] Log output does not include unsanitized user input

### 2. Broken Authentication / Access Control

- [ ] Endpoints check authorization (not just authentication)
- [ ] No hard-coded credentials, tokens, or secrets
- [ ] Secrets come from environment variables or secret stores
- [ ] Password comparison uses constant-time functions
- [ ] One-use auth/OIDC state is consumed before external code/token
      redemption, and strict recovery paths that reject forwarded headers set
      audit IPs from the transport remote explicitly

### 3. Sensitive Data Exposure

- [ ] No secrets in logs, error messages, or stack traces
- [ ] PII is not stored in plain text where encryption is feasible
- [ ] HTTP responses don't leak internal paths or versions

### 4. Security Misconfiguration

- [ ] CORS settings are explicit (no wildcard in production)
- [ ] TLS is enforced for external communication
- [ ] Debug endpoints are not exposed in production builds
- [ ] File permissions are restrictive (0600/0644, not 0777)

### 5. Vulnerable Dependencies

- [ ] No known CVEs in `go.sum` / `requirements.txt` dependencies
- [ ] Minimum necessary dependency scope (don't import a framework
      for one function)

---

## Go-Specific Checks

```go
// WRONG — SQL injection
db.Query("SELECT id, title FROM books WHERE title = '" + title + "'")

// RIGHT — parameterized
db.Query("SELECT id, title FROM books WHERE title = ?", title)
```

```go
// WRONG — command injection
exec.Command("sh", "-c", "convert "+userFile)

// RIGHT — explicit args
exec.Command("convert", userFile)
```

```go
// WRONG — path traversal
http.ServeFile(w, r, filepath.Join(baseDir, r.URL.Path))

// RIGHT: Resolve absolute path and verify prefix
abs, err := filepath.Abs(filepath.Join(baseDir, filepath.Clean(userPath)))
if err != nil || !strings.HasPrefix(abs, filepath.Clean(baseDir)+string(os.PathSeparator)) {
    http.Error(w, "invalid path", http.StatusBadRequest)
    return
}
```

```go
// WRONG — weak randomness for security
token := fmt.Sprintf("%d", rand.Int())

// RIGHT — cryptographic randomness
b := make([]byte, 32)
if _, err := crypto_rand.Read(b); err != nil {
    return fmt.Errorf("generating token: %w", err)
}
token := base64.URLEncoding.EncodeToString(b)
```

## Python-Specific Checks

```python
# WRONG — SQL injection
cursor.execute(f"SELECT id, title FROM books WHERE title = '{title}'")

# RIGHT — parameterized
cursor.execute("SELECT id, title FROM books WHERE title = %s", (title,))
```

```python
# WRONG — unsafe deserialization
data = pickle.loads(user_input)

# RIGHT — use safe formats
data = json.loads(user_input)
```

```python
# WRONG — path traversal
path = base_dir / user_supplied_path

# RIGHT — resolve and verify
path = (base_dir / user_supplied_path).resolve()
if not path.is_relative_to(base_dir):
    raise ValueError("path traversal attempt")
```

```python
# WRONG — shell injection
subprocess.run(f"convert {user_file}", shell=True)

# RIGHT — explicit args
subprocess.run(["convert", user_file], check=True)
```

---

## Related Skills

- [review-code-changes](./review-code-changes.md)
- [defensive-programming](./defensive-programming.md)
