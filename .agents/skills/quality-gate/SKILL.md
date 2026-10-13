---
name: quality-gate
description: Before declaring implementation complete, run fresh full tests, real local integration dependencies, lint, format, and build for every application touched.
---

# Quality gate

Discover existing scripts and run the whole affected application, not only edited files:

1. Format check, including `.svelte` files.
2. Full lint/static analysis.
3. Unit tests and real local integration tests. Skips and HTTP mocks alone do not prove integration.
4. Build supported targets; explicitly report unavailable platforms.
5. Run database suites 2–3 times and Go concurrency tests with `-race`.

Use mise and FVM. PostgreSQL integration tests across all three Go demos now create isolated schemas per test; run the repeated race suites with Go's default package parallelism to verify isolation, while keeping within-test concurrency enabled. Do not reintroduce `-p=1` as a substitute for schema isolation.

Report missing lint, E2E, adapters, platforms, or other gates as pending, not “all green.” Re-run fresh immediately before an authorized commit. Preserve unrelated user work; ask before consequential fixes outside scope.
