---
name: "ui-empty-error-states-zero-count"
description: "StatCard zero-count policy — hideWhenZero vs showWhenZero decision matrix, explicit call-site prop requirement, the stat-card-zero-policy ESLint rule, and the adding-a-new-StatCard playbook"
metadata:
  trigger: "StatCard, hideWhenZero, showWhenZero, zero-count, stat-card-zero-policy, count 0, dashboard tile"
  category: "feature"
---

# Skill: UI Empty/Error States — Zero-Count Cards

Parent skill: [ui-empty-error-states](SKILL.md)

**Trigger**: When adding or reviewing a `<StatCard>` that can render
with `count === 0`.

---

## Decision Matrix: Zero-Count Cards

`<StatCard>` with `count === 0` has two policies
(`hideWhenZero`/`showWhenZero`):

| Policy                          | Use when                                   | Trade-off                            |
| ------------------------------- | ------------------------------------------ | ------------------------------------ |
| Hide (`hideWhenZero` — default) | The card is meaningful only with data      | Cleaner dashboard; less discoverable |
| Show (`showWhenZero={true}`)    | The card's _presence_ itself is the signal | Discoverable; more clutter           |

Examples of legitimate `showWhenZero={true}`:

- Source registry tiles ("Calibre source exists, you just have no books
  in it yet") — presence communicates the connector is wired.
- Onboarding scaffolding tiles meant to invite the first action.

Always make the choice **explicit** at the call-site. The
`lit-ledger/stat-card-zero-policy` ESLint rule rejects a `<StatCard>`
that could render with `count === 0` and supplies neither prop.

---

## Playbook: Adding a New StatCard

1. Decide policy: is the card meaningful at zero? If no →
   `hideWhenZero`. If yes (presence is the signal) →
   `showWhenZero={true}` with a comment explaining why.
2. Pass `to={...}` (Clickability Contract) or `as="static"`.
3. Add a Vitest covering both the zero-render branch and the populated
   branch.
4. Run `cd web && npm run lint && npx vitest run`.
