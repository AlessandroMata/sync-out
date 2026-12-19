package state

import (
	"testing"

	"github.com/Resinat/Resin/internal/nodestats"
)

func TestNodeFalhasPersist(t *testing.T) {
	repo := newTestStateRepo(t)
	a := nodestats.Hora{NodeHash: "aa", Hora: 3600, Sucessos: 2, Falhas: 3, FalhasProbe: 1, UltimoErro: "e", UltimaFalhaEm: 99}
	b := nodestats.Hora{NodeHash: "bb", Hora: 7200, Falhas: 1}
	if err := repo.SaveNodeFalhas([]nodestats.Hora{a, b}, nil, 0); err != nil {
		t.Fatal(err)
	}
	a.Falhas = 4 // upsert
	if err := repo.SaveNodeFalhas([]nodestats.Hora{a}, []string{"bb"}, 0); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.LoadNodeFalhas(0)
	if err != nil || len(rows) != 1 || rows[0] != a {
		t.Fatalf("%v %v", rows, err)
	}
	if err := repo.SaveNodeFalhas(nil, nil, 5000); err != nil { // retenção
		t.Fatal(err)
	}
	if rows, _ := repo.LoadNodeFalhas(0); len(rows) != 0 {
		t.Fatalf("retenção: %v", rows)
	}
}
