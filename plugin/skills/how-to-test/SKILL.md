---
name: how-to-test
description: Use when a ticket or feature is ready for QA and needs a handoff document — a "how to test" with the exact scenarios to check, written so any QA tester can execute them without reading code. Produces a paste-into-the-ticket table of cases and observable expected results, grounded in the diff, spec, and verification evidence. Keywords - how to test, QA notes, QA scenarios, test notes, handoff to QA, manual testing, UAT, acceptance, ticket, tu-agent.
---

# tu-agent how-to-test

Turn a finished change into a QA handoff document: a table of concrete cases
with observable expected results, written for a tester who has never seen the
code. The deliverable is a single self-contained document meant to be pasted
into the ticket.

## The iron law

**Every row must be executable and judgeable by a QA tester with no access to
the code and no developer beside them.** If a row needs a class name, a code
concept, or a "just ask the dev" to be understood, it is not done — rewrite it
in terms of what the tester does and what the tester sees.

## 1. Scope — the only questions for the human

Ask only what the repo cannot answer, in one round:

- Ticket ID (used in the title and the file name).
- What shipped — branch or diff range, if not obvious from the current branch.
- Which user-facing surfaces QA should cover (pages, endpoints, screens,
  commands) — propose a list derived from the diff and let the human trim it.

## 2. Anchor — derive the cases from evidence, not memory of the session

Gather silently before writing anything:

- **Diff vs merge-base** — every behavior change that is user-visible.
- **Spec / scenarios** — if a tdd run exists (`.tu-agent/tdd/<feature>/`),
  its Gherkin scenarios are the primary source of cases; each scenario that
  describes user-visible behavior becomes a row.
- **Blast radius** — `get_impact` / `get_context` on the changed entry points:
  surfaces reached by the change that the diff alone does not show.
- **Prior decisions and traps** — `mem_search <feature area>`: intentional
  behavior changes ("field X was removed on purpose") are exactly what QA
  will otherwise report as bugs.
- **Verification evidence** — if the change was verified in a running
  environment (verify-in-env notes, captured responses, before/after
  comparisons), reuse those observations as expected results. A row backed by
  an observed run is fact; a row derived only from the diff is a prediction —
  mark unverified rows.

## 3. The QA recipe — discover once, persist

`mem_search("qa-recipe")`. If a note exists, follow it. If not, work out from
the repo and the human — then save it (`mem_save`, type `testing`, topic
`testing/qa-recipe`):

- How a tester enables/disables the change (feature flag and its exact UI
  path, config toggle, header, environment) and how to capture the result
  (URL patterns, tools, accounts).
- Which environments QA uses and any data constraints (what exists locally
  vs. only in staging).
- Where handoff documents go for this team (ticket paste, shared folder).

One recipe per repo; update it on drift instead of stacking new notes.

## 4. Write the document — pointed, no prose

Structure, in order:

1. **Title**: `<TICKET> · <feature> — QA scenarios`.
2. **How to test** — one short block: the exact setup steps (from the
   recipe), the global pass rule stated once ("the response with the flag ON
   must never contain a field the OFF response lacks; shared fields must have
   equal values"), and what to always ignore (timestamps, request-scoped IDs).
3. **The case table** — `Case | Expected result`, grouped into sections by
   surface (page, list/feed, embedded, API…). Include, when they exist:
   negative/edge cases, one regression row per adjacent surface that must NOT
   change, and rows from spec scenarios not yet verified in an environment.
4. **Expected differences — do not report as bugs** — its own section. Every
   intentional removal or change QA could mistake for a defect, each with a
   one-line reason in user terms ("no app or page uses this field").
5. **Coverage gaps** — rows that cannot be exercised with available data,
   each naming where to cover them ("no local record has a video slide —
   cover in staging").

Style rules for every row:

- Case = what the tester does; Expected = what the tester observes. Both
  concrete: real URLs, UI paths ("Admin → Settings → Feature Flags"), field
  names as they appear in the output — never internal symbols.
- Plain language, second-language-reader friendly: short sentences, no
  idioms, gloss any technical term on first use.
- No prose paragraphs outside the "How to test" block. If a row needs
  explanation, the explanation is one clause inside the row.

## 5. Deliver

- Save the markdown as `<ticket>-how-to-test.md` (project's docs/evidence
  location per the recipe, or the working directory).
- If the session can render a page (an artifact), render the same content as
  a styled table — tables copied from a rendered page paste cleanly into
  ticket systems. The markdown stays the durable source.
- Hand the human the document for review before it reaches QA — expected
  results are claims about behavior; the human signs them.

## 6. Capture

- `mem_save` a `reference/<ticket>-qa-handoff` note: what was delivered,
  which rows are unverified predictions, and any coverage gaps left open.
- A trap discovered while deriving cases (a misleading field, a data quirk)
  is its own `gotcha` note, one per trap.

## Rationalizations to refuse

| The excuse | Why it is wrong |
|---|---|
| "QA will understand the technical term" | You do not know who executes this. The iron law says no code access needed. |
| "The diff says what changed, that's enough" | The diff gives predictions. Evidence from a verified run gives expected results. Mark the difference. |
| "Listing expected differences invites nitpicking" | The opposite: unlisted intentional changes come back as false bug reports. |
| "A paragraph explains it better than a table row" | The tester scans rows while testing. Prose gets skipped; rows get executed. |
| "Every case fits in one big section" | Grouping by surface is how a tester plans a pass. Structure is part of the deliverable. |
