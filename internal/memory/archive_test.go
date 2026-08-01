package memory_test

import (
	"bytes"
	"database/sql"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// archiver is the minimal Archive surface these tests need. It is asserted
// against *memory.Store via a type assertion rather than called directly, so
// this file COMPILES against today's production code (which has no Archive
// method yet) and fails at RUNTIME — with a clear message naming the missing
// method — instead of failing the build.
type archiver interface {
	Archive(topicKey, scope, project, supersededBy string) (memory.Observation, error)
}

// archiveObservation asserts s implements archiver and calls Archive,
// Fatal-ing with a descriptive message if the method does not exist yet.
func archiveObservation(t *testing.T, s *memory.Store, topicKey, scope, project, supersededBy string) (memory.Observation, error) {
	t.Helper()
	a, ok := any(s).(archiver)
	if !ok {
		t.Fatalf("Store does not implement Archive(topicKey, scope, project, supersededBy string) (Observation, error)")
		return memory.Observation{}, nil // unreachable; t.Fatalf stops the test
	}
	return a.Archive(topicKey, scope, project, supersededBy)
}

// archivedAt reads Observation.ArchivedAt via reflection so this test file
// compiles before the field exists on today's Observation struct. Once
// ArchivedAt ships, a follow-up may simplify every call site to obs.ArchivedAt
// directly and delete this helper.
func archivedAt(t *testing.T, obs memory.Observation) time.Time {
	t.Helper()
	v := reflect.ValueOf(obs).FieldByName("ArchivedAt")
	if !v.IsValid() {
		t.Fatalf("Observation has no ArchivedAt field yet")
		return time.Time{}
	}
	ts, ok := v.Interface().(time.Time)
	if !ok {
		t.Fatalf("Observation.ArchivedAt is %s, want time.Time", v.Type())
		return time.Time{}
	}
	return ts
}

// supersededByField reads Observation.SupersededBy via reflection; see
// archivedAt for why. Once the field ships, a follow-up may simplify every
// call site to obs.SupersededBy directly and delete this helper.
func supersededByField(t *testing.T, obs memory.Observation) string {
	t.Helper()
	v := reflect.ValueOf(obs).FieldByName("SupersededBy")
	if !v.IsValid() {
		t.Fatalf("Observation has no SupersededBy field yet")
		return ""
	}
	sv, ok := v.Interface().(string)
	if !ok {
		t.Fatalf("Observation.SupersededBy is %s, want string", v.Type())
		return ""
	}
	return sv
}

// observationColumns opens a fresh, independent connection to the sqlite file
// at path (the sqlite3 driver is registered by the memory package's blank
// import, pulled in transitively by every test in this package) and returns
// the set of column names on the named table, so a test can assert on schema
// shape without reaching into the package-private *sql.DB inside Store.
func observationColumns(t *testing.T, path, table string) map[string]bool {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("observationColumns: open: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatalf("observationColumns: pragma table_info: %v", err)
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid         int
			name, ctype string
			notnull     int
			dflt        sql.NullString
			pk          int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("observationColumns: scan: %v", err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("observationColumns: rows: %v", err)
	}
	return cols
}

// @s1
// Archiving a live note stamps archive state and bumps its revision. The
// note is pushed to revision 2 first (two upserts with different content) so
// the post-archive revision (3) is distinguishable from a fresh note's
// revision (1) — a test that started at revision 1 could not tell "bumped"
// from "untouched".
func TestArchive_StampsArchiveStateAndBumpsRevision(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/old-cache", "v1", memory.UpsertOpts{Author: "me@x", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	pre, err := s.Upsert("decision/old-cache", "v2", memory.UpsertOpts{Author: "me@x"})
	if err != nil {
		t.Fatal(err)
	}
	if pre.Revision != 2 {
		t.Fatalf("precondition: revision = %d, want 2", pre.Revision)
	}

	got, err := archiveObservation(t, s, "decision/old-cache", "project", "", "decision/new-cache")
	if err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if archivedAt(t, got).IsZero() {
		t.Error("ArchivedAt not set after Archive")
	}
	if sb := supersededByField(t, got); sb != "decision/new-cache" {
		t.Errorf("SupersededBy = %q, want decision/new-cache", sb)
	}
	if got.Revision != 3 {
		t.Errorf("Revision = %d, want 3 (bumped from 2)", got.Revision)
	}
}

// @s2
// Opening a database created before the archive columns existed must add
// them idempotently: two Opens in a row on the same file both succeed, and
// the observations table ends up with archived_at and superseded_by. The raw
// CREATE TABLE below mirrors the pre-archive schema (same shape as the
// legacy-migration fixture in migrate_test.go), simulating a database from
// before this feature shipped. This part needs no new API, so it compiles
// and fails at runtime today (the columns are simply absent).
func TestOpen_AddsArchiveColumnsIdempotently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE observations (
		id TEXT PRIMARY KEY, topic_key TEXT NOT NULL DEFAULT '', scope TEXT NOT NULL DEFAULT 'project',
		project TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', content TEXT NOT NULL,
		type TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '', revision INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL, deleted_at TEXT, author TEXT DEFAULT '',
		sync_id TEXT NOT NULL DEFAULT '', imported INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO observations (id, topic_key, scope, content, revision, created_at, updated_at)
		VALUES ('x', 'decision/legacy', 'project', 'body', 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	s1, err := memory.Open(path)
	if err != nil {
		t.Fatalf("first Open on pre-archive-column DB failed: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := memory.Open(path)
	if err != nil {
		t.Fatalf("second Open on the same DB failed: %v", err)
	}
	defer s2.Close()

	cols := observationColumns(t, path, "observations")
	if !cols["archived_at"] {
		t.Error("observations table missing archived_at column after two Opens")
	}
	if !cols["superseded_by"] {
		t.Error("observations table missing superseded_by column after two Opens")
	}
}

// @s3
// A content re-save on an archived note is a revival: archived_at clears and
// the revision bumps again, on top of the bump Archive already applied, so
// the two are distinguishable.
func TestUpsert_RevivesArchivedNoteOnContentChange(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/old-cache", "v1", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	archived, err := archiveObservation(t, s, "decision/old-cache", "project", "", "decision/new-cache")
	if err != nil {
		t.Fatal(err)
	}
	if archivedAt(t, archived).IsZero() {
		t.Fatal("precondition: note must be archived before the revival re-save")
	}

	revived, err := s.Upsert("decision/old-cache", "v2 with new content", memory.UpsertOpts{Author: "me@x"})
	if err != nil {
		t.Fatalf("Upsert (revival): %v", err)
	}
	if !archivedAt(t, revived).IsZero() {
		t.Error("ArchivedAt not cleared by a content re-save on an archived note")
	}
	if revived.Revision <= archived.Revision {
		t.Errorf("Revision = %d, want > %d (revival must bump revision so it propagates)", revived.Revision, archived.Revision)
	}
}

// @s4
// An archived note stays fully readable via ByTopicKey (the API memory show
// uses); a soft-deleted note does not. Archive and soft-delete are distinct
// states and must not be conflated by the reader.
func TestByTopicKey_ArchivedReadableDeletedNotFound(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/old-cache", "keep me findable", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := archiveObservation(t, s, "decision/old-cache", "project", "", "decision/new-cache"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert("decision/gone", "body", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Delete("decision/gone", "project", ""); err != nil || !ok {
		t.Fatalf("Delete: ok=%v err=%v", ok, err)
	}

	gotArchived, err := s.ByTopicKey("decision/old-cache")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotArchived) != 1 {
		t.Fatalf("ByTopicKey(archived note) returned %d rows, want 1", len(gotArchived))
	}
	if gotArchived[0].Content != "keep me findable" {
		t.Errorf("archived note content = %q, want full body", gotArchived[0].Content)
	}

	gotDeleted, err := s.ByTopicKey("decision/gone")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotDeleted) != 0 {
		t.Errorf("ByTopicKey(deleted note) returned %d rows, want 0", len(gotDeleted))
	}
}

// @s5
// Archiving a gotcha must succeed (archive-demote, never destroy) but log a
// warning, so suppressing a trap is never silently indistinguishable from the
// trap never having been written. Follows the slog.SetDefault capture
// pattern used elsewhere in this project (cmd/tu-agent/memstore_test.go).
func TestArchive_GotchaSucceedsAndLogsSuppressionWarning(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("gotcha/flaky-timeformat", "sqlite string-compares timestamps", memory.UpsertOpts{
		Author: "me@x", Type: "gotcha",
	}); err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	got, err := archiveObservation(t, s, "gotcha/flaky-timeformat", "project", "", "gotcha/flaky-timeformat-v2")
	if err != nil {
		t.Fatalf("Archive of a gotcha must succeed, got error: %v", err)
	}
	if archivedAt(t, got).IsZero() {
		t.Error("gotcha was not archived despite Archive succeeding")
	}

	logged := strings.ToLower(logBuf.String())
	if !strings.Contains(logged, "gotcha") {
		t.Errorf("expected a warning naming the suppressed gotcha type, got log output: %q", logBuf.String())
	}
}

// @s5
// Archiving a bug-pattern note is the second suppressible type named by the
// design (spec.md: "archive of gotcha/bug-pattern logs a warning") — same
// reasoning as the gotcha pin above: a trap must still archive successfully,
// but never silently.
func TestArchive_BugPatternSucceedsAndLogsSuppressionWarning(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("bug-pattern/flaky-timeformat", "sqlite string-compares timestamps", memory.UpsertOpts{
		Author: "me@x", Type: "bug-pattern",
	}); err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	got, err := s.Archive("bug-pattern/flaky-timeformat", "project", "", "bug-pattern/flaky-timeformat-v2")
	if err != nil {
		t.Fatalf("Archive of a bug-pattern must succeed, got error: %v", err)
	}
	if got.ArchivedAt.IsZero() {
		t.Error("bug-pattern note was not archived despite Archive succeeding")
	}

	logged := strings.ToLower(logBuf.String())
	if !strings.Contains(logged, "bug-pattern") {
		t.Errorf("expected a warning naming the suppressed bug-pattern type, got log output: %q", logBuf.String())
	}
}

// @s5
// Archiving a plain decision note must NOT log a suppression warning — this
// is the pin that makes the type check load-bearing. Without it (warning on
// every archive), this test would fail even though the gotcha/bug-pattern
// pins above would still pass, so it is the only test in this file that
// actually exercises the type-scoping of the warning.
func TestArchive_DecisionLogsNoSuppressionWarning(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/old-cache", "unremarkable content", memory.UpsertOpts{
		Author: "me@x", Type: "decision",
	}); err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	got, err := s.Archive("decision/old-cache", "project", "", "decision/new-cache")
	if err != nil {
		t.Fatalf("Archive of a decision must succeed, got error: %v", err)
	}
	if got.ArchivedAt.IsZero() {
		t.Error("decision note was not archived despite Archive succeeding")
	}

	if logged := logBuf.String(); logged != "" {
		t.Errorf("archiving a plain decision must not log a suppression warning, got: %q", logged)
	}
}

// review-minor-1 (whole-branch review, store.go:375)
// An identical-content re-save of an ARCHIVED note takes Upsert's
// updated_at-only branch (store.go:375-381): archive state is correctly
// left untouched (revival is a CONTENT change, spec.md:144), but the caller
// sees plain "saved <topic> rev:N" with no hint the note is still excluded
// from mem_search/mem_recent/memory list. Design choice stated for the
// fixer: the minimal, honest signal is a slog.Warn naming the topic and
// stating the note remains archived — mirroring warnSuppression's existing
// house pattern (log, don't change return values or thread a new field
// through every caller) rather than adding an "already archived" bool to
// Observation/Upsert's signature.
func TestUpsert_IdenticalContentReSaveOfArchivedNoteWarns(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/old-cache", "same body", memory.UpsertOpts{Author: "me@x", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	archived, err := archiveObservation(t, s, "decision/old-cache", "project", "", "decision/new-cache")
	if err != nil {
		t.Fatal(err)
	}
	if archivedAt(t, archived).IsZero() {
		t.Fatal("precondition: note must be archived before the identical re-save")
	}

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	resaved, err := s.Upsert("decision/old-cache", "same body", memory.UpsertOpts{Author: "me@x"})
	if err != nil {
		t.Fatalf("identical-content re-save: %v", err)
	}
	if archivedAt(t, resaved).IsZero() {
		t.Fatal("precondition: identical-content re-save must NOT revive the note (revival is content-change only)")
	}

	logged := logBuf.String()
	if !strings.Contains(logged, "decision/old-cache") {
		t.Errorf("expected a warning naming the still-archived topic decision/old-cache, got log output: %q", logged)
	}
	if !strings.Contains(strings.ToLower(logged), "archiv") {
		t.Errorf("expected a warning stating the note remains archived, got log output: %q", logged)
	}
}

// review-minor-2 (whole-branch review, store.go:647)
// Len() filters only deleted_at IS NULL, so it still counts an archived note
// as live — disagreeing with the recall contract every other reader (List,
// Search, Recent) now follows post-archive. Fixed to exclude archived rows
// too (matching List's own recall semantics), the simpler of the two options
// the review offered (the alternative: document Len as deliberately
// archive-inclusive).
func TestLen_ExcludesArchivedNotes(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/old-cache", "body", memory.UpsertOpts{Author: "me@x", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := archiveObservation(t, s, "decision/old-cache", "project", "", "decision/new-cache"); err != nil {
		t.Fatal(err)
	}

	n, err := s.Len()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("Len() = %d, want 0 (an archived note must not count as live, matching List's own recall semantics)", n)
	}
}
