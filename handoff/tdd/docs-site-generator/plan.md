# Plan: `tu-agent docs` (part 1 of the repository documentation generator)

## Summary
We add a command, `tu-agent docs`, with four actions: `check`, `build`, `status` and `accept`. It reads process descriptions in JSON, compares them with the real code, and writes a static website of clickable flow diagrams. Readers open `docs/wiki/index.html` from disk and do not need tu-agent.

## Goal
Given a source that matches the code, `tu-agent docs build` writes a complete offline site; given any mismatch it writes nothing and lists every problem; after a code change, `tu-agent docs status` lists the steps whose cited code changed.

## Open points

The spec has a gap in each of these places. The scenarios already follow the recommendations. Tell us if you want another answer.

1. **Cited text that was deleted from the code.** The spec contradicts itself. `check` must reject text that is not found. But an out-of-date step "still builds", and "text no longer found" is one of the out-of-date cases.
   *Recommendation:* `status` reports the step. `check` and `build` refuse until the citation is fixed. A step whose code changed, but whose text is still found, builds with the mark. The cost: one deleted function blocks the whole build.
2. **Two arrows on the same side of a diagram.** The prototype has a fifth arrow value that moves an arrow to a second lane. The spec does not list it. Without it, some arrows in the prototype would lie on top of each other.
   *Recommendation:* add an optional arrow field `lane` (1 or 2, default 1), only for the routes `left` and `right`.
3. **False alarms from the secret detector.** The existing detector also matches normal code such as `token = os.Getenv("X")`.
   *Recommendation:* keep it strict, with no way to switch it off. The message names the step, and the author cites other lines.
4. **Uses found only by text search.** The search compares names. It can list a call to a different function with the same name.
   *Recommendation:* show a small "text match" label on those entries. This is a small addition to the prototype's look.
5. **A web page that already exists.** Another tool or person may already have written `docs/wiki/index.html`.
   *Recommendation:* refuse to overwrite it unless it has our generator tag.
6. **The licence texts are not in the prototype.** The spec requires them in the site.
   *Recommendation:* before feature 6, the conductor adds the official Lucide and Geist licence files. Nobody should write them from memory.

One new exported method in an existing package also needs your approval: `Graph.TestedBy`. See "Changes to existing code".

## Non-goals
- The skill that makes Claude write the content (part 2), and documenting other processes (part 3).
- Before/after documentation of a change, history, running tests, publishing or hosting.
- Automatic diagram layout, and translating the interface.
- New Go module dependencies, any model call from the binary, and the frozen standalone agent.

## Features and scenarios

Six features, in delivery order. Each one can be tested alone with Go tests.

### 1. `source-check`: find mistakes in the description files
Gives the first working `docs check`, with its MCP tool (a function that Claude Code can call).
- @s1 A correct source passes, and nothing is written.
- @s2 All mistakes are listed in one run, and the command fails.
- @s3 Broken structure is rejected: repeated ids, missing targets, no way out, two steps in one cell, unused diagrams, unlisted files.
- @s4 An unknown icon, actor, kind, route, tone or colour is rejected.
- @s5 Every misspelled field is reported, not only the first.
- @s6 An arrow that passes behind another step is rejected.
- @s7 A missing source folder, or a folder without git, gives a clear error.
- @s8 The MCP tool gives the same answer as the command.

### 2. `code-citations`: compare the descriptions with the code
A citation is a pointer to code: a file, an exact text to find, and a number of lines. After this feature, `docs check` does everything the spec asks of it.
- @s1 A cited file that is missing, outside the repo, ignored, untracked or a symbolic link is rejected.
- @s2 The cited text must be on exactly one line.
- @s3 A citation cannot be longer than the file.
- @s4 Windows line endings and spaces in paths work.
- @s5 An authored test that does not exist is rejected.
- @s6 A probable secret stops the check, and is not printed.

### 3. `out-of-date`: know which steps need a new review
Gives `docs status` and `docs accept`, with their MCP tools.
- @s1 A new step gets its first fingerprint (a hash of the cited code).
- @s2 Changed code makes the step out of date.
- @s3 Recording new fingerprints never replaces an old one.
- @s4 Moved lines and changed line endings are ignored.
- @s5 Deleted code is reported, and `status` does not fail.
- @s6 Editing a citation does not count as a review.
- @s7 `accept` refreshes only the named step or process.
- @s8 `accept` refuses a step it cannot verify.
- @s9 A damaged fingerprint file is never replaced silently.
- @s10 The MCP tools do the same as the commands.

### 4. `usage-and-tests`: show who uses a function and what tests it
Gives the data for the "Used by" and "Tests" sections. The user sees it in feature 6.
- @s1 Text search adds the calls that the graph misses, without repeats.
- @s2 Tests, comments, definitions, similar names and untracked files are ignored.
- @s3 Authored tests and graph tests are joined without repeats.
- @s4 Without a graph, or for a language that the graph does not read, text search is used and a notice says so.
- @s5 When two functions share a name, the graph answer is for the one in the cited file.
- @s6 A symbol that does not exist gives a warning.

### 5. `source-links`: link to the code on the web
Gives safe links and the warnings about them. The user sees both in feature 6.
- @s1 The link comes from the `origin` remote, without credentials, for GitHub and GitLab.
- @s2 An unusable remote gives plain text.
- @s3 Uncommitted changes in a cited file give a warning.
- @s4 A commit that is on no remote branch gives a warning.

### 6. `site-build`: write the website
Gives `docs build`, its MCP tool, and the viewer from the prototype.
- @s1 The site is complete and needs no network.
- @s2 One problem stops the whole build.
- @s3 The same input gives the same bytes.
- @s4 Authored text and code cannot become page code.
- @s5 Files that the tool does not own are kept.
- @s6 A page that this tool did not create is not overwritten.
- @s7 An out-of-date step is built and marked.
- @s8 No password or local path is written.
- @s9 A repo with no written process still gets a home page.
- @s10 The MCP tool builds the same site.

## Context

**Complexity: complex.** The work touches the command line, the MCP server, the graph queries and a new package. Few existing lines change.

The code graph shows what depends on the code we reuse:

| Existing code | How we use it | Effect on others |
|---|---|---|
| `codegen.ContentLikelySecret` | Called directly. It is already exported. | 63 dependents, most of them only file imports. Not changed. |
| `codegen.IsTestFile` | Called directly. The new package adds the patterns it lacks (`.test.tsx`, `__tests__/`, `src/test/`). | Not changed, because the concept index uses it. |
| `repoRoot` in `cmd/tu-agent/paths.go` | Finds the repo. It returns `"."` when there is no git, so the new package asks git and gives the clear error. | Not changed. |
| `loadQueryGraph`, `refreshGraph` | Load the graph, and update it before a build. Both create an empty database if none exists, so we first check that the file exists. | `loadQueryGraph` has 46 dependents. Not changed. |
| `query.Graph.Callers`, `Find` | Find the callers. | Not changed. |
| `buildMCPServer`, `addTool` | Register four tools. `mcp --list` then shows them automatically. | 31 dependents. Existing tests check that the list matches. |
| `go:embed` in `internal/codegen/agentgen.go` | Same pattern for the viewer files. | Not changed. |

Existing tests already cover the detector, the graph queries and the MCP list. Nothing covers citations, fingerprints, web links or the site, so the new scenarios are there.

## Design

**Approach.** Go validates the source and writes `data.js`. A fixed viewer, embedded in the binary, draws it. The prototype proved this. One viewer update reaches every repo.

**Rejected:**
- Drawing diagrams as SVG in Go: the interactive panel is lost.
- A viewer that needs `tu-agent docs serve`: readers do not have tu-agent.
- YAML or markdown sources: validation is weaker.
- `resolveTargetChecked` to find a symbol: when names repeat, it takes the first match. We prefer the function in a file that the step cites.
- `query.Graph.Context` to find tests: it also returns tests of the callers, and it computes a score that we do not need.

### New package: `internal/docsite`
It cannot be called `docs`. The repo's `.gitignore` ignores every folder with that name, so git would silently leave the code out.

Exported API:

```go
func Check(ctx context.Context, root string) (*CheckReport, error)
func Build(ctx context.Context, root string, usage UsageSource) (*BuildReport, error)
func Status(ctx context.Context, root string) (*StatusReport, error)
func Accept(ctx context.Context, root, target string) (*AcceptReport, error)

type Problem struct { Location, Message string }

// UsageSource answers from the graph. nil means "no graph": text search only.
type UsageSource interface {
    Lookup(symbol string, citedFiles []string) (Usage, error)
}
type Usage struct { Found, LanguageRead bool; Callers, Tests []Ref }
type Ref struct { File, Name string; Line, EndLine int }
```

Each report has a `Format() string` method. The command and the MCP tool print the same text. An `error` means "could not run". Mistakes in the content are `Problem` values.

### Files added
- `internal/docsite/`, with tests beside each file:
  - `source.go`: JSON types and strict reading
  - `validate.go`: structure rules
  - `layout.go`: cells and arrows
  - `cite.go`: citations
  - `fingerprint.go`: fingerprints, status and accept
  - `usage.go`: text search, and joining it with the graph
  - `git.go`: git calls, links and warnings
  - `build.go`: writes the site
- `internal/docsite/site/`: `index.html` (template), `wiki.js`, `wiki.css`, `fonts.css`, `icons.json`, `fonts/`, `licenses/`.
- `cmd/tu-agent/docs.go`: the commands, and the adapter from the graph to `UsageSource`, with tests.
- `docs/repo-docs.md`: user guide. It needs `git add -f`, because `docs/` is ignored.

### Changes to existing code
- `internal/graph/query/query.go`: new exported method `Graph.TestedBy(id string) []graph.Node`. It returns the tests linked to one node. The graph has this data, but no method returns only that.
- `cmd/tu-agent/mcp.go`: four new tools, `docs_check`, `docs_build`, `docs_status` and `docs_accept`.
- `cmd/tu-agent/command_groups_test.go`: add the new command to the "graph" help group.
- `docs/README.md` and `docs/mcp-tools.md`: describe the command and the tools.

Nothing is moved.

### Source format
`docs/wiki/source/index.json`:

```json
{
  "title": "Orders", "description": "Takes and ships orders.", "language": "en",
  "actors": [{"id": "customer", "label": "Customer", "icon": "hand", "highlight": true}],
  "areas": [{"title": "Sales", "colour": "green", "processes": [
    {"id": "checkout", "title": "Checkout", "description": "From cart to payment", "icon": "workflow"}]}],
  "path": {"title": "How an order is made", "items": [
    {"label": "Pay", "icon": "check", "colour": "blue", "actor": "customer", "link": "checkout/checkout/pay"}]},
  "notes": [{"title": "...", "text": "...", "link": "checkout/checkout/pay"}],
  "rules": {"title": "...", "description": "...", "icon": "scale", "groups": [
    {"title": "...", "description": "...", "colour": "red", "icon": "shield-check",
     "items": [{"text": "...", "link": "checkout/checkout/pay"}]}]}
}
```

`docs/wiki/source/checkout.json`:

```json
{
  "root": {
    "title": "Checkout", "intro": "...", "colour": "green", "icon": "workflow",
    "steps": [{
      "id": "pay", "row": 0, "column": 0, "kind": "action", "actor": "customer",
      "icon": "check", "title": "Pay", "summary": "...", "inner": "refund",
      "rule": "...", "warning": "...", "note": "...",
      "examples": [{"situation": "...", "result": "...", "tone": "good"}],
      "symbol": "Service.Pay",
      "citations": [{"file": "orders/pay.go", "find": "func (s *Service) Pay(", "lines": 8}],
      "tests": [{"file": "orders/pay_test.go", "name": "TestPayTwice", "title": "Refuses a second payment"}]
    }],
    "arrows": [{"from": "pay", "to": "done", "route": "down", "lane": 1, "label": "paid"}]
  },
  "inner": {"refund": {"title": "..."}}
}
```

Allowed values:
- `kind`: `action`, `decision`, `stop`, `end`.
- `tone`: `good`, `bad`, or absent for neutral.
- `colour`: `blue`, `amber`, `red`, `green`, `orange`, `teal`, `violet`. In the prototype these are `p`, `d`, `s`, `rec`, `com`, `exp`, `cue`.
- `icon`: the names in `icons.json`. The user guide lists them.
- `route`: see the table.
- `lane`: 1 (default) or 2. Only for `left` and `right`: it moves the arrow to a second line so that two arrows do not overlap.

| Route (prototype letter) | Path | Cells that must be empty |
|---|---|---|
| `down` (v) | Same column, to a lower row | The rows between, in that column |
| `across` (h) | Same row, column 0 to column 1 | None |
| `left` (L) | Leaves and arrives by the left side | Column 0, in the row of each end that is in column 1 |
| `right` (R) | Leaves and arrives by the right side | Column 1, in the row of each end that is in column 0 |
| `elbow` (U) | From column 1, up or down, then into the right side of a step in column 0 | Column 1, from the next row to the target row, target row included |

An impossible arrow, such as `across` between different rows, is also a problem.

### Choices the spec left open
**Source**
- The root diagram has the same id as its process. A full step path is `checkout/checkout/pay`.
- Ids use only lowercase letters, digits and `-`. This also makes them safe in links. `index` and `fingerprints` cannot be process ids.
- Each inner diagram must be reachable from the root. Its parent is the first step that opens it, starting from the root. This prevents endless loops in the menu.
- A process file that is not in `index.json` is a problem. Otherwise a misspelled file name would look like "not written yet".
- `language` sets only the page's language tag. The interface stays in English.

**Citations and fingerprints**
- `find` is one line of text. We count lines that contain it. Two matches on the same line count as one.
- A test is found by `func Name(` in Go and `def Name(` in Python. In other languages the full name must appear as a separate word.
- Symbolic links are rejected, because a tracked link could point to an ignored file.
- A fingerprint is stored by step and by position in the citation list. If a citation is edited or reordered, the step is out of date until someone accepts it.
- `accept` also removes entries that no longer exist in the named process.
- `status` ends with exit code 0 even when steps are out of date.

**Usage**
- A language is "not read" when the graph has no file with the extension of the cited file. `Usage` gets a field for this, so it is not confused with a misspelled symbol.
- `build` updates the graph first, but only if a graph already exists. `check`, `status` and `accept` do not open the graph.
- The search looks for `name(`. It does not see a function passed as a value. So the page says "no use was found", not "not used".
- For Go, a text match shows the function or variable around it. For other languages it shows the file and line.

**Site**
- Links are made only when the host is a full domain name with `github` or `gitlab` as one of its parts. Others get plain text.
- A repo with no commits gives a clear error on `build`.
- `icons.js` is generated from `icons.json`, so the check and the site use the same list.
- `data.js` uses Go's JSON escaping, which writes `<` as `\u003c`. The page also has a content policy (browser rules about what may run). It blocks inline scripts and network requests.
- The limit of 12 processes in the menu counts only written processes.
- The prototype's footer says that Claude wrote the text and the owner did not review it. The new footer shows only the commit and the number of out-of-date steps.
- The viewer code becomes readable instead of compressed. Its Spanish comments and the folder name `fuentes` become English.

## Test and verification plan
- Each scenario gets a Go test. The tests create small temporary git repos with fictional code.
- The symbolic link case is skipped on Windows when the system does not allow links.
- While working, run only the tests of the changed packages. At the end, run the full suite once, then `go vet` and `golangci-lint`, all with the `sqlite_fts5` tag. CI (the automatic checks on GitHub) also runs the tests on Windows, Linux and macOS.
- The conductor (the main Claude session) opens the page from disk in Chrome and Firefox and checks:
  - light and dark mode, search, keyboard, step panel, rules page and "not written yet" page;
  - the menu with 12 and with 13 processes;
  - that there are no network requests, and that the content policy does not block our own files;
  - that a source with HTML in **every** text field runs no script. The prototype does not escape several fields (process titles, notes, rules, file names), so this check is required;
  - that an address with an unknown process, including `#/p/constructor`, shows the home page;
  - that a step without tests says "no direct test was found".

## Risks
- **Script injection in the viewer.** Go tests cannot run the viewer. Safety depends on escaping every field, on the content policy, and on the browser check above.
- **The content policy may behave differently for pages opened from disk.** Test this at the start of feature 6. If a browser blocks our own files, relax only that rule, and keep inline scripts forbidden.
- **Changes that no step cites are not noticed.** The user guide must say this clearly.
- **A first fingerprint is not a review.** It only records the code as it was at the first build. The guide must say this too.
- **The site refers to the commit before the one that adds it.** This is normal: the site is built first and committed after.
- **The result depends on the graph.** Two people with the same commit can get different "Used by" lists if one has no graph. The command says when it uses text search only.
- **This repo ignores `docs/`.** In part 3, the site and its source will need `git add -f` or a change in `.gitignore`. Part 1 does not change `.gitignore`.

## Sign-off

Approved by Carlos on 2026-12-30T07:25:08Z after 1 design round(s).