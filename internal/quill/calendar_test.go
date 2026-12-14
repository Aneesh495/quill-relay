package quill

import (
	"slices"
	"testing"
	"time"
)

func TestCalendarFoldAndGap(t *testing.T) {
	c := Calendar{Zone: "America/New_York", Preset: "custom", Times: []string{"01:30", "02:30", "03:30"}, DailySlots: 144, Missed: "skip"}
	windows := [][2]string{{"2026-03-08T00:00:00Z", "2026-03-09T00:00:00Z"}, {"2026-11-01T00:00:00Z", "2026-11-02T00:00:00Z"}}
	expected := [][]string{{"2026-03-08T01:30:00-05:00", "2026-03-08T03:30:00-04:00"}, {"2026-11-01T01:30:00-04:00", "2026-11-01T02:30:00-05:00", "2026-11-01T03:30:00-05:00"}}
	for i, w := range windows {
		a, _ := time.Parse(time.RFC3339, w[0])
		b, _ := time.Parse(time.RFC3339, w[1])
		got, err := Preview(c, a, b)
		if err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, slot := range got {
			labels = append(labels, slot.Local)
		}
		if !slices.Equal(labels, expected[i]) {
			t.Fatalf("got %v want %v", labels, expected[i])
		}
	}
}
