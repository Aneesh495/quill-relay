package evidence

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

type CalendarCase struct {
	Name    string         `json:"name"`
	Spec    quill.Calendar `json:"spec"`
	After   time.Time      `json:"after"`
	Through time.Time      `json:"through"`
	Slots   []quill.Slot   `json:"slots"`
	Restart []quill.Slot   `json:"restart"`
}

func wallEnabled(cal quill.Calendar, local time.Time) bool {
	day := int(local.Weekday())
	label := local.Format("15:04")
	n := local.Hour()*60 + local.Minute()
	if cal.Quiet != nil {
		from, to := cal.Quiet.Start, cal.Quiet.End
		if (from < to && label >= from && label < to) || (from > to && (label >= from || label < to)) {
			return false
		}
	}
	switch cal.Preset {
	case "10m":
		return n%10 == 0
	case "20m":
		return n%20 == 0
	case "30m":
		return n%30 == 0
	case "hourly":
		return n%60 == 0
	case "daily":
		return label == "09:00"
	case "twice-daily":
		return label == "09:00" || label == "17:00"
	case "thrice-daily":
		return label == "09:00" || label == "13:00" || label == "17:00"
	case "weekly":
		return day == 1 && label == "09:00"
	case "twice-weekly":
		return (day == 1 || day == 4) && label == "09:00"
	case "thrice-weekly":
		return (day == 1 || day == 3 || day == 5) && label == "09:00"
	case "custom":
		return (len(cal.Days) == 0 || slices.Contains(cal.Days, day)) && slices.Contains(cal.Times, label)
	default:
		return false
	}
}

// Scan UTC minutes and de-duplicate by civil label before applying the window.
// The production algorithm enumerates scheduled civil labels and resolves offsets.
func slowCalendar(test CalendarCase) ([]quill.Slot, error) {
	loc, err := time.LoadLocation(test.Spec.Zone)
	if err != nil {
		return nil, err
	}
	result := make([]quill.Slot, 0)
	seen := make(map[string]bool)
	caps := make(map[string]int)
	for t := test.After.UTC().Truncate(time.Minute).Add(-48 * time.Hour); !t.After(test.Through); t = t.Add(time.Minute) {
		local := t.In(loc)
		if !wallEnabled(test.Spec, local) {
			continue
		}
		label := local.Format("2006-01-02 15:04")
		if seen[label] {
			continue
		}
		seen[label] = true
		day := strings.Fields(label)[0]
		caps[day]++
		if caps[day] <= test.Spec.DailySlots && t.After(test.After) {
			result = append(result, quill.Slot{UTC: t, Local: local.Format(time.RFC3339)})
		}
	}
	return result, nil
}
func stamp(raw string) time.Time {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		panic(err)
	}
	return t
}
func calendarCases() []CalendarCase {
	cases := make([]CalendarCase, 0)
	for _, preset := range []string{"10m", "20m", "30m", "hourly", "daily", "twice-daily", "thrice-daily", "weekly", "twice-weekly", "thrice-weekly"} {
		for _, window := range [][3]string{
			{"month", "2026-01-30T13:13:00Z", "2026-02-12T22:05:08Z"},
			{"gap", "2026-03-06T21:13:00Z", "2026-03-13T19:04:01Z"},
			{"fold", "2026-10-31T12:13:00Z", "2026-11-06T19:04:01Z"},
		} {
			cases = append(cases, CalendarCase{Name: preset + "/" + window[0], Spec: quill.Calendar{
				Zone: "America/New_York", Preset: preset, DailySlots: 144, Missed: "catch-up", CatchUp: 3,
			}, After: stamp(window[1]), Through: stamp(window[2])})
		}
	}
	for _, test := range []struct {
		name, zone, from, to string
		times                []string
		quiet                *quill.QuietHours
		cap                  int
	}{
		{"half-hour fold", "Australia/Lord_Howe", "2026-04-03T12:00:00Z", "2026-04-06T16:48:00Z", []string{"01:30", "01:45", "02:15", "17:00"}, nil, 8},
		{"half-hour gap", "Australia/Lord_Howe", "2026-10-02T12:00:00Z", "2026-10-05T16:48:00Z", []string{"01:30", "02:15", "02:30", "17:00"}, nil, 8},
		{"skipped day", "Pacific/Apia", "2011-12-28T14:20:00Z", "2012-01-02T05:00:00Z", []string{"00:15", "09:00", "23:00"}, nil, 3},
		{"wraparound and cap", "Asia/Kathmandu", "2026-01-30T21:24:00Z", "2026-02-02T01:44:29Z", []string{"00:30", "08:02", "09:00", "21:00"}, &quill.QuietHours{Start: "21:00", End: "08:00"}, 1},
	} {
		cases = append(cases, CalendarCase{Name: test.name, Spec: quill.Calendar{Zone: test.zone, Preset: "custom", Times: test.times, Quiet: test.quiet, DailySlots: test.cap, Missed: "skip"}, After: stamp(test.from), Through: stamp(test.to)})
	}
	cases = append(cases, CalendarCase{
		Name:  "opposite sides of the date line",
		Spec:  quill.Calendar{Zone: "Pacific/Pago_Pago", Preset: "custom", Times: []string{"23:15"}, DailySlots: 1, Missed: "skip"},
		After: stamp("2026-01-02T00:02:00+14:00"), Through: stamp("2026-01-02T00:15:30+14:00"),
	})
	return cases
}
func captureCalendar() ([]CalendarCase, error) {
	cases := calendarCases()
	for i := range cases {
		c := &cases[i]
		var err error
		c.Slots, err = quill.Preview(c.Spec, c.After, c.Through)
		if err != nil {
			return nil, err
		}
		c.Restart, err = quill.Due(c.Spec, c.After, c.Through)
		if err != nil {
			return nil, err
		}
	}
	return cases, nil
}
func sameSlots(left, right []quill.Slot) bool {
	return slices.EqualFunc(left, right, func(a, b quill.Slot) bool { return a.UTC.Equal(b.UTC) && a.Local == b.Local })
}
func verifyCalendar(cases []CalendarCase) (int, error) {
	required := calendarCases()
	if len(cases) != len(required) {
		return 0, fmt.Errorf("calendar case count differs")
	}
	total := 0
	for i, c := range cases {
		r := required[i]
		if c.Name != r.Name || !c.After.Equal(r.After) || !c.Through.Equal(r.Through) || quill.Hash(c.Spec) != quill.Hash(r.Spec) {
			return total, fmt.Errorf("calendar inputs differ for %s", r.Name)
		}
		expected, err := slowCalendar(c)
		if err != nil {
			return total, err
		}
		if !sameSlots(expected, c.Slots) {
			return total, fmt.Errorf("%s: oracle has %d slots, evidence has %d", c.Name, len(expected), len(c.Slots))
		}
		onTime := 0
		for _, slot := range expected {
			if !slot.UTC.After(c.Through.Add(-time.Minute)) {
				onTime++
			}
		}
		lower := onTime
		if c.Spec.Missed == "catch-up" {
			lower = max(0, onTime-c.Spec.CatchUp)
		}
		if !sameSlots(expected[lower:], c.Restart) {
			return total, fmt.Errorf("%s: restart replay differs", c.Name)
		}
		total += len(expected)
	}
	return total, nil
}
