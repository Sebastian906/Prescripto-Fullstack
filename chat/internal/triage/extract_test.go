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

func TestMatchCategoriesContractionDyspnea(t *testing.T) {
	for _, msg := range []string{"I can't breathe", "I can’t breathe", "I cant breathe"} {
		got := MatchCategories(msg)
		if len(got) != 1 || got[0] != CategoryDyspnea {
			t.Fatalf("MatchCategories(%q) = %v, want [dyspnea]", msg, got)
		}
	}
}

func TestMatchCategoriesExcludesDeniedSymptoms(t *testing.T) {
	cases := []struct {
		msg  string
		want []Category
	}{
		{"No chest pain", nil},
		{"I do not have chest pain and no fever", nil},
		{"No tengo dolor de pecho ni fiebre", nil},
		{"without chest pain", nil},
		{"denies chest pain", nil},
		{"sin dolor de pecho", nil},
		{"No fever and chest pain", []Category{CategoryChestPain}},
		{"No chest pain but fever", []Category{CategoryFever}},
		{"El paciente no responde", []Category{CategoryMentalStatusChange}},
		{"No chest pain and I can't breathe", []Category{CategoryDyspnea}},
	}
	for _, tc := range cases {
		got := MatchCategories(tc.msg)
		if len(got) != len(tc.want) {
			t.Fatalf("MatchCategories(%q) = %v, want %v", tc.msg, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("MatchCategories(%q) = %v, want %v", tc.msg, got, tc.want)
			}
		}
	}
}
