package quill

import (
	"slices"
	"sort"
	"time"
	_ "time/tzdata"
)

type Calendar struct {
	Zone       string      `json:"zone"`
	Preset     string      `json:"preset"`
	Days       []int       `json:"days,omitempty"`
	Times      []string    `json:"times,omitempty"`
	Quiet      *QuietHours `json:"quiet,omitempty"`
	Missed     string      `json:"missed"`
	CatchUp    int         `json:"catchUp"`
	DailySlots int         `json:"dailySlots"`
}

type QuietHours struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type Slot struct {
	UTC   time.Time `json:"utc"`
	Local string    `json:"local"`
}

type pattern struct {
	loc      *time.Location
	week     [7]bool
	minutes  []int
	quiet    bool
	from, to int
}

func parseMinute(value string) (int, error) {
	t, err := time.Parse("15:04", value)
	if err != nil || t.Format("15:04") != value {
		return 0, invalid("time must use HH:MM: %q", value)
	}
	return t.Hour()*60 + t.Minute(), nil
}

func compileCalendar(cal Calendar) (pattern, error) {
	var p pattern
	var err error
	if cal.Zone == "" || cal.Zone == "Local" {
		return p, invalid("an explicit IANA zone is required")
	}
	p.loc, err = time.LoadLocation(cal.Zone)
	if err != nil {
		return p, invalid("unknown time zone %q", cal.Zone)
	}
	if cal.DailySlots < 1 || cal.DailySlots > 144 {
		return p, invalid("dailySlots must be in [1, 144]")
	}
	if cal.CatchUp < 0 || cal.CatchUp > 144 || cal.Missed == "skip" && cal.CatchUp != 0 ||
		cal.Missed == "catch-up" && cal.CatchUp == 0 || cal.Missed != "skip" && cal.Missed != "catch-up" {
		return p, invalid("missed must be skip with zero catchUp or catch-up with a limit in [1, 144]")
	}
	if cal.Quiet != nil {
		p.quiet = true
		if p.from, err = parseMinute(cal.Quiet.Start); err != nil {
			return p, err
		}
		if p.to, err = parseMinute(cal.Quiet.End); err != nil {
			return p, err
		}
		if p.from == p.to {
			return p, invalid("quiet hours require distinct endpoints")
		}
	}
	days, times := cal.Days, cal.Times
	if cal.Preset != "custom" {
		if len(days)+len(times) != 0 {
			return p, invalid("preset cannot include custom days or times")
		}
		if every, ok := map[string]int{"10m": 10, "20m": 20, "30m": 30, "hourly": 60}[cal.Preset]; ok {
			for m := 0; m < 1440; m += every {
				p.minutes = append(p.minutes, m)
			}
		} else {
			switch cal.Preset {
			case "daily":
				times = []string{"09:00"}
			case "twice-daily":
				times = []string{"09:00", "17:00"}
			case "thrice-daily":
				times = []string{"09:00", "13:00", "17:00"}
			case "weekly":
				days, times = []int{1}, []string{"09:00"}
			case "twice-weekly":
				days, times = []int{1, 4}, []string{"09:00"}
			case "thrice-weekly":
				days, times = []int{1, 3, 5}, []string{"09:00"}
			default:
				return p, invalid("unknown preset %q", cal.Preset)
			}
		}
	}
	if len(days) == 0 {
		days = []int{0, 1, 2, 3, 4, 5, 6}
	}
	for _, d := range days {
		if d < 0 || d > 6 || p.week[d] {
			return p, invalid("days must contain unique weekdays in [0, 6]")
		}
		p.week[d] = true
	}
	for _, timeOfDay := range times {
		m, err := parseMinute(timeOfDay)
		if err != nil {
			return p, err
		}
		if slices.Contains(p.minutes, m) {
			return p, invalid("duplicate calendar time %q", timeOfDay)
		}
		p.minutes = append(p.minutes, m)
	}
	if len(p.minutes) == 0 || len(p.minutes) > 144 {
		return p, invalid("calendar requires between 1 and 144 times")
	}
	sort.Ints(p.minutes)
	return p, nil
}

func (p pattern) isQuiet(minute int) bool {
	if !p.quiet {
		return false
	}
	if p.from < p.to {
		return p.from <= minute && minute < p.to
	}
	return p.from <= minute || minute < p.to
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// wallOffsets walks zone intervals to account for gaps and folds of any size.
func wallOffsets(loc *time.Location, start, end time.Time) []int {
	var offsets []int
	for t := start; !t.After(end); {
		local := t.In(loc)
		_, offset := local.Zone()
		if !slices.Contains(offsets, offset) {
			offsets = append(offsets, offset)
		}
		_, next := local.ZoneBounds()
		if next.IsZero() || !next.After(t) {
			break
		}
		t = next
	}
	return offsets
}

func resolve(wall time.Time, loc *time.Location, offsets []int) time.Time {
	var earliest time.Time
	for _, offset := range offsets {
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		local := candidate.In(loc)
		_, actual := local.Zone()
		if actual == offset && (earliest.IsZero() || candidate.Before(earliest)) {
			earliest = candidate
		}
	}
	return earliest
}

// Preview enumerates (after, through]. A nonexistent wall slot is skipped, a
// repeated slot uses its first instant, and the cap counts local slots from midnight.
func Preview(cal Calendar, after, through time.Time) ([]Slot, error) {
	after, through = after.UTC(), through.UTC()
	p, err := compileCalendar(cal)
	if err != nil {
		return nil, err
	}
	if through.Before(after) || through.Sub(after) > 370*24*time.Hour || after.Year() < 2000 || through.Year() >= 2101 {
		return nil, invalid("calendar window must be ordered, at most 370 days, within 2000-2100")
	}
	start := midnight(after).AddDate(0, 0, -1)
	end := midnight(through).AddDate(0, 0, 1)
	offsets := wallOffsets(p.loc, start.AddDate(0, 0, -2), end.AddDate(0, 0, 2))
	slots := make([]Slot, 0)
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		if !p.week[day.Weekday()] {
			continue
		}
		used := 0
		for _, minute := range p.minutes {
			if p.isQuiet(minute) || used == cal.DailySlots {
				continue
			}
			wall := day.Add(time.Duration(minute) * time.Minute)
			instant := resolve(wall, p.loc, offsets)
			if instant.IsZero() {
				continue
			}
			used++
			if instant.After(after) && !instant.After(through) {
				slots = append(slots, Slot{instant, instant.In(p.loc).Format(time.RFC3339)})
			}
		}
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].UTC.Before(slots[j].UTC) })
	return slots, nil
}

// Due advances a persisted cursor. On restart, the latest configured missed
// slots win. On-time work is any slot in the minute ending at now.
func Due(cal Calendar, cursor, now time.Time) ([]Slot, error) {
	slots, err := Preview(cal, cursor, now)
	if err != nil {
		return nil, err
	}
	i := sort.Search(len(slots), func(i int) bool { return slots[i].UTC.After(now.Add(-time.Minute)) })
	return slots[max(0, i-cal.CatchUp):], nil
}
