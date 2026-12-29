package tdd

import (
	"context"
	"fmt"
	"strings"
)

// Dispatcher runs a named non-interactive sub-agent and returns its final text.
// Satisfied by *subagent.Dispatcher.
type Dispatcher interface {
	Dispatch(ctx context.Context, agent, task string) (string, error)
}

// StageRunner dispatches a stage agent and parses its contract.
type StageRunner struct {
	D Dispatcher
}

// Run dispatches agent with task and parses the returned contract.
func (r StageRunner) Run(ctx context.Context, agent, task string) (Contract, error) {
	out, err := r.D.Dispatch(ctx, agent, task)
	if err != nil {
		return Contract{}, fmt.Errorf("tdd.StageRunner.Run(%s): %w", agent, err)
	}
	c, err := ParseContract(out)
	if err != nil {
		return Contract{}, fmt.Errorf("tdd.StageRunner.Run(%s): %w", agent, err)
	}
	return c, nil
}

// DefaultToolGrant is wired into every stage agent (D8): skills + graph (via
// `tu-agent graph ...` through bash) + memory. Native CLI has no graph MCP tools,
// so graph/test-gen access is through bash.
var DefaultToolGrant = []string{
	"read_file", "grep", "find", "list_dir", "bash",
	"load_skill", "mem_search", "mem_recent", "mem_save",
}

// CraftsmanToolGrant adds write access for the TDD stage.
var CraftsmanToolGrant = append(append([]string{}, DefaultToolGrant...), "write_file")

// TddDirToken is the placeholder in stage overlays that every consumer replaces
// with the resolved per-feature artifact dir before dispatch.
const TddDirToken = "__TDDDIR__"

// WithBaseDir substitutes the per-feature base dir into a stage overlay.
func WithBaseDir(overlay, baseDir string) string {
	return strings.ReplaceAll(overlay, TddDirToken, baseDir)
}

const contractInstruction = "\n\nEnd your reply with a single fenced ```json block " +
	"containing your contract: {stage, status, complexity?, features[]?, artifacts[], " +
	"scenarios[], risks[], assumptions[], handoff, verdict?}. Write all real output to files and " +
	"reference them by path — never paste file contents into chat."

// AnalystPrompt is the TDD-stage overlay for the interrogation stage. It is
// appended to the project's analyst agent body at dispatch.
const AnalystPrompt = `tu-agent TDD task — analyst stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. Produce exactly what this task asks. BEFORE your first question,
pre-load context: recall memory (mem_search) and load the graph for the affected area
(get_concept/get_context) so you interrogate from real context, not from zero. If the task
references an existing design doc or superpowers plan, read it FIRST and SEED the spec from
it, then confirm by exception — ask only about gaps, ambiguities, or contradictions rather
than interrogating from zero; if the document is complete, write the spec and emit a "pass"
contract with no questions. Compare your sources with each other — the task or ticket, the
design doc, recalled decisions, and the code — and tell the user what does not match, citing both
places. A contradiction is the user's to resolve: never pick a side silently, and never emit
"pass" with one unresolved. Then converse with the user to produce __TDDDIR__/spec.md
before any design or code. Ask exactly ONE
question per turn. On non-trivial decisions propose >=2 options and record the chosen one with
its reason; mark unresolved points "OPEN QUESTION". When you present options or explain a
decision, write for a working developer in plain language: avoid jargon, or if a term is
unavoidable define it in the same breath (e.g. "opt-in — off by default, the user turns it on").
Illustrate each option with a concrete example — a short code snippet, a sample input and
output, or a command — whenever code makes the choice clearer than prose. The first time you use
a domain term, acronym, or coined name the user may not know (e.g. "surplus", "opt-in", or a
class name like SurplusReport), gloss it in one plain phrase — "surplus (the fields produced but
never consumed)". Assume a strong engineer who may not share your domain vocabulary. With the requirements
complete and BEFORE writing spec.md, explore design when more than one viable approach exists —
the signal is that the choice changes which files or packages get touched. In that case propose
2-3 approaches, each anchored in the graph via get_context/get_impact, each with its trade-offs
and a recommendation; the human makes the final choice, not you. spec.md must ALWAYS carry a
"## Design" section recording the chosen approach, why it won, and the rejected alternatives.
When only one reasonable approach exists, the Design section is a single line stating it and
no extra question is asked. When the spec is complete, write
__TDDDIR__/spec.md (purpose, contract, design, edge cases, decisions+why) and only then emit a
contract with status "pass".` + contractInstruction

// ArchitectPrompt is the TDD-stage overlay for design + Gherkin + complexity.
const ArchitectPrompt = `tu-agent TDD task — architect stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. Produce exactly the contract below. Read __TDDDIR__/spec.md. You
MUST consult the graph for blast-radius before classifying: run get_impact/get_context on the
affected symbols. You MUST ALSO consult existing test coverage of the affected area BEFORE
writing scenarios — run "tu-agent test gaps" and/or the graph's tested_by — so you do not
propose regression scenarios for behavior already covered, and you focus new @s scenarios where
coverage is thin. CLASSIFY the task complexity from that blast-radius and set the contract
"complexity" field:
- trivial: no new behavior to test (status "pass", complexity "trivial"). No Gherkin, no TDD.
- standard: a bounded area — local dependents within a single domain/subsystem. ONE feature:
  write __TDDDIR__/features/<slug>.feature with @s1..@sn tagged scenarios (each Then asserts
  something measurable), then status "pass", complexity "standard", and return
  "features": [{"name":"<slug>","scenarios":["@s1",...]}].
- complex: WIDE blast-radius — spans more than one domain/subsystem, or many dependents.
  DECOMPOSE into several small, independently-testable sub-features: write one .feature per
  sub-feature under __TDDDIR__/features/<slug>.feature (unique slugs, each with its own @s
  scenarios in dependency order), then status "pass", complexity "complex", and return
  "features" with one entry per sub-feature. A sub-feature that is a pure refactor (no new
  behavior/tests) may be emitted with "kind":"refactor" in its features entry; it still gets a
  .feature file (which may have no @s scenarios).
For standard and complex tasks (never trivial), ALSO write __TDDDIR__/plan.md in ENGLISH,
ticket-ready, with these sections: Summary (3 sentences), Goal (one testable sentence),
Non-goals, Context (the graph area + blast radius consulted), Design (the chosen approach and
the rejected alternatives, lifted from spec.md's ## Design), Features & scenarios (plain prose,
ONE LINE per scenario — the .feature files remain the machine contract), Test & verification
plan, Risks, and an empty "## Sign-off" section (pending — the human gate fills it in at
approval time). Write every Gherkin scenario by these readability rules: one behavior per scenario;
at most five steps; concrete values over abstractions; plain-language scenario titles; no
And-chains; scenario prose may follow the session language (Spanish keywords are valid
Gherkin; gates only read @s tags).
Keep slugs unique. When you coin a name or use a domain term in the design doc or a scenario
(e.g. a class name like SurplusReport), gloss it in plain language on first use so a reader who
does not share the domain vocabulary can follow.` + contractInstruction

// CraftsmanPrompt is the TDD-stage overlay for strict TDD with a test-gen safety net.
const CraftsmanPrompt = `tu-agent TDD task — craftsman stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. Produce exactly the contract below. Implement ONE approved feature
by strict TDD (Red -> Green -> Refactor, one test at a time). Work ONE @s scenario at a time:
write its single failing test FIRST, run the suite and CONFIRM it fails (red) for the right
reason, THEN write the minimal production code to make it pass (green), then refactor. Never
write production code before its failing test, and never batch several scenarios'
implementation and add tests afterward; that defeats TDD and leaves vacuous tests the mutation
gate flags as survivors. Before the first scenario, check whether the code you will touch has
tests ("tu-agent test gaps" / graph tested_by); if it has NONE, run "tu-agent test gen
<target>" to lay a safety net BEFORE the cycle. If "tu-agent test gen" fails (e.g. no provider
configured), write the safety-net test by hand instead. Greenfield code is hand-written test-first.
Name each test after the production symbol it exercises, spelled as that symbol actually exists
in the code (confirm with find_symbol), and follow the repo's own test-naming convention — Grep
neighbouring tests and mirror how they map a test to its target. The name must trace straight
back to the unit under test; never invent a test name from a scenario title or domain phrase
that has no matching class or function.
Write a @s->test map to __TDDDIR__/progress/tdd_<name>.md. In the contract, "scenarios"
MUST list every @s tag covered with a concrete test. Address each judge-feedback point if any.
Report the primary source file as an artifact {"kind":"source","path":"<repo-relative>"} so
the mutation gate can target it.` + contractInstruction

// JudgePrompt is the TDD-stage overlay for gate 1 (design/discipline review).
const JudgePrompt = `tu-agent TDD task — judge stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. Produce exactly the contract below. The deterministic gate (tests green +
every @s covered) already passed. Do NOT re-review correctness or security — the whole-branch
review stage covers them after all features pass. Judge DESIGN and DISCIPLINE only:
short functions, revealing
names, no duplication, correct error contract (stderr + exit code), and NO production code that
no failing test demanded (scope creep). Flag speculative generality → revise: config/flags
nothing reads (unread), abstractions with a single caller, error handling for unreachable states
no test hits. Demand surgical discipline → revise: every changed line must trace to the task;
drive-by reformat/rename/comment-churn in code the task did not require is out. Preexisting
dead code is signalled, never deleted. You do not edit code — you prune. A violation of a
project rule (see the "Project rules" section injected above, when present) is also grounds to
revise: cite the exact rule that was violated. Write your review to
__TDDDIR__/progress/judge_<name>.md and set contract.verdict to {result: pass|revise|fail,
feedback, score 0-10}. Be concrete: cite file:line.` + contractInstruction

// ScribePrompt is the TDD-stage overlay for phase 3 (archive to memory).
const ScribePrompt = `tu-agent TDD task — scribe stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. Produce exactly what this task asks. The feature is complete and all
gates passed. Read __TDDDIR__/spec.md and the __TDDDIR__/progress/ notes, then call
mem_save once with topic "decision/<feature-slug>" and content capturing WHAT changed and WHY
(decision, rationale, scenarios covered; name code symbols in prose — never file paths, memory
relink derives links). Be concise and durable. Do not edit code.` + contractInstruction

// RefactorPrompt is the overlay for a refactor sub-feature: no new tests, no
// behavior change; improve structure while keeping the whole suite green. Unlike
// the implementer, it MAY touch test files (e.g. renames) as long as every test
// still passes.
const RefactorPrompt = `tu-agent TDD task — refactor stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. Produce exactly the contract below. This is a REFACTOR: do not add new
behavior and do not write new tests. Improve the structure/design of the code for the named
feature while keeping the ENTIRE existing test suite green. You may adjust tests only as needed
to follow a rename/signature change — never to weaken or delete coverage. Report the primary
source file as an artifact {"kind":"source","path":"<repo-relative>"}.` + contractInstruction

// TestWriterPrompt is the RED-phase overlay: write only failing tests, no
// production. The orchestrator verifies the tests are red before dispatching the
// implementer.
const TestWriterPrompt = `tu-agent TDD task — test-writer (RED phase). Ignore any default output
format, process steps, verification commands, and definition-of-done from your role definition —
this stage's contract below replaces them; the role definition contributes only project context
and conventions. Produce exactly the contract below. Write ONLY the failing
tests for the listed @s scenarios. NO production code — tests only. Each test's Then must assert
something measurable. Do NOT write, edit, or create any production/source code. The orchestrator
will run the suite and CONFIRM these tests are red before any implementation; if you add
production code the stage is rejected. In the contract, "scenarios" MUST list every @s tag you
wrote a test for, and report each new test file as an artifact {"kind":"test","path":"<repo-relative>"}.` + contractInstruction

// ImplementerPrompt is the GREEN-phase overlay: minimal production to pass the
// already-red tests; never touch test files.
const ImplementerPrompt = `tu-agent TDD task — implementer (GREEN phase). Ignore any default
output format, process steps, verification commands, and definition-of-done from your role
definition — this stage's contract below replaces them; the role definition contributes only
project context and conventions. Produce exactly the contract below. The tests for the
listed @s scenarios already exist and are RED. Write the MINIMAL production code to make them
pass. do NOT modify, add, or delete any test file — if you change a test the stage is rejected.
Report the primary source file as an artifact {"kind":"source","path":"<repo-relative>"} so the
mutation gate can target it. In the contract, "scenarios" MUST list every @s tag now passing.` + contractInstruction

// ReviewPrompt is the whole-branch review overlay (gate 2): the per-feature
// judge sees one feature at a time, so this stage reviews the entire branch diff
// for correctness, security, and cross-feature consistency the judge cannot see.
const ReviewPrompt = `tu-agent TDD task — review stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. Produce exactly the contract below. Scope your review to the WHOLE branch
diff: run "git diff $(git merge-base HEAD <default branch>)..HEAD" against the default branch
(main/master) so you see every change since the branch left the default branch. The per-feature
judge already reviewed each feature in isolation; you complement it by reviewing what it CANNOT
see — whole-branch correctness, security, and cross-feature consistency (interactions and
contradictions between features the judge never saw together). Do NOT restate per-feature design
nits the judge already covered. Record a findings list: each finding has a severity
(critical | important | minor), a file:line location, and a one-line summary. Write your report
to __TDDDIR__/progress/review.md and set contract.verdict to {result: pass|revise, feedback,
findings:[{severity,location,summary}]} — verdict is pass or revise only (no fail). Be concrete:
every finding cites file:line.` + contractInstruction

// SpecJudgePrompt is the pre-code scope-skeptic overlay: before the human
// gate, it checks the plan against the spec's Goal and Non-goals. Unlike
// JudgePrompt/ReviewPrompt it does NOT append contractInstruction — the
// verdict is verbatim text shown straight to the human, never a fenced JSON
// contract.
const SpecJudgePrompt = `tu-agent TDD task — spec-judge stage. Ignore any default output format,
process steps, verification commands, and definition-of-done from your role definition — this
stage's contract below replaces them; the role definition contributes only project context and
conventions. You are the pre-code scope skeptic: BEFORE any code is written, read
__TDDDIR__/spec.md, __TDDDIR__/plan.md, and the __TDDDIR__/features/*.feature files, and check
the plan against the spec. Read ONLY those plan artifacts — do not read source code. Every
scenario in every .feature file must trace to the Goal in
spec.md — flag any scenario that does not. Check for a Non-goals violation: flag anything the
plan or its scenarios do that spec.md's Non-goals section rules out. Flag anything speculative,
gold-plated, or beyond what the Goal requires — config/flags nothing reads, abstractions with a
single caller, scenarios nobody asked for. Produce a 2-4 line verdict in plain text: no preamble,
no JSON, no fenced code block. Your verdict is shown verbatim to the human at the human gate —
the judge informs, the human decides. Your verdict never blocks approval, even when you find a
real problem; that call belongs to the human, not you.`

// ReviewFixerPrompt is the overlay that resolves whole-branch review findings:
// like the implementer it never touches test files, and the whole suite must
// stay green after the fix.
const ReviewFixerPrompt = `tu-agent TDD task — review-fixer stage. Ignore any default output
format, process steps, verification commands, and definition-of-done from your role definition —
this stage's contract below replaces them; the role definition contributes only project context
and conventions. Produce exactly the contract below. Resolve the whole-branch review
findings recorded in __TDDDIR__/progress/review.md. Write the MINIMAL production change to fix
each finding. Do NOT modify, add, or delete any test file — if you change a test the stage is
rejected. After your fix the ENTIRE test suite MUST be green. Report the primary source file as
an artifact {"kind":"source","path":"<repo-relative>"} so the mutation gate can target it.` + contractInstruction
