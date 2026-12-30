# Spec: `tu-agent docs` (part 1 of the repository documentation generator)

Requested and approved by Carlos on 2026-12-30. No ticket. Seeded from the plan approved in conversation; working prototype to port: `C:/code/wiki-demo/tu-agent/` (`source.mjs` content, `build.mjs` checker, `wiki.js` + `wiki.css` viewer, `icons.js`, `fonts.css`, `fuentes/`).

## Goal
A deterministic command that turns process descriptions (written by Claude, reviewed by a human) into a self-contained static website of clickable flow diagrams. It must refuse content that does not match the code, and report which steps are out of date when code changes. Readers open the site WITHOUT tu-agent, by opening `index.html` from disk.

## Contract
Input lives in the documented repo, under `docs/wiki/source/` (JSON, stdlib only):
- `index.json`: project title and description, output language (default `en`), areas with their processes (including processes not written yet), actors (who can act in a step: id, label, icon, whether to highlight), optional home path strip, optional notes ("worth checking"), optional rules page (groups of rules linking to steps).
- one `<process>.json` per process: a root diagram plus inner diagrams. A diagram has title, intro, colour family, icon, steps, arrows. A step has id, row, column (0 or 1), kind (action | decision | stop | end), actor, icon, title, summary, optional inner diagram, rule, warning, extra note, examples (situation, result, tone), symbol (the function that does the work), citations (file, exact text to find, number of lines), tests (file, test name, plain title). An arrow has from, to, route, optional lane, optional label.

Commands (each also as an MCP tool, per the repo's plugin-first rule):
- `tu-agent docs check`: validates everything, prints ALL problems with process/step, non-zero exit if any. Writes nothing.
- `tu-agent docs build`: check, then writes the site to `docs/wiki/`. Any check problem = nothing written.
- `tu-agent docs status`: lists out-of-date steps. No model call, writes nothing.
- `tu-agent docs accept <process>[/<diagram>/<step>]`: records that a human or Claude reviewed the step against the current code.

### Check rejects
- cited file missing, outside the repo, or not tracked by git (this keeps ignored files such as `.env` out of a published page);
- cited text found zero times or more than once in the file; cited test function not found;
- a cited snippet, or any authored text, that looks like a secret (reuse the existing detector);
- repeated ids, arrow or link to a step or diagram that does not exist, step without a way out (except stop/end), action/decision without actor, step without citation (except end);
- two steps in the same cell; an arrow that passes behind another step;
- unknown icon (valid names come from the embedded set), actor, kind, route, tone or colour family; unknown JSON fields (typos must not vanish silently).

### Usage and tests
For each step with a symbol: "used by" = graph callers PLUS a text search over tracked source, because the graph misses calls made inside function literals assigned to variables (seen with cobra commands: 8 of 12 functions). Results are deduplicated and exclude tests, comments and the definition itself. Tests = authored ones plus tests the graph links. The tool never runs tests. When none is found the page says no direct test was FOUND; it never claims the code is untested. With no graph, or a language the graph does not read, text search alone is used and the command says so.

### Out-of-date detection
A fingerprint per citation (hash of the cited snippet, line endings normalised) is stored in `docs/wiki/source/fingerprints.json`. `build` records fingerprints only for citations that have none; it must NEVER refresh an existing one, otherwise building would hide stale text. Only `accept` refreshes. A step is stale when a fingerprint differs. Pure line moves are not stale. When the cited text is no longer found, `status` reports the step, and `check` and `build` refuse until the citation is fixed (proposed at the human gate). Other stale steps still build and carry a visible "may be out of date" mark. Known limit: a change in code that no step cites is not noticed; docs must say so.

### Site
- Works from `file://`, no network requests, no server. Light and dark. Home, one page per diagram, search, step panel (summary, rule, warning, examples, used by, tests, note, code folded), rules page and "not written yet" pages. Same look as the prototype.
- Menu: only the selected process shows its parts; selecting another closes the first; clicking the open one toggles it. With more than 12 processes, processes are grouped by area and only one area is open.
- Source links go to the repo's web host at the built commit, derived from the `origin` remote with any credentials removed (GitHub and GitLab URL forms). No usable remote = plain text, no link. No local absolute path ever appears in the output.
- Warn (do not fail) when a cited file has uncommitted changes, or the commit is on no remote branch: links would be wrong.
- All authored text and code is escaped; it can never run as script.
- `build` overwrites only the files it owns and leaves other files in `docs/wiki/` alone. Same input and commit = byte-identical output.

## Edge cases
Missing `docs/wiki/source/` = clear error naming the path. Zero written processes = home page builds. CRLF files on Windows. Paths with spaces. Repo without git = clear error.

## Non-goals (part 1)
The skill that makes Claude write the content (part 2); documenting other processes (part 3); before/after documentation of a change; history; running tests; publishing or hosting; automatic diagram layout; translating the interface; new Go module dependencies; any model call from the binary; the frozen harness.

## Constraints
- Repo rules in CLAUDE.md: wrapped errors, no panics, interfaces in the consumer package, stdlib first, generic examples only in tests and docs (fictional code, never a real codebase), `docs/` updated.
- Lucide icons (ISC) and Geist fonts (OFL) are embedded as files, with their licence texts shipped in the generated site.
- The binary cannot test browser behaviour; Go tests cover data, files and safety. The conductor checks the page in a real browser.

## Design
Data and viewer are separate: Go validates and writes `data.js`; a fixed embedded viewer draws it. Why: the prototype proved it, and one viewer update reaches every repo. Rejected: rendering diagrams as SVG in Go (loses the interactive panel); a viewer needing `tu-agent docs serve` (readers do not have tu-agent); YAML or markdown sources (looser validation).
