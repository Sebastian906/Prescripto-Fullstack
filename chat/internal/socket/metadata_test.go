package socket

import (
	"testing"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/bot"
)

func TestConvertMetadataCopiesStructuredRAGFields(t *testing.T) {
	in := bot.Metadata{
		Intent: "rag_answer",
		Sources: []bot.SourceRef{
			{Doc: "user_manual", Section: "Booking", Label: `User Manual — "Booking"`},
		},
		Links: []bot.LinkRef{
			{Route: "/doctors", Label: "Find a doctor"},
		},
	}
	got := convertMetadata(in)

	if len(got.Sources) != 1 || got.Sources[0].Doc != "user_manual" ||
		got.Sources[0].Section != "Booking" || got.Sources[0].Label == "" {
		t.Fatalf("sources = %+v", got.Sources)
	}
	if len(got.Links) != 1 || got.Links[0].Route != "/doctors" || got.Links[0].Label != "Find a doctor" {
		t.Fatalf("links = %+v", got.Links)
	}
}