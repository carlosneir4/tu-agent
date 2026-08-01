package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// findMemorySubcommand looks up a "memory <name>" subcommand by name at
// runtime rather than referencing a package-level *cobra.Command var, so this
// file COMPILES against today's production code (which has no "doctor"
// subcommand yet) and fails at RUNTIME — with a clear message naming the
// missing command — instead of failing the build. Mirrors
// TestMemoryShowIsRegistered's lookup-by-name pattern (memory_show_test.go).
func findMemorySubcommand(t *testing.T, name string) *cobra.Command {
	t.Helper()
	for _, c := range memoryCmd.Commands() {
		if c.Name() == name {
			return c
		}
	}
	t.Fatalf("memory %s command not registered yet (memoryCmd has no %q subcommand)", name, name)
	return nil // unreachable; t.Fatalf stops the test
}

// runMemoryDoctor runs the "memory doctor" command and returns its captured
// stdout.
func runMemoryDoctor(t *testing.T) string {
	t.Helper()
	cmd := findMemorySubcommand(t, "doctor")
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("memory doctor: %v", err)
	}
	return buf.String()
}

// doctorSnapshotRow is the observable archive/revision state of one note,
// used by @s6 to prove doctor never mutates the store.
type doctorSnapshotRow struct {
	ID           string
	ArchivedAt   string
	SupersededBy string
	Revision     int
}

// doctorSnapshot captures EVERY note's archive state (including already
// archived ones, via ListIncludeArchived — a soft-deleted note is excluded by
// design, same reach the doctor itself needs), so a before/after diff catches
// a mutation to any note, not just the ones doctor lists as candidates.
func doctorSnapshot(t *testing.T) []doctorSnapshotRow {
	t.Helper()
	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	obs, err := ms.ListIncludeArchived()
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]doctorSnapshotRow, 0, len(obs))
	for _, o := range obs {
		rows = append(rows, doctorSnapshotRow{
			ID:           o.ID,
			ArchivedAt:   o.ArchivedAt.Format(time.RFC3339Nano),
			SupersededBy: o.SupersededBy,
			Revision:     o.Revision,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

// @s1
// A note carries a graph-node relation, but no graph was ever built (the
// fixture never calls buildFixtureGraph, so openGraphStore's NodeCount is 0 —
// the same shape production code sees for "no .tu-agent/graph present" as for
// "an unbuilt/empty graph.db", since store.Open always creates an empty,
// valid schema rather than erroring). Today's staleNodeRefs (memory_stale.go)
// degrades this to nil exactly like "found nothing" — the honesty rule this
// scenario pins is that memory doctor must NOT make the same conflation: it
// must say the class is unassessable, never that it found zero candidates.
func TestMemoryDoctor_S1_NoGraphMeansCannotAssess(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	obs, err := ms.Upsert("decision/cache-strategy", "body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Relate(obs.ID, "internal/cache/lru.go::LRU", "documents"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	out := runMemoryDoctor(t)

	if !strings.Contains(out, "graph unavailable — cannot assess") {
		t.Errorf("dead-symbol section must report the honesty marker \"graph unavailable — cannot assess\" when no graph exists, got:\n%s", out)
	}
	if strings.Contains(out, "0 candidates") {
		t.Errorf("dead-symbol section must not conflate \"graph unavailable\" with \"0 candidates\", got:\n%s", out)
	}
}

// @s2
// A built, non-empty graph (NodeCount > 0) exists, but the note's linked node
// was never part of it — a genuinely dead symbol reference. It must surface
// as a dead-symbol candidate naming both the note and the missing node.
func TestMemoryDoctor_S2_DeadSymbolCandidateNamesMissingNode(t *testing.T) {
	t.Chdir(t.TempDir())
	buildFixtureGraph(t) // defined in mcp_test.go; gives NodeCount() > 0.

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	obs, err := ms.Upsert("decision/cache-strategy", "body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	const missing = "widget.go::GoneSymbol"
	if _, err := ms.Relate(obs.ID, missing, "documents"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	out := runMemoryDoctor(t)

	if strings.Contains(out, "graph unavailable") {
		t.Errorf("a built, non-empty graph must not report unavailable, got:\n%s", out)
	}
	if !strings.Contains(out, "decision/cache-strategy") {
		t.Errorf("dead-symbol candidate must name the note's topic key, got:\n%s", out)
	}
	if !strings.Contains(out, missing) {
		t.Errorf("dead-symbol candidate must name the missing graph node %q, got:\n%s", missing, out)
	}
}

// @s3
// A built, non-empty graph where the note's linked node is still present:
// the dead-symbol section must report 0 candidates, with no "unavailable"
// warning — the healthy-graph counterpart of @s1's degraded-graph case.
func TestMemoryDoctor_S3_HealthyGraphZeroCandidatesNoWarning(t *testing.T) {
	t.Chdir(t.TempDir())
	buildFixtureGraph(t)

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	obs, err := ms.Upsert("decision/cache-strategy", "body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	// The file-kind node itself (ID == its path) always exists once the file
	// has been extracted, regardless of which symbols it declares.
	const live = "widget.go"
	if _, err := ms.Relate(obs.ID, live, "documents"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	out := runMemoryDoctor(t)

	if strings.Contains(out, "graph unavailable") || strings.Contains(out, "cannot assess") {
		t.Errorf("a healthy graph with a live symbol must not warn unavailable, got:\n%s", out)
	}
	if !strings.Contains(out, "0 candidates") {
		t.Errorf("dead-symbol section must report 0 candidates when every linked symbol is live, got:\n%s", out)
	}
}

// @s4
// decision/cache-v2 (authored by "ana") supersedes decision/cache-v1
// (authored by "bruno"). Per the supersedes-transaction feature, a
// foreign-authored victim gets the supersedes edge but is NOT auto-archived
// — it stays live. Doctor must surface it as superseded-but-live, with the
// superseding note's topic as evidence.
func TestMemoryDoctor_S4_SupersededButLiveCandidate(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{
		Author: "ana", Type: "decision", Supersedes: []string{"decision/cache-v1"},
	}); err != nil {
		t.Fatal(err)
	}
	victims, err := ms.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(victims) != 1 || !victims[0].ArchivedAt.IsZero() {
		t.Fatalf("precondition: decision/cache-v1 must stay live (foreign-authored victim), got %+v", victims)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	out := runMemoryDoctor(t)

	if !strings.Contains(out, "decision/cache-v1") {
		t.Errorf("superseded-but-live candidate must name the live victim's topic key, got:\n%s", out)
	}
	if !strings.Contains(out, "decision/cache-v2") {
		t.Errorf("superseded-but-live candidate must name the superseding topic as evidence, got:\n%s", out)
	}
}

// chunkClaimingArchive builds a ChunkRecord for topic, claiming it archived
// "as" claimedAuthor, and writes it to the project's chunk directory under
// claimedAuthor's own chunk file — as if that teammate had committed an
// export, without ever being imported locally. victim supplies the sync_id
// and content the chunk record should agree with everything except archive
// state and author.
func chunkClaimingArchive(t *testing.T, victim memory.Observation, claimedAuthor string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	rec := memory.ChunkRecord{
		SyncID:     victim.SyncID,
		TopicKey:   victim.TopicKey,
		Scope:      "project",
		Title:      victim.Title,
		Content:    victim.Content,
		Type:       victim.Type,
		Author:     claimedAuthor,
		Revision:   victim.Revision + 1,
		CreatedAt:  victim.CreatedAt.Format(time.RFC3339Nano),
		UpdatedAt:  now,
		ArchivedAt: now,
	}
	if _, _, err := memory.WriteChunk(memoryChunksDir("."), claimedAuthor, []memory.ChunkRecord{rec}); err != nil {
		t.Fatalf("chunkClaimingArchive: %v", err)
	}
}

// @s5
// A committed chunk (never imported) claims decision/cache-v1 archived "as"
// ana, while the local note is authored by bruno and still live. Doctor
// recomputes this from the committed chunks (memory.ReadAllChunks), and must
// present the claim AS a claim — "chunk authored-as ana requests archive" —
// never as verified identity (the S1 import author-gate judge's guidance:
// IgnoredArchiveByAuthor keys by the author the chunk CLAIMS, not a verified
// one).
func TestMemoryDoctor_S5_ForeignArchiveRequestCandidate(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	victim, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	chunkClaimingArchive(t, victim, "ana")

	out := runMemoryDoctor(t)

	if !strings.Contains(out, "decision/cache-v1") {
		t.Errorf("foreign archive request candidate must name the topic key, got:\n%s", out)
	}
	if !strings.Contains(out, "authored-as ana") {
		t.Errorf("foreign archive request must present the chunk author as a CLAIM (\"authored-as ana\"), not verified identity, got:\n%s", out)
	}
}

// @s6
// With candidates seeded in all three classes at once, doctor must be a pure
// read: every note's archive state and revision (including notes NOT listed
// as candidates) are byte-identical before and after the run.
func TestMemoryDoctor_S6_DoctorMutatesNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	buildFixtureGraph(t)

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}

	// Class 1: dead-symbol.
	deadObs, err := ms.Upsert("decision/cache-strategy", "body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Relate(deadObs.ID, "widget.go::GoneSymbol", "documents"); err != nil {
		t.Fatal(err)
	}

	// Class 2: superseded-but-live.
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{
		Author: "ana", Type: "decision", Supersedes: []string{"decision/cache-v1"},
	}); err != nil {
		t.Fatal(err)
	}

	// Class 3: foreign archive request.
	victim, err := ms.Upsert("decision/other", "other body", memory.UpsertOpts{Author: "carla", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}
	chunkClaimingArchive(t, victim, "erin")

	before := doctorSnapshot(t)
	_ = runMemoryDoctor(t)
	after := doctorSnapshot(t)

	if !reflect.DeepEqual(before, after) {
		t.Errorf("memory doctor mutated store state:\nbefore: %+v\nafter:  %+v", before, after)
	}
}

// @s6-extension (no-bootstrap)
// Judge finding (MAJOR): deadSymbolCandidates calls openGraphStore()
// unconditionally, and openGraphStore MkdirAll's .tu-agent/graph and calls
// store.Open — which CREATES graph.db (empty schema) when it does not
// already exist. In a repo that never opted into the graph (no
// .tu-agent/graph present), simply running `memory doctor` therefore
// bootstraps a graph database as a side effect — silently flipping the
// global PostToolUse hook's "no graph exists, no-op" guard
// (runGraphBuildQuiet, cmd/tu-agent/graph.go) into "a graph now exists" for
// every repo a human ever ran memory doctor in, even ones that never asked
// for graph tracking. A read-only diagnostic must not have this effect.
// Today's code makes this fail: after RunE returns, graph.db exists.
func TestMemoryDoctor_S6Ext_NoGraphDoesNotBootstrapGraphDB(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	obs, err := ms.Upsert("decision/cache-strategy", "body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Relate(obs.ID, "internal/cache/lru.go::LRU", "documents"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	graphDB := graphDBPath(".") // defined in cmd/tu-agent/graph.go
	if _, err := os.Stat(graphDB); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s must not exist before running doctor, stat err = %v", graphDB, err)
	}

	out := runMemoryDoctor(t)

	if _, err := os.Stat(graphDB); !os.IsNotExist(err) {
		t.Errorf("memory doctor must NOT create %s in a repo that never built a graph "+
			"(a read-only command bootstrapping graph.db flips the global no-op hook guard "+
			"into a full build for every repo it ever runs in); stat err = %v", graphDB, err)
	}
	if !strings.Contains(out, "graph unavailable — cannot assess") {
		t.Errorf("dead-symbol section must still report the honesty marker when the graph was never built, got:\n%s", out)
	}
}

// @s5-extension (sync_id join)
// Judge finding (MAJOR): foreignArchiveRequestCandidates joins a chunk
// record to a local note by TOPIC KEY (s.ByTopicKey(rec.TopicKey)), but
// identity across the export/import seam travels by sync_id (see sync.go:
// ChunkRecord.SyncID, computeSyncID(scope, topicKey) — the same topic key in
// a different scope hashes to a different sync_id and is a DIFFERENT row).
// Here, a local PERSONAL-scope note and a committed chunk record for the
// SAME topic key at PROJECT scope are, by identity, two unrelated notes that
// could never import onto each other — ImportRecords itself would never
// touch the personal note for this record (findBySyncIDTx looks up by
// sync_id, and the two scopes hash differently). The chunk record's sync_id
// is produced by a REAL second Store's ExportRecords (never a
// hand-computed hash), so this pins the real production derivation, not a
// reimplementation of the private formula.
// Today's topic-key join falsely reports this as a foreign-archive-request
// candidate; the correct, sync_id-joined behavior reports none.
func TestMemoryDoctor_S5Ext_ForeignArchiveJoinsBySyncIDNotTopicKey(t *testing.T) {
	t.Chdir(t.TempDir())

	// Local store: a PERSONAL-scope note, topic T, authored bruno, live.
	const topic = "decision/joint-t"
	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert(topic, "personal body", memory.UpsertOpts{
		Author: "bruno", Type: "decision", Scope: "personal",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	// A separate, unrelated store stands in for a teammate ("ana"): she has
	// her OWN project-scope note under the SAME topic key, which she
	// archives and exports for real — producing a ChunkRecord whose sync_id
	// is computeSyncID("project", topic), genuinely different from the local
	// personal note's computeSyncID("personal", topic).
	teamDir := t.TempDir()
	teamStore, err := memory.Open(filepath.Join(teamDir, "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := teamStore.Upsert(topic, "project body", memory.UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := teamStore.Archive(topic, "project", "", ""); err != nil {
		t.Fatal(err)
	}
	recs, err := teamStore.ExportRecords("ana")
	if err != nil {
		t.Fatal(err)
	}
	if err := teamStore.Close(); err != nil {
		t.Fatal(err)
	}
	var rec memory.ChunkRecord
	found := false
	for _, r := range recs {
		if r.TopicKey == topic {
			rec, found = r, true
			break
		}
	}
	if !found {
		t.Fatalf("precondition: teammate's export must contain topic %q, got %+v", topic, recs)
	}
	if rec.ArchivedAt == "" {
		t.Fatalf("precondition: exported record for %q must carry archived_at, got %+v", topic, rec)
	}

	// Commit ana's chunk into the LOCAL repo's chunk directory, as if her
	// export had been shared via git — but never imported locally.
	if _, _, err := memory.WriteChunk(memoryChunksDir("."), "ana", []memory.ChunkRecord{rec}); err != nil {
		t.Fatal(err)
	}

	out := runMemoryDoctor(t)

	if strings.Contains(out, "authored-as ana") || strings.Contains(out, "chunk authored-as ana") {
		t.Errorf("foreign-archive-request must join by sync_id, not topic key: ana's chunk record "+
			"(sync_id for topic %q at PROJECT scope) can never apply to the local PERSONAL-scope "+
			"note under the same topic key (a different sync_id) — got:\n%s", topic, out)
	}
	if !strings.Contains(out, "Foreign-archive-request candidates: no candidates") {
		t.Errorf("expected no foreign-archive-request candidates (topic-key collision across scopes "+
			"must not be treated as identity), got:\n%s", out)
	}
}

// @scope-render (judge round 2, MAJOR)
// A candidate's topic key alone is ambiguous when the same key can live in
// both project and personal scope (ByTopicKey's own doc comment) — a human
// confirming a dead-symbol or superseded-but-live candidate needs to know
// WHICH row it is. Classes 1 (dead-symbol) and 2 (superseded-but-live) must
// render the scope when it is not "project" (e.g.
// "- decision/cache-v1 [scope: personal] (...)"), and must render nothing
// extra for the common project-scope case — pinned by Contains on topic +
// the scope token, not a golden string, per the coordinator's instruction.
// Today deadSymbolCandidate/supersededCandidate carry no Scope field and
// renderDoctorReport prints only c.Topic, so this fails.
func TestMemoryDoctor_ScopeRender_NonProjectScopeShown(t *testing.T) {
	t.Chdir(t.TempDir())
	buildFixtureGraph(t)

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}

	// Class 1: dead-symbol, personal scope — must show the annotation.
	deadPersonal, err := ms.Upsert("decision/personal-dead", "body", memory.UpsertOpts{
		Author: "bruno", Type: "decision", Scope: "personal",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Relate(deadPersonal.ID, "widget.go::GoneSymbolPersonal", "documents"); err != nil {
		t.Fatal(err)
	}

	// Class 1 control: dead-symbol, PROJECT scope (the default) — must show
	// NO scope annotation, proving the rendering is conditional, not blanket.
	deadProject, err := ms.Upsert("decision/project-dead", "body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Relate(deadProject.ID, "widget.go::GoneSymbolProject", "documents"); err != nil {
		t.Fatal(err)
	}

	// Class 2: superseded-but-live, personal scope. resolveVictimsTx looks up
	// the victim in the SUPERSEDING note's own scope, so the superseder must
	// also be Scope: "personal" for this pair to link.
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{
		Author: "bruno", Type: "decision", Scope: "personal",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{
		Author: "ana", Type: "decision", Scope: "personal", Supersedes: []string{"decision/cache-v1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	out := runMemoryDoctor(t)

	if !strings.Contains(out, "decision/personal-dead [scope: personal]") {
		t.Errorf("dead-symbol candidate must render its non-project scope, got:\n%s", out)
	}
	if strings.Contains(out, "decision/project-dead [scope:") {
		t.Errorf("a project-scope dead-symbol candidate must NOT render a scope annotation, got:\n%s", out)
	}
	if !strings.Contains(out, "decision/cache-v1 [scope: personal]") {
		t.Errorf("superseded-but-live candidate must render its non-project scope, got:\n%s", out)
	}
}

// @syncid-fallback (judge round 2, SHOULD)
// ImportRecords itself skips a chunk record with an empty sync_id outright
// (sync.go: `if r.SyncID == "" { res.Skipped++; continue }`) — such a record
// could NEVER become a real archive request on any machine. Doctor's own
// sync_id join (foreignArchiveRequestCandidates) must therefore treat an
// empty sync_id the same way, not fall back to a topic-key-only match.
// Today's fallback condition (`if rec.SyncID != "" && local.SyncID !=
// rec.SyncID { continue }`) is false when rec.SyncID == "", so it falls
// through to a topic-key match and flags this record — this fails.
func TestMemoryDoctor_SyncIDFallback_EmptySyncIDNeverFlagged(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	rec := memory.ChunkRecord{
		SyncID:   "", // deliberately empty: ImportRecords would Skip this record outright.
		TopicKey: "decision/cache-v1", Scope: "project",
		Author: "ana", Revision: 1,
		CreatedAt: now, UpdatedAt: now, ArchivedAt: now,
	}
	if _, _, err := memory.WriteChunk(memoryChunksDir("."), "ana", []memory.ChunkRecord{rec}); err != nil {
		t.Fatal(err)
	}

	out := runMemoryDoctor(t)

	if !strings.Contains(out, "Foreign-archive-request candidates: no candidates") {
		t.Errorf("a sync_id-less chunk record can never be a real archive request (ImportRecords "+
			"itself skips it) and must not be flagged, got:\n%s", out)
	}
	if strings.Contains(out, "authored-as ana") {
		t.Errorf("empty-sync_id chunk record must not surface as a foreign-archive-request candidate, got:\n%s", out)
	}
}
