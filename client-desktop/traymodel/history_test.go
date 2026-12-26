package traymodel

import (
	"fmt"
	"testing"
)

func TestFilterLimitsDisplayAfterSearchingAllHistory(t *testing.T) {
	items := make([]HistoryItem, 30)
	for i := range items {
		items[i] = HistoryItem{ID: fmt.Sprint(i), Text: fmt.Sprintf("history %d", i)}
	}
	if got := Filter(items, "", 20); len(got) != 20 || got[19].ID != "19" {
		t.Fatalf("expected the newest 20 entries, got %#v", got)
	}
	if got := Filter(items, "HISTORY 29", 20); len(got) != 1 || got[0].ID != "29" {
		t.Fatalf("search should include older entries: %#v", got)
	}
}
