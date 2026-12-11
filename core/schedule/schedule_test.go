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

func TestOnce(t *testing.T) {
	sch, err := Parse("Once 2026-12-12   09:00")
	if err != nil || !sch.Once() || sch.String() != "once 2026-12-12 09:00" {
		t.Fatalf("parse: %v %v %q", err, sch.Once(), sch.String())
	}
	before := time.Date(2026, 12, 11, 20, 0, 0, 0, time.Local)
	want := time.Date(2026, 12, 12, 9, 0, 0, 0, time.Local)
	if got := sch.Next(before); !got.Equal(want) {
		t.Errorf("next = %v, want %v", got, want)
	}
	if got := sch.Next(want); !got.IsZero() {
		t.Errorf("after the time: %v, want zero", got)
	}
	for _, bad := range []string{"once 2026-13-01 09:00", "once tomorrow 09:00", "once 2026-12-12", "once 2026-12-12 25:00"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if s, _ := Parse("daily 08:00"); s.Once() {
		t.Error("daily is not once")
	}
}
