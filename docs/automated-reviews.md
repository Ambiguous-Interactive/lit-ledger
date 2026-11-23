# Automated reviews

## PR review

OpenAI Review uses the organization’s [pinned shared reviewer](https://github.com/Ambiguous-Interactive/review-tools/blob/5aabfe60ec294f8160b70d0a712c561db5e3fa29/.github/workflows/openai-review.yml). It comments on ready same-repository PRs from human authors and reports partial coverage on large diffs. Each invocation allows two chunks of 40,000 characters. Make the organization or repository Actions secret `OPENAI_API_KEY` available to Lit Ledger and allow the shared workflow in Actions settings. The caller honors `OPENAI_REVIEW_MODEL` and `OPENAI_REVIEW_EFFORT`, with Luna as the fallback model.

## Weekly review

Open **Actions → Weekly improvement review → Run workflow** on the default branch. Scheduled runs start Mondays at 06:23 UTC. Start in report-only mode. The capture job uses Chromium fixtures for onboarding, responsive layouts and keyboard navigation to a borrower. An isolated Go server with a fresh SQLite database exercises add, reload and search through the UI. A reader can inspect the expected outcome, observed result, route, viewport and axe selector for each checkpoint, plus screenshots and first-failure traces in the 14-day browser artifact.

The judge defaults to `gpt-6.1-terra` at medium reasoning effort. `OPENAI_UI_REVIEW_MODEL` overrides the weekly judge. It receives nine bounded synthetic observations and up to two screenshots. Failed tasks and overflow get priority, then the healthy selection rotates between mobile/desktop library and detail pairs. The run summary shows deterministic results even without an API key. The 30-day report artifact includes the returned model, prompt version, token usage, estimated cost and evidence for triage. Treat model explanations as hypotheses and reproduce them before approving a change.

At 11,327 uncached input tokens and 1,075 output tokens, the estimated cost is $0.01670 on Terra and $0.00167 on Luna. One weekly call of that size would cost about $0.87 or $0.09 a year respectively. Image detail, actual reasoning output and cache activity affect billed usage. [Recorded usage fixture](https://github.com/Ambiguous-Interactive/signal-fish-cloud/blob/main/scripts/ui-review/review.test.mjs) · [Terra pricing](https://developers.openai.com/api/docs/models/gpt-6.1-terra) · [Luna pricing](https://developers.openai.com/api/docs/models/gpt-6-luna)

## Calibrate and enable proposals

1. Run **Actions → Calibrate weekly review** on the default branch. It renders six synthetic seeded defects and six matched controls, freezes their evidence and compares Terra with Luna twice per checkpoint (48 calls). Cases cover clipping, focus, recovery copy, accessible name, persistence and contrast.
2. Give each grader only the `calibration-grader-<run>-<attempt>` artifact. In the first pass, record validity, approval, duplicate and deterministic grades in the shuffled `blind.csv` using its linked observations and screenshots. Leave `matches_seed` blank. Freeze those grades before opening the seed key. The coordinator then uses `labels.json` from the matching `calibration-coordinator-<run>-<attempt>` artifact to complete `matches_seed` with the grader, preserving model blinding. Repository readers can access all Actions artifacts, so arrange this separation when distributing the files. For scoring, replace the coordinator bundle’s `blind.csv` with the fully graded copy and run `python3 -B scripts/weekly-review/calibrate.py score --run-dir <coordinator-directory>` from the matching repo revision. Keep `score.json` with the human review record. Both repeats must recover a seed within the same evidence group to earn that group’s recall credit. Overall recall counts recovery across groups. Ties go to Luna.
3. Set `OPENAI_UI_REVIEW_MODEL` to the selected eligible model. Run the real weekly workflow in report-only mode for at least two weeks. Review production-shaped outcomes and reproducibility against the synthetic calibration results. Two distinct completed shadow runs for the model, at least seven calendar days apart, are required for publication.
4. A maintainer copies the selected model’s measured scores into the `UI_REVIEW_APPROVAL` Actions variable with the actual returned model ID and two shadow workflow run IDs. Its JSON keys are `model`, `precision`, `approval_rate`, `false_high` and `shadow_runs` (array of two integer IDs). Enable `UI_REVIEW_PUBLISH_ENABLED=true` after approval. Thresholds are 70% precision, 60% approval, and at most one unsupported high or critical finding. A different model requires its own approval and shadow evidence.
5. Eligible runs file up to three individual `needs-owner-review` proposals. Each includes a reproduction check and run link. Open and closed bot proposals suppress matching fingerprints. A separate issue-writing job verifies the approval and pilot runs. Set `UI_REVIEW_PUBLISH_ENABLED=false` to return to report-only operation.

For an offline weekly replay, extract the browser artifact under `web/test-results` and run the command below from the repository root. It writes `weekly-review.json` and appends to the summary file.

```bash
env -u OPENAI_API_KEY GITHUB_STEP_SUMMARY=/tmp/lit-ledger-review.md python3 -B scripts/weekly-review/review.py
```

The first local pilot's book-detail fixture rendered an empty page that passed axe. Asserting the route root exposed 4.4:1 contrast on Delete. The repaired fixture now exercises the destructive button on a rendered book. [Playwright accessibility testing](https://playwright.dev/docs/accessibility-testing) · [Dispatch-room calibration protocol](https://github.com/Ambiguous-Interactive/dispatch-room/blob/main/docs/ui-review/calibration/README.md)
