package state

import (
	"testing"

	"github.com/Resinat/Resin/internal/nodestats"
)

func TestNodeIPsVistosPersist(t *testing.T) {
	repo := newTestStateRepo(t)
	a := nodestats.IPVisto{NodeHash: "aa", IP: "1.1.1.1", VistoEm: 100}
	b := nodestats.IPVisto{NodeHash: "bb", IP: "2.2.2.2", VistoEm: 200}
	if err := repo.SaveIPsVistos([]nodestats.IPVisto{a, b}, nil, 0); err != nil {
		t.Fatal(err)
	}
	a.VistoEm = 300 // upsert
	if err := repo.SaveIPsVistos([]nodestats.IPVisto{a}, []string{"bb"}, 0); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.LoadIPsVistos(0)
	if err != nil || len(rows) != 1 || rows[0] != a {
		t.Fatalf("%v %v", rows, err)
	}
	if err := repo.SaveIPsVistos(nil, nil, 1000); err != nil { // retenção
		t.Fatal(err)
	}
	if rows, _ := repo.LoadIPsVistos(0); len(rows) != 0 {
		t.Fatalf("retenção: %v", rows)
	}
}
