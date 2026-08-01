package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// deadSymbolCandidate names a live note whose linked graph node no longer
// exists. Scope disambiguates the topic key when it is not "project": the
// same key can legitimately live in both project and personal scope at once
// (ByTopicKey's own doc comment), so the topic key alone does not always
// address one row.
type deadSymbolCandidate struct {
	Topic       string
	Scope       string
	MissingNode string
}

// supersededCandidate names a live note targeted by a supersedes edge — the
// foreign-authored-victim shape, where Upsert wrote the edge but deliberately
// left the victim live (see applySupersedesTx). Scope carries the same
// disambiguation deadSymbolCandidate's does.
type supersededCandidate struct {
	Topic             string
	Scope             string
	SupersededByTopic string
}

// foreignArchiveCandidate names a live local note that a committed (possibly
// never-imported) chunk claims was archived by a different author.
type foreignArchiveCandidate struct {
	Topic         string
	Scope         string
	ClaimedAuthor string
}

// doctorReport is the full derived state memory doctor renders. DeadSymbolAvailable
// is false when the graph cannot be assessed (no graph, or NodeCount()==0), in
// which case DeadSymbol is always empty and must not be read as "zero found".
type doctorReport struct {
	DeadSymbolAvailable bool
	DeadSymbol          []deadSymbolCandidate
	Superseded          []supersededCandidate
	ForeignArchive      []foreignArchiveCandidate
}

// buildDoctorReport derives every candidate class from existing state — the
// graph, the memory_relations table, and committed chunks — without writing
// anything. root locates the committed chunk directory for the foreign-archive
// class.
func buildDoctorReport(s *memory.Store, root string) (doctorReport, error) {
	var r doctorReport
	var err error
	r.DeadSymbol, r.DeadSymbolAvailable, err = deadSymbolCandidates(s, root)
	if err != nil {
		return doctorReport{}, fmt.Errorf("buildDoctorReport: %w", err)
	}
	r.Superseded, err = supersededButLiveCandidates(s)
	if err != nil {
		return doctorReport{}, fmt.Errorf("buildDoctorReport: %w", err)
	}
	r.ForeignArchive, err = foreignArchiveRequestCandidates(s, memoryChunksDir(root))
	if err != nil {
		return doctorReport{}, fmt.Errorf("buildDoctorReport: %w", err)
	}
	return r, nil
}

// deadSymbolCandidates lists live notes (List — recall semantics) whose
// outgoing graph-node relations point at a node the graph no longer has. The
// second return is false exactly when the graph cannot be assessed at all — no
// graph store, or one opened successfully but with NodeCount()==0 (the same
// shape store.Open leaves behind for "no .tu-agent/graph present" as for "an
// unbuilt/empty graph.db", since Open always creates a valid empty schema
// rather than erroring) — which must never be read as "zero candidates found".
// Unlike staleNodeRefs (memory_stale.go, used by recall), which degrades both
// shapes to nil identically, this keeps them distinct for the doctor's honesty
// contract; recall's existing callers are untouched.
//
// The os.Stat guard runs BEFORE any graph store is opened: openGraphStore
// (graph.go) MkdirAll's .tu-agent/graph and calls store.Open, which executes
// the schema and writes version rows for a fresh DB — i.e. it CREATES
// graph.db as a side effect of merely opening it. A read-only diagnostic must
// never bootstrap a graph database in a repo that never asked for one — doing
// so would silently flip the global PostToolUse hook's no-op guard
// (runGraphBuildQuiet, graph.go) from skip to full build for every repo this
// command is ever run in. Stating the file's absence is therefore itself the
// "unavailable" answer; the graph store is only opened once the file is known
// to exist.
func deadSymbolCandidates(s *memory.Store, root string) ([]deadSymbolCandidate, bool, error) {
	if _, err := os.Stat(graphDBPath(root)); err != nil {
		return nil, false, nil
	}
	gs, err := openGraphStore()
	if err != nil {
		return nil, false, nil
	}
	defer func() { _ = gs.Close() }()

	n, err := gs.NodeCount()
	if err != nil || n == 0 {
		return nil, false, nil
	}

	obs, err := s.List()
	if err != nil {
		return nil, true, fmt.Errorf("deadSymbolCandidates: %w", err)
	}
	ids := make([]string, len(obs))
	byID := make(map[string]memory.Observation, len(obs))
	for i, o := range obs {
		ids[i] = o.ID
		byID[o.ID] = o
	}
	rels, err := s.RelationsFrom(ids)
	if err != nil {
		return nil, true, fmt.Errorf("deadSymbolCandidates: %w", err)
	}
	toIDs := make([]string, 0, len(rels))
	for _, rel := range rels {
		toIDs = append(toIDs, rel.ToID)
	}
	// Skip targets that are themselves observations (obs<->obs links, e.g.
	// supersedes edges, are not graph-node references).
	obsTargets, err := s.ObservationsByID(toIDs)
	if err != nil {
		return nil, true, fmt.Errorf("deadSymbolCandidates: %w", err)
	}
	isObs := make(map[string]bool, len(obsTargets))
	for _, o := range obsTargets {
		isObs[o.ID] = true
	}
	nodeIDs := make([]string, 0, len(toIDs))
	seenNode := make(map[string]bool, len(toIDs))
	for _, id := range toIDs {
		if !isObs[id] && !seenNode[id] {
			nodeIDs = append(nodeIDs, id)
			seenNode[id] = true
		}
	}
	var existing map[string]bool
	if len(nodeIDs) > 0 {
		existing, err = gs.ExistingNodeIDs(nodeIDs)
		if err != nil {
			return nil, true, fmt.Errorf("deadSymbolCandidates: %w", err)
		}
	}
	var out []deadSymbolCandidate
	for _, rel := range rels {
		if isObs[rel.ToID] || existing[rel.ToID] {
			continue
		}
		from := byID[rel.FromID]
		out = append(out, deadSymbolCandidate{Topic: from.TopicKey, Scope: from.Scope, MissingNode: rel.ToID})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Topic != out[j].Topic {
			return out[i].Topic < out[j].Topic
		}
		return out[i].MissingNode < out[j].MissingNode
	})
	return out, true, nil
}

// supersededButLiveCandidates lists every live note targeted by a supersedes
// edge: the foreign-authored-victim shape Upsert leaves on purpose (the edge
// is written, but a victim not owned by the caller is never auto-archived —
// see applySupersedesTx), surfaced here for a human to confirm.
func supersededButLiveCandidates(s *memory.Store) ([]supersededCandidate, error) {
	rels, err := s.RelationsByType("supersedes")
	if err != nil {
		return nil, fmt.Errorf("supersededButLiveCandidates: %w", err)
	}
	if len(rels) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(rels)*2)
	for _, rel := range rels {
		ids = append(ids, rel.FromID, rel.ToID)
	}
	obs, err := s.ObservationsByID(ids)
	if err != nil {
		return nil, fmt.Errorf("supersededButLiveCandidates: %w", err)
	}
	byID := make(map[string]memory.Observation, len(obs))
	for _, o := range obs {
		byID[o.ID] = o
	}
	var out []supersededCandidate
	for _, rel := range rels {
		victim, ok := byID[rel.ToID]
		if !ok || !victim.ArchivedAt.IsZero() {
			continue // deleted, unknown, or already archived: not a live candidate
		}
		// ObservationsByID filters deleted_at IS NULL, so a superseding note
		// that was itself soft-deleted since is absent from byID. Falling back
		// to its raw internal ID would print evidence a human cannot act on
		// (mem_show <hex-id> resolves nothing); name the gap instead.
		supersedingTopic := fmt.Sprintf("a deleted note (id %s)", rel.FromID)
		if newNote, ok := byID[rel.FromID]; ok && newNote.TopicKey != "" {
			supersedingTopic = newNote.TopicKey
		}
		out = append(out, supersededCandidate{Topic: victim.TopicKey, Scope: victim.Scope, SupersededByTopic: supersedingTopic})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Topic < out[j].Topic })
	return out, nil
}

// foreignArchiveRequestCandidates re-derives class 3 straight from the
// committed chunk files (memory.ReadAllChunks), never ImportRecords — a chunk
// that was never imported must still surface here. A candidate is a chunk
// record that claims archived_at for a topic key whose local note is still
// live, authored by someone other than the chunk's claimed author. The claimed
// author is presented as exactly that — a claim, never verified identity
// (mirrors ImportRecords' own IgnoredArchiveByAuthor, which keys by the author
// the chunk claims, not one this machine has confirmed).
//
// Identity across the export/import seam travels by sync_id
// (computeSyncID(scope, topicKey), the same address findBySyncIDTx uses), not
// topic key alone: ByTopicKey deliberately spans every scope and project, so
// the same topic key can legitimately name two unrelated rows (e.g. a
// personal-scope note and a teammate's project-scope note). A chunk record is
// matched against a local row ONLY when their sync_id agrees — the identity
// ImportRecords itself would use to decide whether that record could ever
// apply to that row. A record with no sync_id at all is skipped outright,
// never falling back to a topic-key-only match: ImportRecords itself does the
// same (`if r.SyncID == "" { res.Skipped++; continue }`, sync.go) — such a
// record could never become a real archive request on any machine, so doctor
// must not flag one either.
func foreignArchiveRequestCandidates(s *memory.Store, chunksDir string) ([]foreignArchiveCandidate, error) {
	recs, err := memory.ReadAllChunks(chunksDir)
	if err != nil {
		return nil, fmt.Errorf("foreignArchiveRequestCandidates: %w", err)
	}
	seen := make(map[string]bool)
	var out []foreignArchiveCandidate
	for _, rec := range recs {
		if rec.ArchivedAt == "" || rec.TopicKey == "" || rec.Author == "" || rec.SyncID == "" {
			continue
		}
		key := rec.TopicKey + "\x00" + rec.Author
		if seen[key] {
			continue
		}
		locals, err := s.ByTopicKey(rec.TopicKey)
		if err != nil {
			return nil, fmt.Errorf("foreignArchiveRequestCandidates: %w", err)
		}
		for _, local := range locals {
			if local.SyncID != rec.SyncID {
				continue // same topic key, different (scope, topic) identity — not this row
			}
			if local.ArchivedAt.IsZero() && local.Author != rec.Author {
				out = append(out, foreignArchiveCandidate{Topic: rec.TopicKey, Scope: local.Scope, ClaimedAuthor: rec.Author})
				seen[key] = true
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Topic != out[j].Topic {
			return out[i].Topic < out[j].Topic
		}
		return out[i].ClaimedAuthor < out[j].ClaimedAuthor
	})
	return out, nil
}

// renderDoctorReport is the single formatter both `memory doctor` (CLI) and
// `mem_doctor` (MCP) call, so the two surfaces emit byte-identical text (§10
// parity). The dead-symbol count line is written only when the graph could be
// assessed at all — "graph unavailable — cannot assess" replaces it outright,
// never sitting alongside a "0 candidates" that would read as an answer this
// class never gave. The other two classes always derive a genuine count (a
// missing chunk dir or empty relations table is a real zero, not an
// unavailable source), so an empty class reads "no candidates" rather than
// echoing the digit 0 next to the word this report reserves for dead-symbol's
// honesty marker.
// candidateNoun pluralizes "candidate" the ordinary English way (1 candidate,
// 0 or N candidates); n==0 still reads "candidates" so @s3's pinned literal
// "0 candidates" for a healthy, empty dead-symbol class keeps matching.
func candidateNoun(n int) string {
	if n == 1 {
		return "candidate"
	}
	return "candidates"
}

// scopeSuffix renders " [scope: <scope>]" for a non-default scope, "" for
// "project" (the common case) — the topic-key-alone ambiguity classes 1 and 2
// need disambiguated (ByTopicKey's own doc comment: the same topic key can
// legitimately address a project-scope row and a personal-scope row at once).
func scopeSuffix(scope string) string {
	if scope == "" || scope == "project" {
		return ""
	}
	return fmt.Sprintf(" [scope: %s]", scope)
}

func renderDoctorReport(r doctorReport) string {
	var sb strings.Builder
	if !r.DeadSymbolAvailable {
		sb.WriteString("Dead-symbol candidates: graph unavailable — cannot assess\n")
	} else {
		fmt.Fprintf(&sb, "Dead-symbol candidates: %d %s\n", len(r.DeadSymbol), candidateNoun(len(r.DeadSymbol)))
		for _, c := range r.DeadSymbol {
			fmt.Fprintf(&sb, "- %s%s (missing node: %s)\n", c.Topic, scopeSuffix(c.Scope), c.MissingNode)
		}
	}
	if len(r.Superseded) == 0 {
		sb.WriteString("Superseded-but-live candidates: no candidates\n")
	} else {
		fmt.Fprintf(&sb, "Superseded-but-live candidates: %d %s\n", len(r.Superseded), candidateNoun(len(r.Superseded)))
		for _, c := range r.Superseded {
			fmt.Fprintf(&sb, "- %s%s (superseded by %s)\n", c.Topic, scopeSuffix(c.Scope), c.SupersededByTopic)
		}
	}
	if len(r.ForeignArchive) == 0 {
		sb.WriteString("Foreign-archive-request candidates: no candidates\n")
	} else {
		fmt.Fprintf(&sb, "Foreign-archive-request candidates: %d %s\n", len(r.ForeignArchive), candidateNoun(len(r.ForeignArchive)))
		for _, c := range r.ForeignArchive {
			fmt.Fprintf(&sb, "- %s%s (chunk authored-as %s requests archive)\n", c.Topic, scopeSuffix(c.Scope), c.ClaimedAuthor)
		}
	}
	return sb.String()
}

var memoryDoctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Derive archive candidates (dead-symbol, superseded-but-live, foreign-archive-request) for human confirmation; read-only",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		root := repoRoot()
		return withMemStore(root, func(s *memory.Store) error {
			r, err := buildDoctorReport(s, root)
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), renderDoctorReport(r))
			return nil
		})
	},
}
