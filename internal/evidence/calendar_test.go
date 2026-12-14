package evidence

import "testing"

func TestCalendarMatchesIndependentEnumerator(t *testing.T) {
	cases, err := captureCalendar()
	if err != nil {
		t.Fatal(err)
	}
	slots, err := verifyCalendar(cases)
	if err != nil {
		t.Fatal(err)
	}
	if slots < 1000 {
		t.Fatalf("insufficient oracle coverage: %d slots", slots)
	}
}
