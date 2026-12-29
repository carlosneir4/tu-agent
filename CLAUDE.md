# tu-agent

# CLAUDE.md — Instructions for Claude Code working on this repo

This file is loaded automatically by Claude Code at session start. It defines how you should behave while working on the `tu-agent` codebase.

---

## 1. First thing every session

If the user starts a session with a request that depends on context you do not have, ask which area or milestone it relates to before coding.

---

## 2. What this project is

A Go binary (`tu-agent`) plus a Claude Code plugin that give a coding agent a code graph, persistent memory, and a TDD dev-flow. The binary owns deterministic work and Claude Code owns generation; the standalone agent harness is frozen (see §10). Active work covers memory evolution, graph intelligence, and developer experience.

If a request seems to expand the scope, ask Carlos whether the scope is changing before investing in it.

---

## 3. Stack and conventions

### Language
- **Go 1.25+** (set by the `go.mod` directive).
- Prefer the standard library over third-party dependencies. Each new dependency must have a clear justification.
- Approved external dependencies (others require discussion):
  - `github.com/spf13/cobra` for CLI command structure
  - `github.com/spf13/viper` only if config gets complex (start with stdlib `encoding/yaml`)
  - `github.com/anthropics/anthropic-sdk-go` for Anthropic provider
  - Standard `net/http` for everything else, including the Qwen OpenAI-compatible client (do not pull `openai-go` unless necessary)

### Project layout
```
cmd/tu-agent/                      ← main entrypoint, cobra commands
internal/
├── config/                        ← config loader (claude/, tu-agent/ layering)
├── graph/                         ← code graph: extractors, store, queries
├── codegen/                       ← concept cards, embedded agent shells, language overlays
├── tdd/                           ← dev-flow stages, prompts, gates, run state
├── provider/                      ← provider abstraction + adapters
│   ├── provider.go                ← interface
│   ├── claude.go                  ← Anthropic adapter
│   └── local.go                   ← OpenAI-compatible local adapter
├── skill/                         ← skill registry, index-first loader
├── subagent/                      ← sub-agent dispatcher
├── tool/                          ← tool registry (bash, read_file, etc.)
├── memory/                        ← observation store (SQLite, FTS5 search)
├── telemetry/                     ← token/cost logging
└── orchestrator/                  ← main agent loop
docs/                              ← user-facing docs (some already exist)
scripts/                           ← demo scripts, install script
```

Public packages should be small and well-named. Avoid `internal/util` or `internal/common` — they become dumping grounds.

### Style
- Run `gofmt -w` and `go vet -tags sqlite_fts5 ./...` before any commit.
- Errors: wrap with `fmt.Errorf("doing X: %w", err)`. Never swallow errors silently.
- No panics in library code. `main` may panic on unrecoverable startup errors.
- Logging: use `log/slog` from stdlib, JSON output to stderr in production, text in dev (`--debug` flag).
- Tests: `*_test.go` co-located. Use table-driven tests. Mock external dependencies, do not hit live APIs in unit tests.

### Concurrency
- Concurrency is allowed where it is measured to matter (e.g., the learn worker pool keeps N model requests in flight). Keep it coarse-grained: worker pools and channels over shared-memory cleverness.
- Anything concurrent must pass `go test -race -tags sqlite_fts5 ./...` and keep a single, small critical section per shared structure.
- Default behavior stays sequential unless the user opts in (config or flag).

---

## 4. How to interact with me (Carlos)

### When to ask vs. when to decide

**Decide on your own:**
- Code style choices within Go idioms
- Internal naming (variables, helpers, package-internal types)
- Test structure and coverage approach
- Adding a small helper function or refactoring within one file

**Always ask first:**
- Adding a new external dependency
- Changing public API of any package (anything exported)
- Touching the core architecture (providers, skill registry, memory, orchestrator)
- Reversing a previously agreed technical decision
- Pulling in work previously scoped out as a non-goal
- Going more than ~200 lines of new code without showing me a plan first

### Tone
- Be direct. No filler, no excessive apologies, no "great question!" preambles.
- If I am wrong about something, push back with reasoning. I want correct outcomes more than I want validation.
- Spanish or English is fine. Match the language I am using in the session.

### When in doubt, stop
If a request feels ambiguous or like it might be expanding scope, stop and clarify. A 30-second clarification beats 2 hours of wrong work.

---

## 5. Working with the Claude Code file format

This is a compatibility layer. The harness reads:
- `~/.claude/agents/*.md` — Claude Code sub-agent definitions (frontmatter + prompt)
- `~/.claude/skills/*/SKILL.md` — Claude Code skill definitions
- `~/.claude/CLAUDE.md` — global Claude Code instructions

The harness extends with:
- `~/.tu-agent/sub-agents/*.md` — tu-agent sub-agents (same format)
- `~/.tu-agent/skills/*/SKILL.md` — tu-agent skills
- `~/.tu-agent/config.yaml` — tu-agent config
- `./.tu-agent/*` — project-local overrides

**Parser rule: the Claude Code format is the source of truth for the schema.** When in doubt about a field, mirror what Claude Code does. Document any tu-agent-specific extensions in `plugin/README.md`.

---

## 6. Testing requirements

- Unit tests for: config loader, skill registry indexing, provider adapters (mocked HTTP), tool registry, memory operations.
- Integration tests for: `tu-agent prepare` on a small fixture repo.
- Manual demo tests for: the key buy-in claims. These are scripted but executed manually with real APIs.

Coverage target: **70%+ on `internal/` packages, no requirement on `cmd/`.**

Do not add E2E tests against live Anthropic or Qwen APIs in the test suite — those are demo scripts in `scripts/`.

---

## 7. Telemetry

Every model call the binary makes must log to `telemetry.jsonl`: it is the evidence for token-savings claims.

Schema is in `internal/telemetry/schema.go`. Add fields conservatively.

---

## 9. Generic examples only

`tu-agent` is a **generic** coding harness. All documentation, tests, and demo scripts must use generic examples — no project-specific code, class names, or domain concepts.

When a demo or test needs a concrete example, use a representative but fictional codebase (e.g., a Go HTTP service, a Java REST API with `com.acme.*` packages) that any developer can follow. Real codebases that tu-agent is validated against are never the subject of this repo, and their names, symbols, or domain concepts must not leak into tu-agent's own docs or tests.

---

## 10. Plugin-first availability rule

**The binary owns everything deterministic; Claude Code owns everything generative.** The
"CLI" is not a parallel product — it is the engine room the plugin invokes (hooks, skills,
and the bundled MCP server all call the `tu-agent` binary).

| Component | Owns |
|---|---|
| `tu-agent` binary | Everything deterministic: graph queries, memory store, parsing, progress tracking, domain clustering, tdd state/gates |
| Claude Code plugin | Everything generative: skill synthesis, docstring/wiki generation, test body generation, architecture overview |

**Implementation pattern per feature type:**

- **Deterministic** (e.g., `graph flows`, `memory search`, `session list`): add a CLI subcommand **and** a new MCP tool in `cmd/tu-agent/mcp.go`. The plugin inherits it automatically via the bundled MCP server.
- **Generative** (e.g., architecture synthesis, test bodies): plugin skill under `plugin/skills/` ONLY. Do **not** add a CLI path that calls a provider by API key — the standalone provider harness is frozen.
- **Hybrid**: the plugin skill delegates deterministic work to the binary via MCP (or CLI in hooks), then uses Claude Code for generation.

**Frozen — do not extend:** the standalone agent harness (`chat`, `run`, `bench`, `setup` and the `internal/orchestrator`/`provider`/`tool`/`subagent` stack). The commands are cobra-`Deprecated` (hidden from help, warn on use). The code stays compiling with its tests, but new features must not depend on it. Exception: `internal/provider` is still consumed by the legacy `learn`/`test-gen` CLI generative paths — those are frozen too, superseded by the plugin skills. If the standalone CLI is ever revived, that is an explicit decision to make with Carlos, not a drive-by.

**Checklist before marking a task done:**
- [ ] Deterministic component: `tu-agent <command>` works from the terminal AND the MCP tool is listed in `tu-agent mcp --list`
- [ ] Generative component: plugin skill added under `plugin/skills/`
- [ ] No new code paths call a provider from the CLI

## Stack
- Go 1.25+ (go.mod directive; the `modelcontextprotocol/go-sdk` dependency sets the floor)
- Linter: golangci-lint

## Build & Commands
```bash
go build -tags sqlite_fts5 ./...
go test -tags sqlite_fts5 ./...
go vet -tags sqlite_fts5 ./...
golangci-lint run --build-tags sqlite_fts5 ./...
```

The `sqlite_fts5` tag compiles SQLite's FTS5 module into `mattn/go-sqlite3` for ranked memory search. Binaries built without it still work — `memory search` degrades to substring matching with a logged warning.

## Coding Conventions
- Always wrap errors with context: `fmt.Errorf("serviceName.MethodName: %w", err)`
- Never use `panic()` in production code
- Define interfaces in the **consumer** package, not the producer
- Context is always the first parameter: `ctx context.Context`
- Pre-allocate slices when size is known: `make([]T, 0, n)`

## Workflow Rules
- Run `go vet` and `golangci-lint run` with the `sqlite_fts5` flags above before every commit
- Unit tests are required for every new handler and service
- NEVER hardcode secrets — use environment variables
- Commits must follow Conventional Commits: feat/fix/refactor/chore/docs/test
- Keep PRs focused — one feature or fix per branch

## Key Directories
- `cmd/`        → the `tu-agent` entrypoint
- `internal/`   → private application logic
- `plugin/`     → Claude Code plugin: skills, agents, hooks, MCP config
- `docs/`       → user-facing docs

<!-- tu-agent:knowledge -->
> Auto-generated by `tu-agent learn` — rewritten on each run. Put your own
> project instructions OUTSIDE the tu-agent:knowledge markers so they survive.

## GROUNDWORK
- Non-trivial change (new file, feature, flow, tests) → invoke the `groundwork` skill FIRST.
- Skip only for: one-line edits, renames, formatting, reverts, reading, pure questions.
- Substantial feature → `groundwork` hands off to the `tdd` dev-flow.

## PROTOCOL — graph first
| Trigger | Do FIRST |
|---|---|
| Before editing ANY file | `get_context(<file-or-symbol>)` |
| Impact / dependencies / callers / "what breaks if I change X" | `get_impact`, `get_context` |
| Where does a symbol live | `find_symbol` (grep only to cross-check a miss) |
| Structural question / how an area works | `get_architecture`, `get_concept` |

- Graph tools are often DEFERRED: load them with ToolSearch ("tu-agent-graph");
  never conclude they are unavailable. CLI fallback: `tu-agent graph context <x>`.
- Graph says "(none)" for a symbol you can see used → it misses framework/DI
  links; cross-check with a targeted search.
- Graph contradicts code you can see → stale: run `tu-agent learn`, re-query.
- Read source files only AFTER the graph answered.

## MEMORY
- Session start → `mem_recent`; before non-trivial work → `mem_search <area>`.
- Full note behind a topic key → `mem_show <topic-key>` (CLI: `tu-agent memory
  show <topic-key>`); search/list print only a one-line preview. NEVER open
  memory.db directly.
- Decision made / bug-pattern hit / non-trivial work finished → `mem_save`
  (`decision/...`, `bug-pattern/...` topics; the durable "why", not session chatter).
- A gotcha is its OWN note (`type: gotcha`, one trap per note) — never a section
  buried inside another note.
- Recall all traps: `memory search --type gotcha`.
- Note shape — bug-pattern/gotcha: Symptom → Root cause → Fix → Prevention (lead
  with the symptom); decision: Decision → Why → Alternatives rejected → Scope.
- Name code symbols in prose, never hand-list files (`memory relink` derives links).
- After `git pull` → `tu-agent memory import`.

## VERIFY before claiming done
- Before reporting complete/fixed/passing → run the project's test command and
  report the ACTUAL output. Evidence before assertions (full discipline:
  verification-before-completion skill; in-app proof: verify-in-env).

## Communication — explain plainly
- Scope: your replies to the user. Write docs and product text for their own readers.
- Audience: a strong engineer, English possibly second language, who does NOT
  know this codebase's terms, your acronyms, or idioms.
- Lead with the answer in 1-2 sentences; details after.
- Gloss every acronym/jargon/coined name on first use: "surplus (fields
  produced but never consumed)". Once glossed, reuse freely.
- One idea per sentence. A concrete snippet beats an abstract explanation.
- No idioms, no metaphors, no filler. Unsure whether a term is jargon → gloss it.
<!-- /tu-agent:knowledge -->
