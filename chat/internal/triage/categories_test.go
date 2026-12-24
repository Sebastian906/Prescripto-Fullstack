package triage

import "testing"

func TestClosedCategorySet(t *testing.T) {
	cats := Categories()
	if len(cats) == 0 || len(cats) > 12 {
		t.Fatalf("Categories() len = %d, want 1..12", len(cats))
	}
	seen := make(map[Category]bool, len(cats))
	for _, c := range cats {
		if seen[c] {
			t.Fatalf("duplicate category %q", c)
		}
		seen[c] = true
		if !IsValidCategory(c) {
			t.Fatalf("category %q not valid", c)
		}
	}
	for _, raw := range []string{"", "chest pain", "headache and fever", "unknown"} {
		if _, err := ParseCategory(raw); err == nil {
			t.Fatalf("ParseCategory(%q) succeeded, want error", raw)
		}
	}
	if c, err := ParseCategory("chest_pain"); err != nil || c != CategoryChestPain {
		t.Fatalf("ParseCategory(chest_pain) = %q, %v", c, err)
	}
}

func TestBandsValid(t *testing.T) {
	bands := Bands()
	if len(bands) != 4 {
		t.Fatalf("Bands() len = %d, want 4", len(bands))
	}
	for _, b := range bands {
		if !b.Valid() {
			t.Fatalf("band %q not valid", b)
		}
	}
	if Band("diagnosis").Valid() {
		t.Fatal("non-band must not be valid")
	}
}