---
description: Run tests for the project or a specific package. Supports unit tests,
  race detection, and coverage reports.
---

Determine the scope from the user's request:

- **All tests**: `go test -tags sqlite_fts5 ./... -race -count=1 -timeout 120s`
- **Specific package**: `go test -tags sqlite_fts5 ./<package>/... -race -v -count=1`
- **With coverage**: add `-coverprofile=coverage.out` then `go tool cover -html=coverage.out -o coverage.html`
- **Single test by name**: `go test -tags sqlite_fts5 ./... -run TestName -v`

After running:
1. Report total pass/fail count
2. List any failing tests with their error output
3. If coverage was requested, report total coverage percentage
4. Suggest which failing tests to investigate first based on the error messages
