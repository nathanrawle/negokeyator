# negokeyator development

- Keep collectors, normalization/analysis, terminal UI, and raw input capture separate.
- Treat source configuration as read-only. Do not execute binding actions or start configured app instances to discover maps.
- Preserve provenance and coverage. Unknown conditions or missing data must remain visible.
- Prefer standard Go facilities and the existing dependencies; justify additions.
- Add behavior tests for parsing, precedence, transforms, mode/scope, and terminal cleanup.
- Run focused tests first, then `go test ./...`, `go test -race ./...`, `go vet ./...`, and a build at the final tip.
- Use `python3 tests/pty_check.py bin/negokeyator` to check interactive behavior and terminal restoration.
- Work on a branch, commit meaningful units, and publish only when requested.
