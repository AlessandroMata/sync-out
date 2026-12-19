package state

import "testing"

func TestNodeRoutingPersistsAcrossReload(t *testing.T) {
	repo := newTestStateRepo(t)
	if err := repo.UpsertNodeRouting(NodeRouting{NodeHash: "aa", Priority: 5, Weight: 3}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertNodeRouting(NodeRouting{NodeHash: "aa", Priority: 7, Weight: 4}); err != nil {
		t.Fatal(err)
	}
	// Re-run migrations (reload) and read back.
	if err := MigrateStateDB(repo.db); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListNodeRouting()
	if err != nil || len(rows) != 1 || rows[0] != (NodeRouting{"aa", 7, 4, "", ""}) {
		t.Fatalf("got %v, %v", rows, err)
	}
	if err := repo.UpsertNodeRouting(NodeRouting{NodeHash: "bb", Priority: 70000, Weight: 1}); err == nil {
		t.Fatal("accepted out-of-range priority")
	}
}
