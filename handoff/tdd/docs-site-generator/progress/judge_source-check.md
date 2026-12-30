# Judge: source-check - revise (7/10)
1. MAJOR: one value of the wrong JSON type hides the other mistakes of the file; in index.json it hides every process file. Spec: check "prints ALL problems". Repro: index actors[0].highlight="yes" plus a step without actor -> only the highlight problem is listed. No test covers it.
2. MAJOR: the typo guessing (closest, countTypos, matchMisspelled, existingOrClosest) is demanded by no scenario or test: with closest returning "" all package tests pass. It also makes finding 1 worse: an unknown field "rules": ["a"] in a step is reported also as "rule must be a text", and the missing actor of another step is hidden.
Missing tests: non-regular source file, "elbow" going up, negative row, control characters in output, repeated field.

# Round 2: revise (8/10)
Both round 1 findings are fixed. The converted prototype gives 0 problems.
1. MAJOR: a process with the id "index" silences unrelated mistakes. internal/docsite/source.go:239 marks place{location: entry.ID + ".json"} as bad, which is then index.json itself, so badPlaces.has is true for every value of the index and actorsLost is true. Repro: a process with id "index", no index title, a note without title, and a step with actor "nobody": only the reserved id is listed; the other 3 mistakes appear after that id is fixed.
Fix: do not mark a file name for a rejected process id; keep that state on the processFile. Extend the "index is reserved" test with an index title missing and an unknown actor.

# Round 3: pass (9/10)
The round 2 finding is fixed: the same input now lists all 4 mistakes. Links to steps of a rejected process ("index", "A B") give no follow-up problem, and wrong links to other processes are still reported. The prototype gives 0 problems. No open findings for source-check.
