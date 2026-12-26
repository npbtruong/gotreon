package domain

import (
	"testing"
	"time"
)

func TestZones(t *testing.T) {
	for _, name := range Zones {
		if l := LoadZone(name); l == nil || l.String() != name {
			t.Errorf("zone %q = %v", name, l)
		}
	}
	for _, name := range []string{"", "Local", "Mars/Base", "../../etc/passwd", "/etc/localtime", `..\secret`, "Etc/Unknown"} {
		if l := LoadZone(name); l != nil {
			t.Errorf("zone %q = %v, want none", name, l)
		}
	}
	for name, want := range map[string]string{"Asia/Saigon": "Asia/Ho_Chi_Minh", "Asia/Calcutta": "Asia/Kolkata", "America/Coyhaique": "America/Coyhaique"} {
		if l := LoadZone(name); l == nil || l.String() != want {
			t.Errorf("zone %q = %v, want %s", name, l, want)
		}
	}
	for name, want := range map[string]string{"Asia/Saigon": "Ho Chi Minh, GMT+7", "Asia/Kathmandu": "Kathmandu, GMT+5:45", "UTC": "UTC", "America/Phoenix": "Phoenix, GMT-7", "Africa/Abidjan": "Abidjan, GMT"} {
		if got := ZoneLabel(LoadZone(name)); got != want {
			t.Errorf("label of %q = %q, want %q", name, got, want)
		}
	}
	if n := len(ZoneChoices("Asia/Pyongyang")); n != len(Zones)+1 {
		t.Errorf("a zone that is not in the list is not offered: %d", n)
	}
	if n := len(ZoneChoices("Asia/Tokyo")); n != len(Zones) {
		t.Errorf("a listed zone is offered twice: %d", n)
	}
	var guest *User
	if guest.Zone() != HomeZone || (&User{Timezone: "nowhere"}).Zone() != HomeZone || (&User{Timezone: "Asia/Tokyo"}).Zone().String() != "Asia/Tokyo" {
		t.Error("wrong zone of a user")
	}
}

func TestMonthsAndDays(t *testing.T) {
	at := time.Date(2026, 3, 31, 20, 30, 0, 0, time.UTC) // 03:30 on April 1 in Vietnam
	if MonthOf(at) != "2026-04" || DayOf(at) != "2026-04-01" {
		t.Errorf("month %s, day %s", MonthOf(at), DayOf(at))
	}
	for shift, want := range map[int]string{0: "2026-03-31T17:00:00Z", -1: "2026-02-28T17:00:00Z", -4: "2025-11-30T17:00:00Z", 1: "2026-04-30T17:00:00Z"} {
		if got := MonthStart(at, shift).Format(time.RFC3339); got != want {
			t.Errorf("month start %+d = %s, want %s", shift, got, want)
		}
	}
	// The clocks of New York go forward on March 8, 2026: that day has 23 hours.
	from, to := Days("2026-03-08", "2026-03-08", LoadZone("America/New_York"))
	if from.Format(time.RFC3339) != "2026-03-08T05:00:00Z" || to.Format(time.RFC3339) != "2026-03-09T04:00:00Z" {
		t.Errorf("day = %s to %s", from, to)
	}
	if from, to := Days("", "31/12/2026", HomeZone); from != nil || to != nil {
		t.Errorf("wrong dates = %v, %v", from, to)
	}
}
