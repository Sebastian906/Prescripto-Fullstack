package triage

import "testing"

func TestMatchCategoriesClosedSetOnly(t *testing.T) {
	valid := make(map[Category]bool)
	for _, c := range Categories() {
		valid[c] = true
	}
	got := MatchCategories("I have chest pain and fever, and I am an asdfgh qwerty zzz")
	if len(got) != 2 {
		t.Fatalf("MatchCategories len = %d (%v), want 2", len(got), got)
	}
	for _, c := range got {
		if !valid[c] {
			t.Fatalf("MatchCategories returned non-closed category %q", c)
		}
	}
	if got[0] != CategoryFever || got[1] != CategoryChestPain {
		t.Fatalf("MatchCategories = %v, want canonical order [fever chest_pain]", got)
	}
}

func TestMatchCategoriesSpanish(t *testing.T) {
	got := MatchCategories("Tengo dolor de pecho y falta de aire")
	if len(got) != 2 || got[0] != CategoryDyspnea || got[1] != CategoryChestPain {
		t.Fatalf("MatchCategories = %v, want [dyspnea chest_pain]", got)
	}
	if cats := MatchCategories("asdfgh qwerty zzz"); len(cats) != 0 {
		t.Fatalf("non-matching text yielded %v", cats)
	}
}