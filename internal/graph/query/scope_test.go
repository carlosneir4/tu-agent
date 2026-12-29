package query

import (
	"reflect"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/graph"
)

func TestScopeIDs_goMethodsInOtherFiles(t *testing.T) {
	node := func(path, name string, kind graph.NodeKind) graph.Node {
		id := path
		if name != "" {
			id += "::" + name
		} else {
			name = path
		}
		return graph.Node{ID: id, Name: name, Kind: kind, Path: path, Language: "go"}
	}
	g := NewGraph([]graph.Node{
		node("billing/store.go", "", graph.KindFile),
		node("billing/store.go", "Store", graph.KindClass),
		node("billing/store.go", "Store.Open", graph.KindFunction),
		node("billing/relations.go", "", graph.KindFile),
		node("billing/relations.go", "Store.Relate", graph.KindFunction),
		node("billing/relations.go", "StoreAll", graph.KindFunction),
		node("orders/store.go", "Store.Relate", graph.KindFunction),
	}, nil)
	tests := []struct {
		target string
		want   []string
	}{
		{"billing/store.go::Store", []string{
			"billing/relations.go::Store.Relate", "billing/store.go", "billing/store.go::Store", "billing/store.go::Store.Open"}},
		{"billing/store.go", []string{"billing/store.go", "billing/store.go::Store", "billing/store.go::Store.Open"}},
	}
	for _, tc := range tests {
		t.Run(tc.target, func(t *testing.T) {
			if got := g.ScopeIDs(tc.target); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ScopeIDs = %v, want %v", got, tc.want)
			}
		})
	}
}
