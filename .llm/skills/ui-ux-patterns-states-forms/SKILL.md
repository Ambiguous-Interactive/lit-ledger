---
name: "ui-ux-patterns-states-forms"
description: "Application state and form design patterns for lit-ledger web UI: skeleton screens with aria-busy, specific actionable role=alert errors, empty states with a primary action and EmptyState/DataErrorState components, visible labels with aria-describedby/aria-invalid validation rules, fieldset grouping, and 44px touch/click target sizing. Use when implementing loading, error, empty states, or forms."
metadata:
  trigger: "loading state, skeleton screen, aria-busy, error state, role alert, empty state, EmptyState, DataErrorState, form labels, aria-describedby, aria-invalid, fieldset legend, touch target"
  category: "feature"
---

# Skill: UI/UX Patterns — Application States & Forms

Child of [ui-ux-patterns](SKILL.md); the checklist and sibling
topics live in the parent.

## Application States

### Loading States

Prefer skeleton screens over spinners for content areas:

```html
<!-- Skeleton screen for a card -->
<div class="card skeleton" aria-busy="true" aria-label="Loading content">
  <div class="skeleton-line skeleton-line--heading"></div>
  <div class="skeleton-line skeleton-line--full"></div>
  <div class="skeleton-line skeleton-line--short"></div>
</div>
```

Rules:

- Use `aria-busy="true"` on loading containers
- Match skeleton shapes to expected content layout
- Use spinners only for discrete actions (button submit, inline fetch)

### Error States

```html
<!-- WRONG — generic unhelpful error -->
<p class="error">Something went wrong.</p>

<!-- RIGHT — specific, actionable error -->
<div role="alert" class="error-banner">
  <p>
    <strong>Could not save changes.</strong> The server returned a timeout.
    <button type="button">Retry</button>
  </p>
</div>
```

Rules:

- Use `role="alert"` for errors that need immediate attention
- Provide a specific message and a recovery action
- Never show raw stack traces or status codes to users
- For fetch-result errors (React Query/SWR), use `<DataErrorState>` — see [ui-empty-error-states](../ui-empty-error-states/SKILL.md) for the severity ladder

### Empty States

```html
<div class="empty-state">
  <img src="/illustrations/no-results.svg" alt="" />
  <h2>No projects yet</h2>
  <p>Create your first project to get started.</p>
  <a href="/projects/new" class="btn btn-primary">Create Project</a>
</div>
```

Rules:

- Explain what the user is seeing (or not seeing)
- Provide a clear primary action to resolve the empty state
- Use illustrations sparingly — keep them decorative (`alt=""`)
- Use `<EmptyState>` from `@/components/EmptyState` — see [ui-empty-error-states](../ui-empty-error-states/SKILL.md)

## Form Design

See [web-accessibility](../web-accessibility/SKILL.md) for complete ARIA and label
requirements; this section covers UX-level patterns only.

### Labels and Validation

```html
<!-- WRONG — placeholder-only label -->
<input type="email" placeholder="Email address" />

<!-- RIGHT — visible label, helpful error -->
<label for="email">Email address</label>
<input
  type="email"
  id="email"
  aria-describedby="email-error"
  aria-invalid="true"
  required
/>
<p id="email-error" class="field-error">Enter a valid email address.</p>
```

Rules:

- Every input MUST have a visible `<label>`
- Use `aria-describedby` to link error messages
- Validate on blur and on submit (not only on submit)
- Mark invalid fields with `aria-invalid="true"`
- Group related fields with `<fieldset>` and `<legend>`

### Touch and Click Targets

```css
/* Recommended target sizes — WCAG 2.2 AA minimum is 24px */
.btn,
.link,
input[type="checkbox"] + label {
  min-height: 44px; /* 44px recommended (Apple HIG / WCAG best practice) */
  min-width: 44px;
  padding: var(--space-2) var(--space-4);
}
```

## Related Skills

- [ui-ux-patterns](SKILL.md) — parent skill: checklist and topic index.
- [ui-empty-error-states](../ui-empty-error-states/SKILL.md) — the shared
  `<EmptyState>` / `<DataErrorState>` components and severity ladder.
- [web-accessibility](../web-accessibility/SKILL.md) — full ARIA and label
  requirements.
