package domain

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the zones, for computers that have no copy of their own
)

// Every time is stored in UTC. A reader sees it in the zone of their account or
// device. HomeZone is the zone of the platform: readers whose zone is unknown get
// it, and the months of all money reports are cut in it, so that a total is the
// same for everybody who looks at it.
var HomeZone = must(time.LoadLocation("Asia/Ho_Chi_Minh"))

func must(l *time.Location, err error) *time.Location {
	if err != nil {
		panic(err)
	}
	return l
}

// Zones are the choices of the settings page. A device may report any other zone.
var Zones = []string{
	"Pacific/Honolulu", "America/Anchorage", "America/Los_Angeles", "America/Vancouver", "America/Denver", "America/Phoenix", "America/Chicago", "America/Mexico_City",
	"America/New_York", "America/Toronto", "America/Bogota", "America/Lima", "America/Halifax", "America/Santiago", "America/St_Johns", "America/Sao_Paulo", "America/Argentina/Buenos_Aires",
	"Atlantic/Azores", "UTC", "Europe/London", "Europe/Dublin", "Europe/Lisbon", "Africa/Lagos", "Europe/Paris", "Europe/Berlin", "Europe/Madrid", "Europe/Rome", "Europe/Amsterdam",
	"Europe/Brussels", "Europe/Zurich", "Europe/Vienna", "Europe/Prague", "Europe/Warsaw", "Europe/Budapest", "Europe/Stockholm", "Europe/Oslo", "Europe/Copenhagen", "Europe/Helsinki",
	"Europe/Athens", "Europe/Bucharest", "Europe/Kyiv", "Africa/Cairo", "Africa/Johannesburg", "Asia/Jerusalem", "Europe/Istanbul", "Europe/Moscow", "Africa/Nairobi", "Asia/Riyadh",
	"Asia/Tehran", "Asia/Dubai", "Asia/Kabul", "Asia/Karachi", "Asia/Tashkent", "Asia/Kolkata", "Asia/Colombo", "Asia/Kathmandu", "Asia/Dhaka", "Asia/Yangon", "Asia/Bangkok",
	"Asia/Ho_Chi_Minh", "Asia/Jakarta", "Asia/Shanghai", "Asia/Hong_Kong", "Asia/Taipei", "Asia/Singapore", "Asia/Kuala_Lumpur", "Asia/Manila", "Australia/Perth", "Asia/Tokyo",
	"Asia/Seoul", "Australia/Darwin", "Australia/Adelaide", "Australia/Brisbane", "Australia/Sydney", "Australia/Melbourne", "Pacific/Guam", "Pacific/Auckland", "Pacific/Fiji",
}

// Browsers still report the former names of some zones.
var renamed = map[string]string{
	"Asia/Saigon": "Asia/Ho_Chi_Minh", "Asia/Calcutta": "Asia/Kolkata", "Asia/Katmandu": "Asia/Kathmandu", "Asia/Rangoon": "Asia/Yangon",
	"Europe/Kiev": "Europe/Kyiv", "America/Buenos_Aires": "America/Argentina/Buenos_Aires", "Etc/UTC": "UTC", "Etc/GMT": "UTC", "GMT": "UTC",
}

var zones sync.Map // name -> *time.Location; only names that exist get in

// LoadZone finds a zone by its IANA name, such as "Asia/Tokyo", and returns nil for
// anything else. "Local" would be the zone of the server.
func LoadZone(name string) *time.Location {
	if n, ok := renamed[name]; ok {
		name = n
	}
	if l, ok := zones.Load(name); ok {
		return l.(*time.Location)
	}
	if name == "" || name == "Local" || len(name) > 40 {
		return nil
	}
	l, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	zones.Store(name, l)
	return l
}

// ZoneLabel names a zone for people: "Ho Chi Minh, GMT+7".
func ZoneLabel(l *time.Location) string {
	name := l.String()
	if name == "UTC" {
		return name
	}
	return strings.ReplaceAll(name[strings.LastIndexByte(name, '/')+1:], "_", " ") + ", " + gmt(l)
}

// gmt is the current distance to UTC, which moves with daylight saving time.
func gmt(l *time.Location) string {
	_, s := Now().In(l).Zone()
	if s == 0 {
		return "GMT"
	}
	sign := '+'
	if s < 0 {
		sign, s = '-', -s
	}
	if m := s / 60 % 60; m != 0 {
		return fmt.Sprintf("GMT%c%d:%02d", sign, s/3600, m)
	}
	return fmt.Sprintf("GMT%c%d", sign, s/3600)
}

// ZoneChoices lists the zones from west to east, with extra added if it is missing.
func ZoneChoices(extra string) []*time.Location {
	out := []*time.Location{}
	for _, name := range Zones {
		out = append(out, LoadZone(name))
	}
	if l := LoadZone(extra); l != nil && !slices.Contains(Zones, l.String()) {
		out = append(out, l)
	}
	now := Now()
	slices.SortStableFunc(out, func(a, b *time.Location) int {
		_, x := now.In(a).Zone()
		_, y := now.In(b).Zone()
		return x - y
	})
	return out
}

// Zone is the zone in which the user reads times, also those in emails.
func (u *User) Zone() *time.Location {
	if u != nil {
		if l := LoadZone(u.Timezone); l != nil {
			return l
		}
	}
	return HomeZone
}

// MonthStart is the first moment of the month of t in the home zone, moved by some
// months. It returns UTC, because the database compares times as text.
func MonthStart(t time.Time, months int) time.Time {
	t = t.In(HomeZone)
	return time.Date(t.Year(), t.Month()+time.Month(months), 1, 0, 0, 0, 0, HomeZone).UTC()
}

// MonthOf and DayOf are the keys of the monthly and daily reports.
func MonthOf(t time.Time) string { return t.In(HomeZone).Format("2006-01") }
func DayOf(t time.Time) string   { return t.In(HomeZone).Format(time.DateOnly) }

// Days turns two dates chosen by a reader in a zone into the UTC moments at which
// the first day starts and the last one is over. A missing or wrong date gives nil.
func Days(from, to string, zone *time.Location) (start, end *time.Time) {
	if t, err := time.ParseInLocation(time.DateOnly, from, zone); err == nil {
		start = Ptr(t.UTC())
	}
	if t, err := time.ParseInLocation(time.DateOnly, to, zone); err == nil {
		end = Ptr(t.AddDate(0, 0, 1).UTC())
	}
	return
}
