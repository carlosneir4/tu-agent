[decision/docs-source-check] rev:1 2026-12-30
Decision: `docsite.Check` lists every mistake of the documentation source in one run. A custom decoder replaces DisallowUnknownFields, which stops at the first unknown field. A value of the wrong JSON type is reported once and stored in badPlaces; checks that depend on that value stay silent, and all other checks still run.
Why: an author (Claude) that sees only some mistakes needs several runs to fix a file.
Alternatives rejected: skipping the whole file after a wrong type (it hid unrelated mistakes); guessing misspelled fields with "did you mean" (nobody asked for it, it gave false type problems).
Trap: never mark a place in badPlaces from an authored id. The process id "index" marked index.json itself as bad and silenced the whole index. A rejected id is kept as processFile.rejected instead.
Scope: structure only. Citations against real code are checked by the next feature, code-citations.
