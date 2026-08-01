package crystallize

import (
	"path/filepath"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// @s6
// Detect is pure — it clusters whatever slice it is given, so the exclusion
// has to happen at the seam that feeds it: internal/memory.Store.List (see
// internal/memory/recall_demotion_test.go's TestList_ExcludesArchivedByDefault),
// which is what mem_clusters and reconcile's widen-net both call before
// handing observations to Detect. This test exercises that real seam — a live
// *memory.Store, not hand-built Observation literals — so a fix that filters
// only inside Detect (missing the point where List still returns archived
// rows today) would not satisfy it.
//
// The fixture mirrors TestDetect_GroupsAcrossTypesByDomainToken's proven
// shape (three notes across three types sharing identical content, so their
// domain-token sets overlap enough to pass cohesionThreshold): before
// archiving, all three must cohere into one cluster — asserted as a
// precondition — so the post-archive assertion (the superseded note appears
// in no cluster) is a genuine exclusion, not a vacuous "it never clustered
// anyway".
func TestDetect_ExcludesArchivedSupersededNote(t *testing.T) {
	s, err := memory.Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	const body = "cache invalidation ttl policy"
	topics := []string{"decision/cache-v1", "gotcha/cache-v1-lesson", "testing/cache-v1-check"}
	for _, topic := range topics {
		if _, err := s.Upsert(topic, body, memory.UpsertOpts{Author: "me@x"}); err != nil {
			t.Fatalf("Upsert(%s): %v", topic, err)
		}
	}

	preArchive, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	preClusters := Detect(preArchive, 3)
	if !memberOfAnyCluster(preClusters, "decision/cache-v1") {
		t.Fatalf("precondition failed: decision/cache-v1 must cohere into a cluster before archiving (fixture is not exercising exclusion), clusters: %+v", preClusters)
	}

	if _, err := s.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatalf("Archive: %v", err)
	}

	postArchive, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	postClusters := Detect(postArchive, 3)
	if memberOfAnyCluster(postClusters, "decision/cache-v1") {
		t.Errorf("archived+superseded note decision/cache-v1 must not appear in any crystallize cluster, clusters: %+v", postClusters)
	}
}

func memberOfAnyCluster(clusters []Cluster, topicKey string) bool {
	for _, c := range clusters {
		for _, m := range c.Members {
			if m.TopicKey == topicKey {
				return true
			}
		}
	}
	return false
}
