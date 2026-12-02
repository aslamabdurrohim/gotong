package schedule

import (
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04 Mon", s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNext(t *testing.T) {
	// 2026-12-02 is a Wednesday.
	cases := []struct{ sched, from, want string }{
		{"daily 08:00", "2026-12-02 07:59 Wed", "2026-12-02 08:00 Wed"},
		{"daily 08:00", "2026-12-02 08:00 Wed", "2026-12-03 08:00 Thu"},
		{"weekdays 08:00", "2026-12-04 09:00 Fri", "2026-12-07 08:00 Mon"},
		{"weekends 10:00", "2026-12-02 07:00 Wed", "2026-12-05 10:00 Sat"},
		{"Mon,Fri 09:30", "2026-12-02 07:00 Wed", "2026-12-04 09:30 Fri"},
		{"sunday 20:00", "2026-12-06 20:30 Sun", "2026-12-13 20:00 Sun"},
		{"every 2h", "2026-12-02 07:00 Wed", "2026-12-02 09:00 Wed"},
	}
	for _, c := range cases {
		s, err := Parse(c.sched)
		if err != nil {
			t.Fatalf("%s: %v", c.sched, err)
		}
		if got := s.Next(at(c.from)); !got.Equal(at(c.want)) {
			t.Errorf("%s from %s = %s, want %s", c.sched, c.from, got.Format("2006-01-02 15:04 Mon"), c.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{"", "daily", "every 1m", "every soon", "daily 25:00", "funday 08:00", "daily 8am"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
	if s, _ := Parse("  Weekdays   08:00 "); s.String() != "weekdays 08:00" {
		t.Errorf("normalised = %q", s.String())
	}
}
