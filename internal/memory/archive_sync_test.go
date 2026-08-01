package memory

import (
	"reflect"
	"testing"
	"time"
)

// This file pins the chunk-travel-and-import-gates feature: ChunkRecord
// (sync.go) carries archived_at/superseded_by, ImportRecords applies them
// only when the chunk record's author matches the local note's author,
// validates+resolves an imported superseded_by before it could ever be
// rendered as attribution, and reports what it archived/ignored per author.
//
// ChunkRecord has neither ArchivedAt nor SupersededBy today, so any test that
// needs to hand-construct an already-archived incoming record cannot use a
// struct literal (an unknown field name would fail the BUILD, not the test).
// setChunkStringField below sets those fields via reflection instead, so this
// file compiles against today's code and fails at RUNTIME, with a message
// naming the missing field, when a test first tries to build such a record.
// Once the fields ship, a follow-up may replace every withArchived call with
// a plain struct literal and delete the reflection helpers.

// setChunkStringField sets a string field on rec by name via reflection.
func setChunkStringField(t *testing.T, rec *ChunkRecord, field, value string) {
	t.Helper()
	v := reflect.ValueOf(rec).Elem().FieldByName(field)
	if !v.IsValid() {
		t.Fatalf("ChunkRecord has no %s field yet (want a string field so archive state travels through export/import)", field)
		return // unreachable; t.Fatalf stops the test
	}
	if v.Kind() != reflect.String {
		t.Fatalf("ChunkRecord.%s is %s, want string", field, v.Type())
		return // unreachable
	}
	v.SetString(value)
}

// withArchived returns a copy of rec with ArchivedAt/SupersededBy set,
// simulating a chunk record that arrived already archived (either produced by
// a future ExportRecords, or hand-crafted by an attacker in the S3/S5
// scenarios). See the file doc comment for why reflection is needed.
func withArchived(t *testing.T, rec ChunkRecord, archivedAt, supersededBy string) ChunkRecord {
	t.Helper()
	setChunkStringField(t, &rec, "ArchivedAt", archivedAt)
	setChunkStringField(t, &rec, "SupersededBy", supersededBy)
	return rec
}

// archivedByAuthor reads ImportResult.ArchivedByAuthor via reflection so this
// file compiles before the field exists on today's ImportResult. Once it
// ships, a follow-up may simplify every call site to res.ArchivedByAuthor
// directly and delete this helper.
func archivedByAuthor(t *testing.T, res ImportResult) map[string]int {
	t.Helper()
	v := reflect.ValueOf(res).FieldByName("ArchivedByAuthor")
	if !v.IsValid() {
		t.Fatalf("ImportResult has no ArchivedByAuthor field yet (want map[string]int, notes archived per author)")
		return nil // unreachable
	}
	m, ok := v.Interface().(map[string]int)
	if !ok {
		t.Fatalf("ImportResult.ArchivedByAuthor is %s, want map[string]int", v.Type())
		return nil // unreachable
	}
	return m
}

// ignoredArchiveByAuthor reads ImportResult.IgnoredArchiveByAuthor via
// reflection; see archivedByAuthor for why.
func ignoredArchiveByAuthor(t *testing.T, res ImportResult) map[string]int {
	t.Helper()
	v := reflect.ValueOf(res).FieldByName("IgnoredArchiveByAuthor")
	if !v.IsValid() {
		t.Fatalf("ImportResult has no IgnoredArchiveByAuthor field yet (want map[string]int, cross-author archive requests refused per requesting author)")
		return nil // unreachable
	}
	m, ok := v.Interface().(map[string]int)
	if !ok {
		t.Fatalf("ImportResult.IgnoredArchiveByAuthor is %s, want map[string]int", v.Type())
		return nil // unreachable
	}
	return m
}

// importLines reads ImportResult.Lines via reflection; see archivedByAuthor
// for why.
func importLines(t *testing.T, res ImportResult) []string {
	t.Helper()
	v := reflect.ValueOf(res).FieldByName("Lines")
	if !v.IsValid() {
		t.Fatalf("ImportResult has no Lines field yet (want []string, human-readable per-import messages such as \"archived N notes (author: X)\")")
		return nil // unreachable
	}
	lines, ok := v.Interface().([]string)
	if !ok {
		t.Fatalf("ImportResult.Lines is %s, want []string", v.Type())
		return nil // unreachable
	}
	return lines
}

// @s1
// A archives its own note (real Store.Archive, real ExportRecords, real
// ImportRecords -- no hand-crafted record) and B imports the export. This
// exercises the revision bump (already shipped by Archive) together with
// ImportRecords' UPDATE column list (not yet widened) in one pass: the test
// can only pass once ChunkRecord carries the archive columns AND
// ImportRecords writes them on update. B already holds the replacement topic
// too, so resolution succeeds trivially -- this test isolates the
// bump+column-list pin, not resolution (that is @s6's job).
func TestChunkTravel_ArchiveDemotesImportedCopy(t *testing.T) {
	a := openTestStoreInternal(t)
	b := openTestStoreInternal(t)

	if _, err := a.Upsert("decision/cache-v1", "cache v1 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Upsert("decision/cache-v1", "cache v1 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Upsert("decision/cache-v2", "cache v2 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatalf("Archive on A: %v", err)
	}

	recs, err := a.ExportRecords("ana")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ImportRecords(recs); err != nil {
		t.Fatalf("ImportRecords on B: %v", err)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("ByTopicKey(decision/cache-v1) on B returned %d rows, want 1", len(got))
	}
	if got[0].ArchivedAt.IsZero() {
		t.Fatal("B's copy of decision/cache-v1 is not archived after importing A's archived export")
	}
	if got[0].SupersededBy != "decision/cache-v2" {
		t.Errorf("B's SupersededBy = %q, want decision/cache-v2", got[0].SupersededBy)
	}
}

// @s2
// Importing the identical already-archived chunk record twice must be a
// no-op the second time: archive state, revision, and content unchanged.
func TestChunkTravel_ImportTwiceIsIdempotent(t *testing.T) {
	b := openTestStoreInternal(t)
	if _, err := b.Upsert("decision/cache-v1", "cache v1 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Upsert("decision/cache-v2", "cache v2 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	pre, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(pre) != 1 {
		t.Fatalf("setup: ByTopicKey = %+v, err=%v", pre, err)
	}

	rec := ChunkRecord{
		SyncID: pre[0].SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: "cache v1 body", Type: "decision",
		Author: "ana", Revision: pre[0].Revision + 1,
		CreatedAt: pre[0].CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	rec = withArchived(t, rec, time.Now().UTC().Format(timeFormat), "decision/cache-v2")

	if _, err := b.ImportRecords([]ChunkRecord{rec}); err != nil {
		t.Fatalf("first import: %v", err)
	}
	first, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(first) != 1 {
		t.Fatalf("after first import: %+v, err=%v", first, err)
	}
	if first[0].ArchivedAt.IsZero() {
		t.Fatal("precondition: first import must archive the note")
	}

	if _, err := b.ImportRecords([]ChunkRecord{rec}); err != nil {
		t.Fatalf("second (identical) import: %v", err)
	}
	second, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(second) != 1 {
		t.Fatalf("after second import: %+v, err=%v", second, err)
	}
	if !second[0].ArchivedAt.Equal(first[0].ArchivedAt) {
		t.Errorf("ArchivedAt changed on repeated import: %v -> %v", first[0].ArchivedAt, second[0].ArchivedAt)
	}
	if second[0].Revision != first[0].Revision {
		t.Errorf("Revision changed on repeated import: %d -> %d", first[0].Revision, second[0].Revision)
	}
	if second[0].Content != first[0].Content {
		t.Errorf("Content changed on repeated import: %q -> %q", first[0].Content, second[0].Content)
	}
}

// @s3
// A chunk record naming a different author than the local note's author must
// not apply its archived_at: the note stays live, and the attempt is counted
// against the REQUESTING author ("ana") so a human can see who to talk to.
// Only the archive fields and revision differ from B's live row, isolating
// the author-gate assertion from unrelated content changes.
func TestChunkTravel_CrossAuthorArchiveIgnoredAndCounted(t *testing.T) {
	b := openTestStoreInternal(t)
	if _, err := b.Upsert("decision/cache-v1", "bruno's cache note", UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	live, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(live) != 1 {
		t.Fatalf("setup: ByTopicKey = %+v, err=%v", live, err)
	}

	rec := ChunkRecord{
		SyncID: live[0].SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: live[0].Content, Type: "decision",
		Author:    "ana", // impersonates a different author than the local note's "bruno"
		Revision:  live[0].Revision + 1,
		CreatedAt: live[0].CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	rec = withArchived(t, rec, time.Now().UTC().Format(timeFormat), "decision/cache-v2")

	res, err := b.ImportRecords([]ChunkRecord{rec})
	if err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", got, err)
	}
	if !got[0].ArchivedAt.IsZero() {
		t.Errorf("cross-author archive request was applied; note archived at %v, want still live", got[0].ArchivedAt)
	}

	ignored := ignoredArchiveByAuthor(t, res)
	if ignored["ana"] != 1 {
		t.Errorf(`IgnoredArchiveByAuthor["ana"] = %d, want 1; got map %+v`, ignored["ana"], ignored)
	}

	const wantLine = "ignored 1 cross-author archive attempts (author: ana)"
	found := false
	for _, l := range importLines(t, res) {
		if l == wantLine {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("ImportResult.Lines = %v, want a line %q", importLines(t, res), wantLine)
	}
}

// @s4
// A chunk from "ana" that archives 2 of B's matching-author notes must report
// "archived 2 notes (author: ana)" in the import output.
func TestChunkTravel_ArchivedCountReportedPerAuthor(t *testing.T) {
	b := openTestStoreInternal(t)
	topics := []string{"decision/cache-v1", "decision/cache-v3"}
	for _, tk := range topics {
		if _, err := b.Upsert(tk, tk+" body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Upsert("decision/cache-v2", "cache v2 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err) // resolution target for superseded_by
	}

	var recs []ChunkRecord
	for _, tk := range topics {
		live, err := b.ByTopicKey(tk)
		if err != nil || len(live) != 1 {
			t.Fatalf("setup ByTopicKey(%s) = %+v, err=%v", tk, live, err)
		}
		rec := ChunkRecord{
			SyncID: live[0].SyncID, TopicKey: tk, Scope: "project",
			Title: tk, Content: live[0].Content, Type: "decision",
			Author:    "ana",
			Revision:  live[0].Revision + 1,
			CreatedAt: live[0].CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
		}
		recs = append(recs, withArchived(t, rec, time.Now().UTC().Format(timeFormat), "decision/cache-v2"))
	}

	res, err := b.ImportRecords(recs)
	if err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}

	counts := archivedByAuthor(t, res)
	if counts["ana"] != 2 {
		t.Errorf(`ArchivedByAuthor["ana"] = %d, want 2; got map %+v`, counts["ana"], counts)
	}

	const want = "archived 2 notes (author: ana)"
	found := false
	for _, l := range importLines(t, res) {
		if l == want {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("ImportResult.Lines = %v, want a line %q", importLines(t, res), want)
	}
}

// @s5
// A superseded_by that fails path-segment/format validation (path traversal)
// must never be stored for rendering, even though the archive itself still
// applies. This must be pinned by the FORMAT guard specifically, not by the
// RESOLUTION check (@s6's mechanism): if "../../etc/passwd" simply named a
// topic absent from the store, resolution alone would reject it and the
// format guard could be deleted without this test noticing. So a note is
// planted FIRST at that exact traversal-shaped topic key (via ImportRecords,
// which does not validate topic_key on its own insert path — only
// superseded_by is validated, and only on the untrusted-import path), making
// resolution succeed trivially. With resolution no longer able to reject it,
// only the format guard stands between the traversal string and storage.
func TestChunkTravel_InvalidSupersededByNeverStored(t *testing.T) {
	b := openTestStoreInternal(t)

	plant := ChunkRecord{
		SyncID: "obs-traversal-topic-plant", TopicKey: "../../etc/passwd", Scope: "project",
		Title: "../../etc/passwd", Content: "planted so resolution alone cannot reject this topic",
		Type: "decision", Author: "ana", Revision: 1,
		CreatedAt: time.Now().UTC().Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	if _, err := b.ImportRecords([]ChunkRecord{plant}); err != nil {
		t.Fatalf("planting the traversal-shaped topic: %v", err)
	}
	if planted, err := b.ByTopicKey("../../etc/passwd"); err != nil || len(planted) != 1 {
		t.Fatalf("precondition: traversal-shaped topic must exist locally so resolution alone would accept it: %+v, err=%v", planted, err)
	}

	if _, err := b.Upsert("decision/cache-v1", "cache v1 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	live, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(live) != 1 {
		t.Fatalf("setup: ByTopicKey = %+v, err=%v", live, err)
	}

	rec := ChunkRecord{
		SyncID: live[0].SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: live[0].Content, Type: "decision",
		Author:    "ana",
		Revision:  live[0].Revision + 1,
		CreatedAt: live[0].CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	rec = withArchived(t, rec, time.Now().UTC().Format(timeFormat), "../../etc/passwd")

	if _, err := b.ImportRecords([]ChunkRecord{rec}); err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", got, err)
	}
	if got[0].ArchivedAt.IsZero() {
		t.Error("note must still be archived even when superseded_by fails format validation")
	}
	if got[0].SupersededBy != "" {
		t.Errorf("SupersededBy = %q, want empty: a path-traversal-shaped value must never be stored for rendering, even when it resolves to a real local topic", got[0].SupersededBy)
	}
}

// @s6
// A superseded_by that is well-formed but does not resolve against the local
// store must still leave the note archived, with the attribution omitted.
func TestChunkTravel_UnresolvedSupersededByOmitted(t *testing.T) {
	b := openTestStoreInternal(t)
	if _, err := b.Upsert("decision/cache-v1", "cache v1 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	live, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(live) != 1 {
		t.Fatalf("setup: ByTopicKey = %+v, err=%v", live, err)
	}
	// decision/unknown-topic is deliberately never created in B.

	rec := ChunkRecord{
		SyncID: live[0].SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: live[0].Content, Type: "decision",
		Author:    "ana",
		Revision:  live[0].Revision + 1,
		CreatedAt: live[0].CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	rec = withArchived(t, rec, time.Now().UTC().Format(timeFormat), "decision/unknown-topic")

	if _, err := b.ImportRecords([]ChunkRecord{rec}); err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", got, err)
	}
	if got[0].ArchivedAt.IsZero() {
		t.Error("note must still be archived even when superseded_by does not resolve locally")
	}
	if got[0].SupersededBy != "" {
		t.Errorf("SupersededBy = %q, want empty: an unresolved topic must not be attributed", got[0].SupersededBy)
	}
}

// @s7
// A revives its note (content re-save clears archive) and B imports A's
// export: B's own, independently-archived copy must come back live. A and B
// each reach the archived precondition via their own real Store.Archive call
// (already shipped) rather than a prior chunk import, so this test isolates
// the revival-clears-on-import pin from the propagation pin @s1 already
// covers.
func TestChunkTravel_RevivalPropagatesOnImport(t *testing.T) {
	a := openTestStoreInternal(t)
	b := openTestStoreInternal(t)

	if _, err := a.Upsert("decision/cache-v1", "cache v1 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Upsert("decision/cache-v1", "cache v1 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatalf("Archive on A: %v", err)
	}
	if _, err := b.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatalf("Archive on B: %v", err)
	}
	preB, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(preB) != 1 || preB[0].ArchivedAt.IsZero() {
		t.Fatalf("precondition: B's copy must be archived before revival, got %+v err=%v", preB, err)
	}

	if _, err := a.Upsert("decision/cache-v1", "cache v1 body, revised", UpsertOpts{Author: "ana"}); err != nil {
		t.Fatalf("revival Upsert on A: %v", err)
	}

	recs, err := a.ExportRecords("ana")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ImportRecords(recs); err != nil {
		t.Fatalf("ImportRecords on B: %v", err)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", got, err)
	}
	if !got[0].ArchivedAt.IsZero() {
		t.Errorf("B's copy still archived at %v after importing A's revival, want live", got[0].ArchivedAt)
	}
	if got[0].Content != "cache v1 body, revised" {
		t.Errorf("Content = %q, want the revived body", got[0].Content)
	}
}

// standing-obligation
// store.go's insertObsSQL/insertTx carry a comment flagging that they must be
// widened once archived_at/superseded_by start traveling in ChunkRecord, or a
// first-time import silently drops archive state. B has never seen this
// topic before, so ImportRecords must take the INSERT branch (not UPDATE)
// and still land it archived.
func TestChunkTravel_FirstTimeImportOfArchivedNoteLandsArchived(t *testing.T) {
	b := openTestStoreInternal(t)
	if _, err := b.Upsert("decision/cache-v2", "cache v2 body", UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err) // resolution target for superseded_by
	}

	rec := ChunkRecord{
		SyncID: "obs-standing-obligation-test", TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: "cache v1 body", Type: "decision",
		Author:    "ana",
		Revision:  2, // arrives already bumped once by the archiving Archive call
		CreatedAt: time.Now().UTC().Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	rec = withArchived(t, rec, time.Now().UTC().Format(timeFormat), "decision/cache-v2")

	res, err := b.ImportRecords([]ChunkRecord{rec})
	if err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}
	if res.Inserted != 1 {
		t.Fatalf("import result = %+v, want Inserted=1 (this must be a first-time insert, not an update)", res)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after first-time import: %+v, err=%v", got, err)
	}
	if got[0].ArchivedAt.IsZero() {
		t.Error("first-time import of an already-archived note must land archived, not silently drop archive state")
	}
	if got[0].SupersededBy != "decision/cache-v2" {
		t.Errorf("SupersededBy = %q, want decision/cache-v2", got[0].SupersededBy)
	}
}

// hardening-s1-chain
// A crafted two-record chunk walks the author gate open WITHIN a single
// ImportRecords call, by chaining through the pre-existing "ImportRecords
// does not compare author on the sync_id upsert" hole (spec.md's flagged
// hole; left in place — this test does not re-assert it). record1 carries no
// archive-state change but a different author ("mallory"): its content
// UPDATE silently re-attributes bruno's local row to "mallory" (uncounted,
// since applyIncomingArchive only counts an ignore when the incoming and
// local archive states actually differ). record2, immediately after in the
// same slice and same sync_id, carries archived_at — and now PASSES the
// author gate, because the local row's author became "mallory" mid-import
// (findBySyncIDTx re-reads the row inside the same, still-open transaction).
// ImportRecords iterates records in slice order with no internal re-sort, so
// [record1, record2] is what makes both land in one call. Today this
// archives bruno's note with IgnoredArchiveByAuthor left empty — the coming
// fix gates against a PRE-IMPORT snapshot of local authors, so a same-import
// re-attribution can no longer open the gate for a later record.
func TestChunkTravel_InFlightReattributionCannotOpenArchiveGate(t *testing.T) {
	b := openTestStoreInternal(t)
	if _, err := b.Upsert("decision/cache-v1", "bruno's cache note", UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	live, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(live) != 1 {
		t.Fatalf("setup: ByTopicKey = %+v, err=%v", live, err)
	}

	record1 := ChunkRecord{
		SyncID: live[0].SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: "re-attributed by mallory, no archive change",
		Type:      "decision",
		Author:    "mallory", // re-attributes the local row; no archive fields set
		Revision:  live[0].Revision + 1,
		CreatedAt: live[0].CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	record2 := ChunkRecord{
		SyncID: live[0].SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: record1.Content,
		Type:      "decision",
		Author:    "mallory", // now matches the row record1 just re-attributed
		Revision:  live[0].Revision + 2,
		CreatedAt: live[0].CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	record2 = withArchived(t, record2, time.Now().UTC().Format(timeFormat), "")

	res, err := b.ImportRecords([]ChunkRecord{record1, record2})
	if err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", got, err)
	}
	if !got[0].ArchivedAt.IsZero() {
		t.Errorf("note archived at %v via in-flight re-attribution within one import; want still live (the author gate must check a PRE-IMPORT author snapshot, not a same-import re-attribution)", got[0].ArchivedAt)
	}

	ignored := ignoredArchiveByAuthor(t, res)
	if ignored["mallory"] != 1 {
		t.Errorf(`IgnoredArchiveByAuthor["mallory"] = %d, want 1 (record2's archive attempt must be refused and counted); got map %+v`, ignored["mallory"], ignored)
	}
}

// follow-up: chunk-order-determinism
// ReadAllChunks (sync.go) sorts records with `sort.Slice(all, func(i, j int)
// bool { return all[i].SyncID < all[j].SyncID })` -- a comparator that knows
// nothing about Revision. When the SAME sync_id appears in two DIFFERENT
// chunk files (two teammates' exports both touched the same note), sort.Slice
// treats those two records as EQUAL and is free to return them in either
// relative order; it happens to preserve today's pre-sort order for a
// same-sync_id pair, and THAT pre-sort order is just the order chunk files
// came back from os.ReadDir -- alphabetical by filename, nothing to do with
// Revision. This test rigs exactly that: the HIGHER-revision (archived)
// record is written under filename "chunk-aaron...", the LOWER-revision
// (live) record under "chunk-zack..." -- "aaron" sorts before "zack", so
// ReadAllChunks hands the higher-revision record back FIRST, descending by
// Revision for this sync_id. The coming fix adds a secondary sort key (same
// sync_id -> ascending Revision) so this order no longer depends on which
// chunk file happened to read first.
func TestReadAllChunks_SameSyncIDOrdersAscendingByRevision(t *testing.T) {
	dir := t.TempDir()
	const syncID = "obs-order-determinism-test"

	lowRev := ChunkRecord{
		SyncID: syncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: "cache v1 body", Type: "decision",
		Author:    "ana",
		Revision:  2,
		CreatedAt: time.Now().UTC().Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	highRev := ChunkRecord{
		SyncID: syncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: "cache v1 body", Type: "decision",
		Author:    "ana",
		Revision:  3,
		CreatedAt: time.Now().UTC().Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	highRev = withArchived(t, highRev, time.Now().UTC().Format(timeFormat), "")

	if _, _, err := WriteChunk(dir, "aaron", []ChunkRecord{highRev}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := WriteChunk(dir, "zack", []ChunkRecord{lowRev}); err != nil {
		t.Fatal(err)
	}

	got, err := ReadAllChunks(dir)
	if err != nil {
		t.Fatal(err)
	}
	var tied []ChunkRecord
	for _, r := range got {
		if r.SyncID == syncID {
			tied = append(tied, r)
		}
	}
	if len(tied) != 2 {
		t.Fatalf("want 2 records for sync_id %q, got %d: %+v", syncID, len(tied), tied)
	}
	if tied[0].Revision > tied[1].Revision {
		t.Errorf("ReadAllChunks returned records for the same sync_id out of order: got Revisions [%d, %d], want ascending", tied[0].Revision, tied[1].Revision)
	}

	// Optional end-to-end sanity: regardless of ReadAllChunks' (currently
	// wrong) order, ImportRecords' own per-record "skip if revision <=
	// existing" check still converges on the higher-revision (archived)
	// state for THIS two-distinct-revision case -- the bug pinned above is in
	// ReadAllChunks' ordering contract, not in ImportRecords' own logic.
	b := openTestStoreInternal(t)
	if _, err := b.ImportRecords(got); err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}
	final, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(final) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", final, err)
	}
	if final[0].ArchivedAt.IsZero() {
		t.Error("final imported state must be archived (the higher-revision record), regardless of ReadAllChunks' read order")
	}
}

// @s3 (mutant-H variant)
// Both the local note and the incoming chunk record are ALREADY archived --
// only their superseded_by values differ -- and the chunk's author does not
// match the local note's pre-import author. applyIncomingArchive's refused
// clause (sync.go, the `incomingArchived && localArchived && r.SupersededBy
// != existing.SupersededBy` disjunct) widens the ignore-count beyond a simple
// archived-vs-live mismatch to also catch this "both archived, different
// attribution" case. The original TestChunkTravel_CrossAuthorArchiveIgnored-
// AndCounted above only exercises the archived-vs-live mismatch, so it alone
// would not notice that widened clause being deleted -- this variant closes
// that gap.
func TestChunkTravel_CrossAuthorSupersededByMismatchIgnoredAndCounted(t *testing.T) {
	b := openTestStoreInternal(t)
	if _, err := b.Upsert("decision/cache-v1", "bruno's cache note", UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	archived, err := b.Archive("decision/cache-v1", "project", "", "decision/cache-v2")
	if err != nil {
		t.Fatalf("Archive: %v", err)
	}

	rec := ChunkRecord{
		SyncID: archived.SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: archived.Content, Type: "decision",
		Author:    "ana", // does not match the local note's pre-import author "bruno"
		Revision:  archived.Revision + 1,
		CreatedAt: archived.CreatedAt.Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	rec = withArchived(t, rec, time.Now().UTC().Format(timeFormat), "decision/cache-v3") // a DIFFERENT superseded_by than the local "decision/cache-v2"

	res, err := b.ImportRecords([]ChunkRecord{rec})
	if err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}

	got, err := b.ByTopicKey("decision/cache-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", got, err)
	}
	if got[0].ArchivedAt.IsZero() {
		t.Error("note must remain archived")
	}
	if got[0].SupersededBy != "decision/cache-v2" {
		t.Errorf("SupersededBy = %q, want unchanged decision/cache-v2 (cross-author attribution change must be refused)", got[0].SupersededBy)
	}

	ignored := ignoredArchiveByAuthor(t, res)
	if ignored["ana"] != 1 {
		t.Errorf(`IgnoredArchiveByAuthor["ana"] = %d, want 1; got map %+v`, ignored["ana"], ignored)
	}
}

// review-important-2 (whole-branch review, sync.go:497 + sync.go:162-172)
// ReadAllChunks' ascending-revision secondary sort key makes record
// PROCESSING order deterministic, but ImportRecords seeds authorSnapshot
// from whichever record it sees FIRST for a not-yet-local sync_id (the
// !found branch) — with ascending order that is always the LOWEST revision.
// So the lowest-revision record's author wins the import author gate, and
// the highest-revision (authoritative) record's archive state gets refused
// against it. Mirrors the review's probe H: one sync_id, two chunk records,
// note not yet local locally — rev 1 (mallory, archived) then rev 7 (ana,
// live, the authoritative one) — the order ReadAllChunks would hand back.
// Pinned fix-shape-agnostically (either fix the review offers — collapsing
// to max-revision before the loop, or sorting descending so the
// revision-skip drops the rest — satisfies it): the final state must match
// rev 7's (live, ana's content), and ana — the legitimate, authoritative
// author — must never be blamed in IgnoredArchiveByAuthor.
func TestImportRecords_HighestRevisionAuthorWinsGateNotFirstSeen(t *testing.T) {
	b := openTestStoreInternal(t)

	const syncID = "obs-authority-order-test"
	lowRevArchived := ChunkRecord{
		SyncID: syncID, TopicKey: "gotcha/flaky-timeformat", Scope: "project",
		Title: "gotcha/flaky-timeformat", Content: "stale draft body", Type: "gotcha",
		Author:    "mallory",
		Revision:  1,
		CreatedAt: time.Now().UTC().Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}
	lowRevArchived = withArchived(t, lowRevArchived, time.Now().UTC().Format(timeFormat), "")

	highRevLive := ChunkRecord{
		SyncID: syncID, TopicKey: "gotcha/flaky-timeformat", Scope: "project",
		Title: "gotcha/flaky-timeformat", Content: "the real gotcha body", Type: "gotcha",
		Author:    "ana",
		Revision:  7, // the authoritative, higher-revision record
		CreatedAt: time.Now().UTC().Format(timeFormat), UpdatedAt: time.Now().UTC().Format(timeFormat),
	}

	// ReadAllChunks' ascending-revision secondary sort would hand these back
	// in exactly this order (rev 1 before rev 7) for one sync_id.
	res, err := b.ImportRecords([]ChunkRecord{lowRevArchived, highRevLive})
	if err != nil {
		t.Fatalf("ImportRecords: %v", err)
	}

	got, err := b.ByTopicKey("gotcha/flaky-timeformat")
	if err != nil || len(got) != 1 {
		t.Fatalf("ByTopicKey after import: %+v, err=%v", got, err)
	}
	if !got[0].ArchivedAt.IsZero() {
		t.Errorf("final state must match the HIGHEST-revision record (rev 7, ana, LIVE), got archived_at=%v", got[0].ArchivedAt)
	}
	if got[0].Author != "ana" {
		t.Errorf("final author = %q, want %q (the highest-revision record's author)", got[0].Author, "ana")
	}
	if got[0].Content != "the real gotcha body" {
		t.Errorf("final content = %q, want the highest-revision record's content", got[0].Content)
	}

	ignored := ignoredArchiveByAuthor(t, res)
	if n := ignored["ana"]; n != 0 {
		t.Errorf(`IgnoredArchiveByAuthor["ana"] = %d, want 0 -- ana is the legitimate, authoritative (highest-revision) author and must never be blamed for a refused archive`, n)
	}
}
