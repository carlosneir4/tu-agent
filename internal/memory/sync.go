package memory

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// ChunkRecord is the on-disk, shareable form of an observation. It deliberately
// omits the local primary key (id): identity travels through sync_id, and each
// importing machine mints its own local id.
type ChunkRecord struct {
	SyncID    string `json:"sync_id"`
	TopicKey  string `json:"topic_key"`
	Scope     string `json:"scope"`
	Project   string `json:"project"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Type      string `json:"type"`
	Source    string `json:"source"`
	Author    string `json:"author"`
	Revision  int    `json:"revision"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// ArchivedAt and SupersededBy carry archive state across the export/import
	// seam. Both are empty for a live note. On import they are UNTRUSTED: see
	// resolveIncomingArchive.
	ArchivedAt   string `json:"archived_at,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

// chunkFile is the JSON document stored (gzipped) in a chunk file.
type chunkFile struct {
	Observations []ChunkRecord `json:"observations"`
}

// ExportRecords returns this developer's authored live observations as chunk
// records, sorted by sync_id. Records with an empty author are stamped with the
// given author so ownership is well-defined after another machine imports them.
func (s *Store) ExportRecords(author string) ([]ChunkRecord, error) {
	rows, err := s.db.Query(`SELECT `+obsColumns+` FROM observations
		WHERE deleted_at IS NULL AND scope != 'personal' AND (author = ? OR author = '')
		ORDER BY sync_id`, author)
	if err != nil {
		return nil, fmt.Errorf("memory.Store.ExportRecords: %w", err)
	}
	obs, err := collectRows(rows)
	if err != nil {
		return nil, fmt.Errorf("memory.Store.ExportRecords: %w", err)
	}
	out := make([]ChunkRecord, 0, len(obs))
	for _, o := range obs {
		a := o.Author
		if a == "" {
			a = author
		}
		archivedAt := ""
		if !o.ArchivedAt.IsZero() {
			archivedAt = o.ArchivedAt.Format(timeFormat)
		}
		out = append(out, ChunkRecord{
			SyncID: o.SyncID, TopicKey: o.TopicKey, Scope: o.Scope, Project: o.Project,
			Title: o.Title, Content: o.Content, Type: o.Type, Source: o.Source, Author: a,
			Revision:     o.Revision,
			CreatedAt:    o.CreatedAt.Format(timeFormat),
			UpdatedAt:    o.UpdatedAt.Format(timeFormat),
			ArchivedAt:   archivedAt,
			SupersededBy: o.SupersededBy,
		})
	}
	return out, nil
}

// ImportResult counts the outcome of an import.
type ImportResult struct {
	Inserted int
	Updated  int
	Skipped  int
	// ArchivedByAuthor counts, per author, how many previously-live local
	// notes this import demoted to archived. Keyed by the author the archive
	// request was applied for — the author gate (see applyIncomingArchive)
	// already established that this matches the local note's own author.
	ArchivedByAuthor map[string]int
	// IgnoredArchiveByAuthor counts, per REQUESTING (chunk) author, archive
	// state changes ImportRecords refused because that author did not match
	// the local note's author. Keyed by the chunk's author rather than the
	// note's, since that is the identity a human would investigate.
	IgnoredArchiveByAuthor map[string]int
	// Lines are human-readable summary lines for this import (e.g. "archived
	// 2 notes (author: ana)"), surfaced by both the CLI and MCP import
	// commands so a human sees what this import actually did.
	Lines []string
}

// ImportRecords upserts records by sync_id. A record with a higher revision than
// the local row overwrites it; equal or lower revisions are skipped. Archive
// state (archived_at/superseded_by) is applied under an author gate: see
// applyIncomingArchive and authorSnapshot below.
func (s *Store) ImportRecords(records []ChunkRecord) (ImportResult, error) {
	var res ImportResult
	archivedByAuthor := map[string]int{}
	ignoredByAuthor := map[string]int{}
	// authorSnapshot pins each sync_id's author to the value this call first
	// observes for it — before this call applies any change to that row —
	// and never overwrites that entry again. It falls out of the per-record
	// findBySyncIDTx lookup the loop already does, so no separate upfront
	// query is needed, and it has a well-defined answer even for a sync_id
	// this call is about to insert for the first time (see below). The
	// single-write discipline is load-bearing: without it, a chunk could
	// smuggle two records sharing one sync_id — record 1 re-attributes the
	// row's author (author changes are not themselves gated), record 2 then
	// archives "as" that new author — and a snapshot that updated per-record
	// would authorize record 2 against its own record 1, reopening the gate
	// within a single call. Comparing against the pre-call snapshot instead
	// means record 2 is still judged against the ORIGINAL author no matter
	// how many records in this call reattribute the row first.
	authorSnapshot := map[string]string{}
	// For a sync_id this call is about to insert for the first time (no
	// pre-existing local row), authorSnapshot's !found branch below seeds
	// from whichever record is processed first — so it must be the
	// highest-revision record, the one whose content and author actually
	// survive (every lower-revision record for that sync_id is skipped once
	// the higher one has landed). Otherwise a low-revision record could seed
	// the snapshot while a different, higher-revision record supplies the
	// final content, judging that record's own archive state against a
	// stranger's author. Sorting a local copy (never the caller's slice, and
	// never ReadAllChunks' own ordering contract) is enough: a sync_id that
	// already exists locally reads its snapshot from findBySyncIDTx's live
	// query regardless of this order, so that case is unaffected. The author
	// tiebreak below makes the order fully deterministic, including when two
	// records for the same sync_id share the same revision (two teammates
	// independently saving the same number of times) — without it that case
	// would still depend on input order.
	sorted := append([]ChunkRecord(nil), records...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].SyncID != sorted[j].SyncID {
			return sorted[i].SyncID < sorted[j].SyncID
		}
		if sorted[i].Revision != sorted[j].Revision {
			return sorted[i].Revision > sorted[j].Revision
		}
		return sorted[i].Author < sorted[j].Author
	})
	tx, err := s.db.Begin()
	if err != nil {
		return res, fmt.Errorf("memory.Store.ImportRecords: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	for _, r := range sorted {
		if r.SyncID == "" {
			res.Skipped++
			continue
		}
		created := parseChunkTime("created_at", r.CreatedAt, r.SyncID)
		updated := parseChunkTime("updated_at", r.UpdatedAt, r.SyncID)
		id, err := newID()
		if err != nil {
			return res, fmt.Errorf("memory.Store.ImportRecords: %w", err)
		}
		incoming := Observation{
			ID: id, TopicKey: r.TopicKey, Scope: r.Scope, Project: r.Project,
			Title: r.Title, Content: r.Content, Type: r.Type, Source: r.Source,
			Author: r.Author, SyncID: r.SyncID, Revision: r.Revision,
			// Imported is always true for a record ImportRecords writes: it never
			// travels in ChunkRecord (a spoofed chunk cannot flip it), so it marks
			// this machine's own act of importing rather than anything the chunk
			// claims about itself.
			Imported:  true,
			CreatedAt: created, UpdatedAt: updated,
		}
		existing, found, err := findBySyncIDTx(tx, r.SyncID)
		if err != nil {
			return res, fmt.Errorf("memory.Store.ImportRecords: %w", err)
		}
		snapshotAuthor, seen := authorSnapshot[r.SyncID]
		if !seen {
			if found {
				snapshotAuthor = existing.Author
			} else {
				// A brand-new sync_id has no pre-existing local author to
				// protect; this call's first record for it defines the
				// snapshot, so a same-call follow-up record still cannot
				// flip identity against its own predecessor.
				snapshotAuthor = r.Author
			}
			authorSnapshot[r.SyncID] = snapshotAuthor
		}
		if !found {
			// No local note exists yet, so there is nothing to protect with an
			// author gate: the archive state a first-time import arrives with
			// is simply what the note starts life as locally (still subject to
			// superseded_by validation/resolution — chunk data is UNTRUSTED).
			incoming.ArchivedAt, incoming.SupersededBy = resolveIncomingArchive(tx, r)
			if err := insertTx(tx, incoming, s.fts); err != nil {
				return res, fmt.Errorf("memory.Store.ImportRecords: %w", err)
			}
			res.Inserted++
			continue
		}
		if r.Revision <= existing.Revision {
			res.Skipped++
			continue
		}
		incoming.ID = existing.ID
		incoming.ArchivedAt, incoming.SupersededBy = applyIncomingArchive(tx, r, existing, snapshotAuthor, archivedByAuthor, ignoredByAuthor)
		archivedAtStr := ""
		if !incoming.ArchivedAt.IsZero() {
			archivedAtStr = incoming.ArchivedAt.Format(timeFormat)
		}
		if _, err := tx.Exec(`UPDATE observations
			SET topic_key=?, scope=?, project=?, title=?, content=?, type=?, source=?, author=?, revision=?, created_at=?, updated_at=?, imported=?, archived_at=?, superseded_by=?
			WHERE id=?`,
			incoming.TopicKey, incoming.Scope, incoming.Project, incoming.Title, incoming.Content,
			incoming.Type, incoming.Source, incoming.Author, incoming.Revision,
			incoming.CreatedAt.Format(timeFormat), incoming.UpdatedAt.Format(timeFormat), incoming.Imported,
			archivedAtStr, incoming.SupersededBy,
			incoming.ID); err != nil {
			return res, fmt.Errorf("memory.Store.ImportRecords: update: %w", err)
		}
		if err := ftsUpdate(tx, s.fts, incoming); err != nil {
			return res, fmt.Errorf("memory.Store.ImportRecords: %w", err)
		}
		res.Updated++
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("memory.Store.ImportRecords: commit: %w", err)
	}
	res.ArchivedByAuthor = archivedByAuthor
	res.IgnoredArchiveByAuthor = ignoredByAuthor
	res.Lines = importSummaryLines(archivedByAuthor, ignoredByAuthor)
	return res, nil
}

// applyIncomingArchive decides the archive state ImportRecords writes for an
// UPDATE of an existing local note, gated by author: archive state (whether
// the note is archived at all, and its superseded_by) changes ONLY when the
// chunk record's author matches snapshotAuthor — the local note's author as
// observed BEFORE this ImportRecords call touched it (see authorSnapshot),
// never the row's possibly-already-rewritten current author. A mismatched
// author leaves the local archive state exactly as it was — this is
// deliberately symmetric, so a foreign chunk can neither archive a local
// note (silencing it) NOR revive/clear a local archive it does not own
// (undoing a demotion the actual author intended). A mismatch is counted in
// ignoredByAuthor, keyed by the requesting author, whenever the incoming
// record actually differs from the local archive pair — either it disagrees
// on archived-vs-live, or (both already archived) it names a different
// superseded_by than the one on record — since either shape is a refused
// state change. An incoming record that agrees on both costs nothing to
// ignore and names no one.
func applyIncomingArchive(tx execer, r ChunkRecord, existing Observation, snapshotAuthor string, archivedByAuthor, ignoredByAuthor map[string]int) (time.Time, string) {
	incomingArchived := r.ArchivedAt != ""
	localArchived := !existing.ArchivedAt.IsZero()
	if r.Author != snapshotAuthor {
		refused := incomingArchived != localArchived ||
			(incomingArchived && localArchived && r.SupersededBy != existing.SupersededBy)
		if refused {
			ignoredByAuthor[r.Author]++
		}
		return existing.ArchivedAt, existing.SupersededBy
	}
	if !incomingArchived {
		return time.Time{}, "" // same-author revival: clears local archive state
	}
	archivedAt, supersededBy := resolveIncomingArchive(tx, r)
	if !localArchived {
		archivedByAuthor[r.Author]++
	}
	return archivedAt, supersededBy
}

// resolveIncomingArchive parses an incoming chunk record's archived_at and
// validates+resolves its superseded_by before ImportRecords ever stores it:
// chunk data is UNTRUSTED, so a path-traversal-shaped value or a topic key
// that does not exist locally must never reach a renderer as attribution.
// Archiving itself is independent of resolution — an invalid or unresolved
// superseded_by still leaves the note archived, just without attribution.
func resolveIncomingArchive(tx execer, r ChunkRecord) (time.Time, string) {
	if r.ArchivedAt == "" {
		return time.Time{}, ""
	}
	archivedAt := parseChunkTime("archived_at", r.ArchivedAt, r.SyncID)
	if !validSupersededByFormat(r.SupersededBy) || !topicKeyExistsTx(tx, r.SupersededBy) {
		return archivedAt, ""
	}
	return archivedAt, r.SupersededBy
}

// validSupersededByFormat reports whether topicKey is safe to resolve and
// store as an imported note's superseded_by attribution: non-empty, every
// "/"-separated segment non-empty and neither "." nor "..", no backslash.
// Mirrors the path-segment guard cmd/tu-agent's invalidSkillName applies to a
// single skill-name segment, adapted here for a multi-segment "type/slug"
// topic key — memory cannot import cmd/tu-agent (layering runs the other
// way), so the check is restated rather than shared.
func validSupersededByFormat(topicKey string) bool {
	if topicKey == "" {
		return false
	}
	for seg := range strings.SplitSeq(topicKey, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsRune(seg, '\\') {
			return false
		}
	}
	return true
}

// topicKeyExistsTx reports whether any non-deleted observation (live or
// archived) carries topicKey, in any scope — the same reach as ByTopicKey,
// scoped to the running transaction.
func topicKeyExistsTx(db execer, topicKey string) bool {
	var one int
	err := db.QueryRow(`SELECT 1 FROM observations WHERE topic_key = ? AND deleted_at IS NULL LIMIT 1`, topicKey).Scan(&one)
	return err == nil
}

// importSummaryLines renders ImportResult.Lines from the per-author archive
// counters, sorted by author so output is deterministic across runs.
func importSummaryLines(archivedByAuthor, ignoredByAuthor map[string]int) []string {
	var lines []string
	for _, author := range slices.Sorted(maps.Keys(archivedByAuthor)) {
		lines = append(lines, fmt.Sprintf("archived %d notes (author: %s)", archivedByAuthor[author], author))
	}
	for _, author := range slices.Sorted(maps.Keys(ignoredByAuthor)) {
		lines = append(lines, fmt.Sprintf("ignored %d cross-author archive attempts (author: %s)", ignoredByAuthor[author], author))
	}
	return lines
}

// parseChunkTime parses a timestamp string from a chunk file. If parsing fails
// it falls back to the current UTC time so the observation is still imported
// with a sane timestamp, and emits a warning naming the offending sync_id and
// field so the operator can diagnose hand-edits or merge-tool corruption.
func parseChunkTime(field, value, syncID string) time.Time {
	t, err := time.Parse(timeParseFormat, value)
	if err != nil {
		t = time.Now().UTC()
		slog.Warn("memory.ImportRecords: malformed chunk timestamp; falling back to now",
			"sync_id", syncID, "field", field, "value", value)
	}
	return t
}

// findBySyncIDTx looks up a live observation by its sync_id.
func findBySyncIDTx(db execer, syncID string) (Observation, bool, error) {
	row := db.QueryRow(`SELECT `+obsColumns+` FROM observations
		WHERE sync_id = ? AND deleted_at IS NULL`, syncID)
	o, err := scanObservation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Observation{}, false, nil
	}
	if err != nil {
		return Observation{}, false, fmt.Errorf("memory.findBySyncID: %w", err)
	}
	return o, true, nil
}

// authorSlug turns a git author string into a filesystem-safe, stable slug.
func authorSlug(author string) string {
	author = strings.ToLower(strings.TrimSpace(author))
	if author == "" {
		return "local"
	}
	var b strings.Builder
	for _, r := range author {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "local"
	}
	return slug
}

// canonicalChunkJSON marshals records sorted by sync_id, so identical content
// always serializes to identical bytes.
func canonicalChunkJSON(records []ChunkRecord) ([]byte, error) {
	sorted := append([]ChunkRecord(nil), records...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].SyncID < sorted[j].SyncID })
	data, err := json.MarshalIndent(chunkFile{Observations: sorted}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("memory.canonicalChunkJSON: %w", err)
	}
	return data, nil
}

// ChunkPath returns the path where the given author's chunk file lives under
// dir. Shared by WriteChunk and callers (export summary, `memory pending`)
// that need to locate the file before it is (re)written.
func ChunkPath(dir, author string) string {
	return filepath.Join(dir, "chunk-"+authorSlug(author)+".jsonl.gz")
}

// RelChunkPath returns the repo-relative, forward-slash path to the given
// author's chunk file (e.g. ".tu-agent/share/memory/chunks/chunk-alice.jsonl.gz"),
// suitable as a git pathspec (`git show HEAD:<path>`) on every platform
// regardless of the OS path separator convention ChunkPath uses. Built with
// path.Join (not filepath.Join) so it never picks up a backslash.
func RelChunkPath(author string) string {
	return path.Join(".tu-agent", "share", "memory", "chunks", "chunk-"+authorSlug(author)+".jsonl.gz")
}

// WriteChunk writes this author's records to dir/chunk-<slug>.jsonl.gz. It is
// idempotent: if the file already holds identical records, nothing is written
// (written=false) and the bytes are left untouched, so git sees no change.
func WriteChunk(dir, author string, records []ChunkRecord) (string, bool, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, fmt.Errorf("memory.WriteChunk: mkdir: %w", err)
	}
	path := ChunkPath(dir, author)
	want, err := canonicalChunkJSON(records)
	if err != nil {
		return "", false, err
	}
	if existing, err := readChunkRaw(path); err == nil && bytes.Equal(existing, want) {
		return path, false, nil
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf) // ModTime left zero → deterministic header bytes
	if _, err := gw.Write(want); err != nil {
		return "", false, fmt.Errorf("memory.WriteChunk: gzip: %w", err)
	}
	if err := gw.Close(); err != nil {
		return "", false, fmt.Errorf("memory.WriteChunk: gzip close: %w", err)
	}
	// Write to a temp file in the SAME directory as the target, then rename over
	// it. A plain os.WriteFile truncates the target in place: a crash mid-write
	// or a concurrent reader can observe a torn/partial chunk, which breaks the
	// whole team's import. os.Rename within one filesystem is atomic — readers
	// always see either the old, complete file or the new, complete one.
	tmp, err := os.CreateTemp(dir, ".chunk-*.tmp")
	if err != nil {
		return "", false, fmt.Errorf("memory.WriteChunk: create temp: %w", err)
	}
	tmpPath := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		return "", false, fmt.Errorf("memory.WriteChunk: write temp: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil { // CreateTemp defaults to 0o600
		_ = tmp.Close()
		return "", false, fmt.Errorf("memory.WriteChunk: chmod temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", false, fmt.Errorf("memory.WriteChunk: close temp: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return "", false, fmt.Errorf("memory.WriteChunk: rename: %w", err)
	}
	renamed = true
	return path, true, nil
}

// readChunkRaw returns the decompressed JSON bytes of a chunk file.
func readChunkRaw(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("memory.readChunkRaw: gzip: %w", err)
	}
	defer gr.Close()
	var out bytes.Buffer
	if _, err := out.ReadFrom(gr); err != nil {
		return nil, fmt.Errorf("memory.readChunkRaw: read: %w", err)
	}
	return out.Bytes(), nil
}

// ReadAllChunks reads every chunk file in dir and returns the concatenated
// records, sorted by sync_id. A missing dir yields no records and no error.
func ReadAllChunks(dir string) ([]ChunkRecord, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("memory.ReadAllChunks: %w", err)
	}
	var all []ChunkRecord
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "chunk-") || !strings.HasSuffix(e.Name(), ".jsonl.gz") {
			continue
		}
		raw, err := readChunkRaw(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("memory.ReadAllChunks: %s: %w", e.Name(), err)
		}
		recs, err := parseChunkJSON(raw)
		if err != nil {
			return nil, fmt.Errorf("memory.ReadAllChunks: %s: %w", e.Name(), err)
		}
		all = append(all, recs...)
	}
	// Secondary key (ascending revision) makes the tie order deterministic, so
	// import outcome never depends on which chunk filename happened to sort first.
	sort.Slice(all, func(i, j int) bool {
		if all[i].SyncID != all[j].SyncID {
			return all[i].SyncID < all[j].SyncID
		}
		return all[i].Revision < all[j].Revision
	})
	return all, nil
}

// ReadChunkFile reads and parses a single chunk file, returning its records
// sorted by sync_id. A missing file yields no records and no error — the
// natural "nothing exported yet" state for a brand-new author.
func ReadChunkFile(path string) ([]ChunkRecord, error) {
	raw, err := readChunkRaw(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("memory.ReadChunkFile: %w", err)
	}
	recs, err := parseChunkJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("memory.ReadChunkFile: %w", err)
	}
	return recs, nil
}

// ParseChunk parses a gzip-compressed chunk document read from r — e.g. the
// blob bytes returned by `git show HEAD:<path>`, which are still gzipped
// since git stores the chunk file's bytes verbatim.
func ParseChunk(r io.Reader) ([]ChunkRecord, error) {
	gr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("memory.ParseChunk: gzip: %w", err)
	}
	defer gr.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(gr); err != nil {
		return nil, fmt.Errorf("memory.ParseChunk: read: %w", err)
	}
	recs, err := parseChunkJSON(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("memory.ParseChunk: %w", err)
	}
	return recs, nil
}

// parseChunkJSON unmarshals a chunk document's decompressed JSON bytes,
// returning its records sorted by sync_id.
func parseChunkJSON(raw []byte) ([]ChunkRecord, error) {
	var cf chunkFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		return nil, fmt.Errorf("memory.parseChunkJSON: %w", err)
	}
	sort.Slice(cf.Observations, func(i, j int) bool { return cf.Observations[i].SyncID < cf.Observations[j].SyncID })
	return cf.Observations, nil
}
