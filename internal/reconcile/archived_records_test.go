package reconcile

// RED-phase hardening pins for review findings against the recall-demotion
// feature (`.tu-agent/tdd/memory-size-and-lifecycle`): internal/memory's
// Store.List now excludes archived observations by default (see
// internal/memory/recall_demotion_test.go), and this package's
// reconcileFolders / ApplyPlanWithOptions both derive their "what still
// exists" view from store.List(store) (rename.go:59-66 and :240-247) — so an
// ARCHIVED-but-not-deleted skill record now reads as "gone" to code that used
// to treat List() as "every live record". Two consequences pinned here:
//
//   - reconcileFolders (rename.go:232-267) prunes a marked folder whenever its
//     record is absent from List() — archiving a skill record (demotion, not
//     deletion) now makes its folder look orphaned and eligible for removal.
//   - the destination-collision pre-flight (rename.go:107-119) builds byTopic
//     from the same List(), so an ARCHIVED record already occupying the
//     rename destination is invisible to it; the flow falls through to the
//     provenance Upsert (which commits) before store.Retopic's own in-tx
//     collision guard (which DOES see archived rows, via findByKeyTx) finally
//     rejects it — the same non-atomic ordering rename_test.go's @s8
//     (TestApplyRename_DestinationRecordCollisionAbortsAtomically) already
//     hardened for a LIVE destination record, now reopened for an ARCHIVED
//     one specifically.
//
// Reuses seedSkillRecord, seedOrphan, getRecord, materializeSkill, isDir, clus
// from apply_test.go / rename_test.go (same package) — no new fixture
// helpers beyond a small archived-record reader, since getRecord's List()
// call cannot see an archived row.

import (
	"path/filepath"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/crystallize"
	"github.com/carlosneir4/tu-agent/internal/memory"
)

// getArchivedRecord reads a topic key via ByTopicKey (not List, which now
// excludes archived rows) so a test can inspect an archived record's own
// state without tripping over the very demotion this file is pinning around.
func getArchivedRecord(t *testing.T, s *memory.Store, topic string) memory.Observation {
	t.Helper()
	obs, err := s.ByTopicKey(topic)
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) == 0 {
		t.Fatalf("record %q not found via ByTopicKey", topic)
	}
	return obs[0]
}

// @s-revise-1
// A crystallize-managed folder backed by an ARCHIVED (not deleted) skill
// record must survive --prune-folders: archive-demote never destroys, and
// today's reconcileFolders cannot tell "archived" apart from "record gone"
// because both are absent from store.List().
func TestApplyPlanWithOptions_PruneFoldersTrue_ArchivedRecordFolderSurvives(t *testing.T) {
	store := newStore(t)
	seedSkillRecord(t, store, "acme-archived")
	if _, err := store.Archive("skill/acme-archived", "project", "", "skill/acme-archived-v2"); err != nil {
		t.Fatalf("Archive: %v", err)
	}

	skillsDir := t.TempDir()
	materializeSkill(t, skillsDir, "acme-archived", true) // crystallize-managed folder

	if _, err := ApplyPlanWithOptions(store, Plan{}, nil, skillsDir, ApplyOptions{PruneFolders: true}); err != nil {
		t.Fatalf("ApplyPlanWithOptions: %v", err)
	}

	if !isDir(filepath.Join(skillsDir, "acme-archived")) {
		t.Errorf("prune-folders removed the folder of an ARCHIVED (not deleted) skill record %q; archive-demote must never destroy its folder", "skill/acme-archived")
	}
}

// @s-revise-2
// The destination-collision pre-flight must abort BEFORE any mutation when
// the rename destination topic is occupied by an ARCHIVED record — same
// atomicity contract rename_test.go's @s8 already pins for a LIVE
// destination record, reopened here because List()-based byTopic no longer
// sees an archived one. No folder exists at skillsDir/new/, so only the
// record-collision guard could catch this.
func TestApplyRename_ArchivedDestinationRecordCollisionAbortsAtomically(t *testing.T) {
	store := newStore(t)
	seedOrphan(t, store, "old", "acme-ghost")

	seedSkillRecord(t, store, "new")
	if _, err := store.Archive("skill/new", "project", "", "skill/new-v2"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	archivedBefore := getArchivedRecord(t, store, "skill/new")

	skillsDir := t.TempDir()
	materializeSkill(t, skillsDir, "old", true) // crystallize-managed source folder (fine)

	target := clus("acme-checkout",
		"testing/checkout-flow", "gotcha/checkout-null", "decision/checkout-tax")
	clusters := []crystallize.Cluster{target}
	plan := Plan{Orphans: []OrphanPlan{{
		Topic:      "skill/old",
		Label:      "acme-ghost",
		Candidates: []Candidate{{Label: "acme-checkout", Overlap: 0.6}},
	}}}

	beforeOld := getRecord(t, store, "skill/old")

	_, err := ApplyPlanWithOptions(store, plan, clusters, skillsDir,
		ApplyOptions{Name: "new", ToCluster: "acme-checkout"})
	if err == nil {
		t.Fatalf("ApplyPlanWithOptions must fail when an ARCHIVED record already occupies the rename destination skill/new")
	}

	// skill/old must be UNCHANGED — the premature provenance Upsert must not
	// have committed ahead of the (missing) archived-destination check.
	afterOld := getRecord(t, store, "skill/old")
	if afterOld.Content != beforeOld.Content {
		t.Errorf("skill/old content was rewritten despite the aborted apply:\n before = %q\n after  = %q", beforeOld.Content, afterOld.Content)
	}
	if afterOld.Revision != beforeOld.Revision {
		t.Errorf("skill/old revision bumped despite the aborted apply: before=%d after=%d (the Upsert must not commit before an archived-destination collision is caught)", beforeOld.Revision, afterOld.Revision)
	}

	// The pre-existing archived destination record is untouched too.
	archivedAfter := getArchivedRecord(t, store, "skill/new")
	if archivedAfter.Revision != archivedBefore.Revision {
		t.Errorf("pre-existing archived skill/new was mutated by the aborted apply: revision before=%d after=%d", archivedBefore.Revision, archivedAfter.Revision)
	}
}
