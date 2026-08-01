package main

// RED pin for the whole-branch review's [CRITICAL] finding
// (.tu-agent/tdd/memory-size-and-lifecycle/progress/review.md,
// "cmd/tu-agent/memory_crystallize.go:325"): saveCrystallizedSkill's
// collision pre-flight reads its corpus with s.List(), which this branch
// changed to exclude archived rows. So a curated name already owned by a
// DIFFERENT cluster's ARCHIVED record is invisible to checkNameCollision,
// and the save proceeds to Upsert — which, because the content differs,
// takes the revival branch: the archived record is silently overwritten and
// un-archived. Mirrors the review's probe F exactly, built on the same
// seedCluster/seedSkillRecord fixtures TestSaveCrystallizedSkill_RefusesDifferentClusterOwner
// (crystallize_collision_guards_test.go, pre-existing, NOT modified here)
// already established for the live-record case.

import (
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// archivedSkillSnapshot fetches a skill record's content and archive state by
// exact topic key via ByTopicKey — unlike the pre-existing recordContent
// helper (crystallize_collision_guards_test.go), which is List-based and so
// blind to archived rows, ByTopicKey sees a record regardless of archive
// state (the same reach saveCrystallizedSkill's own collision guard needs).
func archivedSkillSnapshot(t *testing.T, topic string) (content string, archived bool, found bool) {
	t.Helper()
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	rows, err := ms.ByTopicKey(topic)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		return "", false, false
	}
	return rows[0].Content, !rows[0].ArchivedAt.IsZero(), true
}

// review-critical
// An archived skill record must still defend its topic: a crystallize save
// from a DIFFERENT cluster targeting that name must be refused, not silently
// overwrite+revive it. Today: err == nil, the billing record's content is
// replaced by checkout's body, and it comes back live.
func TestSaveCrystallizedSkill_RefusesDifferentClusterOwnerWhenArchived(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	original := seedSkillRecord(t, "shared-name", "billing", "original billing skill content")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("skill/shared-name", "project", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = saveCrystallizedSkill("checkout", "shared-name", "---\nname: checkout\n---\nbody", 0)
	if err == nil {
		t.Fatal("expected saveCrystallizedSkill to refuse a name owned by a different cluster's ARCHIVED record")
	}
	if !strings.Contains(err.Error(), "shared-name") {
		t.Errorf("error should name the requested name %q; got: %v", "shared-name", err)
	}
	if !strings.Contains(err.Error(), "billing") {
		t.Errorf("error should name the owning cluster/label %q; got: %v", "billing", err)
	}

	content, archived, found := archivedSkillSnapshot(t, "skill/shared-name")
	if !found {
		t.Fatal("expected skill/shared-name record to still exist")
	}
	if !archived {
		t.Error("a refused save must not revive the archived record")
	}
	if content != original {
		t.Errorf("skill/shared-name content changed by a refused save:\noriginal: %q\ngot:      %q", original, content)
	}
}

// review-r2-important (whole-branch review round 2, memory_crystallize.go:356)
// resolveSkillName's `len(sameLabel) > 1` guard now runs against the
// archive-inclusive corpus (`allObs`, the critical fix's own doing) with no
// archive filter of its own: an ARCHIVED same-label record now competes with
// a LIVE one and hard-blocks every crystallize save for that cluster, even
// though resolveSkillName is deciding which record to ADOPT/MIGRATE (a
// retired record should yield to a live one) -- not defending a name from a
// different cluster, which is checkNameCollision's separate, still-correct
// job. Reachable two ways with no attacker needed: (1) migration residue --
// every repo that already hit the round-1 critical now has exactly this
// archived+live pair for the affected cluster; (2) ordinary team flow --
// importing a teammate's retired record for a cluster you also have a live
// record for. Mirrors the review's probe R2-K.
func TestSaveCrystallizedSkill_ArchivedAndLiveSameLabel_AdoptsLiveRecord(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	seedSkillRecord(t, "old-curated-name", "checkout", "stale checkout skill content")
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("skill/old-curated-name", "project", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}
	seedSkillRecord(t, "checkout", "checkout", "live checkout skill content")

	_, err = saveCrystallizedSkill("checkout", "", "---\nname: checkout\n---\nrefreshed body", 0)
	if err != nil {
		t.Fatalf("expected saveCrystallizedSkill to adopt the LIVE same-label record and succeed "+
			"(a retired archived record must not block the cluster), got error: %v", err)
	}

	content, archived, found := archivedSkillSnapshot(t, "skill/checkout")
	if !found {
		t.Fatal("expected skill/checkout (the live record) to still exist")
	}
	if archived {
		t.Error("the adopted live record must not end up archived")
	}
	if !strings.Contains(content, "refreshed body") {
		t.Errorf("expected skill/checkout to be updated with the new save's body, got: %q", content)
	}

	_, stillArchived, oldFound := archivedSkillSnapshot(t, "skill/old-curated-name")
	if !oldFound {
		t.Fatal("expected the retired skill/old-curated-name record to still exist")
	}
	if !stillArchived {
		t.Error("the retired archived record must stay archived, untouched by this save")
	}
}

// review-r2-pin (whole-branch review round 2 minors — coverage gap)
// R2-J (re-verification of round-1 probe G): with ONLY an archived
// same-label record and no live one, a name-omitted save must still ADOPT
// that record's curated name and REVIVE it in place -- never fall through
// to a label-derived duplicate. This is the exact case the coming fix to
// R2-K (narrowing resolveSkillName's sameLabel corpus to non-archived
// records "when at least one live record exists") must not break: when the
// ONLY same-label record is archived, it must still be treated as "the"
// existing record to adopt, not filtered out as if none existed at all.
// Expected GREEN today (the critical's fix already restores this
// behavior) -- this pin exists purely as a coverage guard so it stays green
// once the R2-K fix lands.
func TestSaveCrystallizedSkill_AdoptsSoleArchivedSameLabelRecordAndRevivesIt(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	seedSkillRecord(t, "curated-checkout-flow", "checkout", "curated checkout flow content")
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("skill/curated-checkout-flow", "project", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := saveCrystallizedSkill("checkout", "", "---\nname: checkout\n---\nrefreshed body", 0); err != nil {
		t.Fatalf("expected saveCrystallizedSkill to adopt the sole archived same-label record and revive it, got error: %v", err)
	}

	content, archived, found := archivedSkillSnapshot(t, "skill/curated-checkout-flow")
	if !found {
		t.Fatal("expected skill/curated-checkout-flow to still exist (adopted in place)")
	}
	if archived {
		t.Error("adopting the sole archived same-label record must revive it")
	}
	if !strings.Contains(content, "refreshed body") {
		t.Errorf("expected skill/curated-checkout-flow to carry the new save's body, got: %q", content)
	}

	if _, _, dupFound := archivedSkillSnapshot(t, "skill/checkout"); dupFound {
		t.Error("adoption must not ALSO create a label-derived duplicate skill/checkout")
	}
}
