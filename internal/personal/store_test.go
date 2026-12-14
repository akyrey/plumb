package personal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "sub", "plumb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestHistory(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	for i := 0; i < HistoryLimit+5; i++ {
		if _, err := s.AddHistory(ctx, HistoryEntry{Environment: "staging", Title: "q", Query: "fields @message", Trail: "v1.x"}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.History(ctx, 10000)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != HistoryLimit {
		t.Errorf("history not trimmed: %d", len(all))
	}
	if all[0].ID < all[1].ID || all[0].CreatedAt.IsZero() {
		t.Errorf("not newest first: %+v", all[:2])
	}
}

func TestTrails(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if _, err := s.SaveTrail(ctx, " ", "x"); err == nil {
		t.Error("empty name should fail")
	}
	tr, err := s.SaveTrail(ctx, "Checkout 5xx", "v1.abc")
	if err != nil {
		t.Fatal(err)
	}
	list, _ := s.Trails(ctx)
	if len(list) != 1 || list[0].Name != "Checkout 5xx" {
		t.Errorf("trails = %+v", list)
	}
	if err := s.DeleteTrail(ctx, tr.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTrail(ctx, tr.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestFavourites(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	for _, id := range []string{"b", "a", "a"} {
		if err := s.SetFavourite(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetFavourite(ctx, "b", false); err != nil {
		t.Fatal(err)
	}
	favs, _ := s.Favourites(ctx)
	if len(favs) != 1 || favs[0] != "a" {
		t.Errorf("favs = %v", favs)
	}
	if err := s.SetFavourite(ctx, "", true); err == nil {
		t.Error("empty id should fail")
	}
}

func TestReopenKeepsData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "plumb.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.SetFavourite(ctx, "x", true)
	s.Close()
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if favs, _ := s2.Favourites(ctx); len(favs) != 1 {
		t.Errorf("favs lost after reopen: %v", favs)
	}
}

func TestDefaultPath(t *testing.T) {
	p, err := DefaultPath()
	if err != nil || filepath.Base(p) != "plumb.db" {
		t.Errorf("DefaultPath = %q, %v", p, err)
	}
}

func TestSettings(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	type conn struct {
		URL  string `json:"url"`
		Role string `json:"role"`
	}
	var got conn
	if found, err := s.Setting(ctx, "aws", &got); err != nil || found {
		t.Fatalf("missing setting: found=%v err=%v", found, err)
	}
	if err := s.SetSetting(ctx, "aws", conn{URL: "https://a", Role: "R1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "aws", conn{URL: "https://b", Role: "R2"}); err != nil {
		t.Fatal(err)
	}
	if found, err := s.Setting(ctx, "aws", &got); err != nil || !found || got != (conn{URL: "https://b", Role: "R2"}) {
		t.Fatalf("after overwrite: %+v found=%v err=%v", got, found, err)
	}
	if err := s.DeleteSetting(ctx, "aws"); err != nil {
		t.Fatal(err)
	}
	if found, _ := s.Setting(ctx, "aws", &got); found {
		t.Error("setting should be gone after delete")
	}
	if err := s.DeleteSetting(ctx, "aws"); err != nil {
		t.Errorf("deleting a missing setting: %v", err)
	}
}
