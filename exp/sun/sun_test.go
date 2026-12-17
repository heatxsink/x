package sun

import (
	"errors"
	"math"
	"testing"
	"time"
)

// Reference times from api.sunrise-sunset.org (formatted=0), fetched
// 2026-12-16: solstices, equinoxes and the 2027 US DST change dates, in
// both hemispheres, on the equator, near the date line and in the Arctic.
var references = []struct {
	place, zone     string
	lat, lng        float64
	date            string // calendar date in zone
	sunrise, sunset string // RFC 3339
}{
	{"San Francisco", "America/Los_Angeles", 37.7793, -122.4193, "2026-12-21", "2026-12-21T15:21:27+00:00", "2026-12-22T00:54:21+00:00"},
	{"San Francisco", "America/Los_Angeles", 37.7793, -122.4193, "2027-03-20", "2027-03-20T14:12:48+00:00", "2027-03-21T02:21:23+00:00"},
	{"San Francisco", "America/Los_Angeles", 37.7793, -122.4193, "2027-06-21", "2027-06-21T12:48:01+00:00", "2027-06-22T03:35:01+00:00"},
	{"San Francisco", "America/Los_Angeles", 37.7793, -122.4193, "2027-09-22", "2027-09-22T13:57:34+00:00", "2027-09-23T02:07:08+00:00"},
	{"San Francisco", "America/Los_Angeles", 37.7793, -122.4193, "2027-03-14", "2027-03-14T14:21:52+00:00", "2027-03-15T02:15:46+00:00"},
	{"San Francisco", "America/Los_Angeles", 37.7793, -122.4193, "2027-11-07", "2027-11-07T14:41:27+00:00", "2027-11-08T01:05:15+00:00"},
	{"London", "Europe/London", 51.5074, -0.1278, "2026-12-21", "2026-12-21T08:03:37+00:00", "2026-12-21T15:53:31+00:00"},
	{"London", "Europe/London", 51.5074, -0.1278, "2027-03-20", "2027-03-20T06:03:15+00:00", "2027-03-20T18:12:48+00:00"},
	{"London", "Europe/London", 51.5074, -0.1278, "2027-06-21", "2027-06-21T03:43:01+00:00", "2027-06-21T20:21:33+00:00"},
	{"London", "Europe/London", 51.5074, -0.1278, "2027-09-22", "2027-09-22T05:46:23+00:00", "2027-09-22T18:00:13+00:00"},
	{"London", "Europe/London", 51.5074, -0.1278, "2027-03-14", "2027-03-14T06:16:54+00:00", "2027-03-14T18:02:36+00:00"},
	{"London", "Europe/London", 51.5074, -0.1278, "2027-11-07", "2027-11-07T07:04:18+00:00", "2027-11-07T16:24:02+00:00"},
	{"Tokyo", "Asia/Tokyo", 35.6762, 139.6503, "2026-12-21", "2026-12-20T21:46:59+00:00", "2026-12-21T07:31:33+00:00"},
	{"Tokyo", "Asia/Tokyo", 35.6762, 139.6503, "2027-03-20", "2027-03-19T20:45:41+00:00", "2027-03-20T08:52:23+00:00"},
	{"Tokyo", "Asia/Tokyo", 35.6762, 139.6503, "2027-06-21", "2027-06-20T19:25:46+00:00", "2027-06-21T10:00:24+00:00"},
	{"Tokyo", "Asia/Tokyo", 35.6762, 139.6503, "2027-09-22", "2027-09-21T20:28:53+00:00", "2027-09-22T08:39:46+00:00"},
	{"Tokyo", "Asia/Tokyo", 35.6762, 139.6503, "2027-03-14", "2027-03-13T20:54:12+00:00", "2027-03-14T08:47:17+00:00"},
	{"Tokyo", "Asia/Tokyo", 35.6762, 139.6503, "2027-11-07", "2027-11-06T21:08:39+00:00", "2027-11-07T07:41:25+00:00"},
	{"Sydney", "Australia/Sydney", -33.8688, 151.2093, "2026-12-21", "2026-12-20T18:40:40+00:00", "2026-12-21T09:05:22+00:00"},
	{"Sydney", "Australia/Sydney", -33.8688, 151.2093, "2027-03-20", "2027-03-19T19:57:53+00:00", "2027-03-20T08:07:43+00:00"},
	{"Sydney", "Australia/Sydney", -33.8688, 151.2093, "2027-06-21", "2027-06-20T20:59:52+00:00", "2027-06-21T06:53:49+00:00"},
	{"Sydney", "Australia/Sydney", -33.8688, 151.2093, "2027-09-22", "2027-09-21T19:45:14+00:00", "2027-09-22T07:50:58+00:00"},
	{"Sydney", "Australia/Sydney", -33.8688, 151.2093, "2027-03-14", "2027-03-13T19:53:13+00:00", "2027-03-14T08:15:49+00:00"},
	{"Sydney", "Australia/Sydney", -33.8688, 151.2093, "2027-11-07", "2027-11-06T18:49:33+00:00", "2027-11-07T08:28:02+00:00"},
	{"Quito", "America/Guayaquil", -0.1807, -78.4678, "2026-12-21", "2026-12-21T11:08:00+00:00", "2026-12-21T23:16:04+00:00"},
	{"Quito", "America/Guayaquil", -0.1807, -78.4678, "2027-03-20", "2027-03-20T11:17:55+00:00", "2027-03-20T23:24:44+00:00"},
	{"Quito", "America/Guayaquil", -0.1807, -78.4678, "2027-06-21", "2027-06-21T11:12:19+00:00", "2027-06-21T23:19:04+00:00"},
	{"Quito", "America/Guayaquil", -0.1807, -78.4678, "2027-09-22", "2027-09-22T11:03:11+00:00", "2027-09-22T23:09:59+00:00"},
	{"Quito", "America/Guayaquil", -0.1807, -78.4678, "2027-03-14", "2027-03-14T11:19:36+00:00", "2027-03-14T23:26:29+00:00"},
	{"Quito", "America/Guayaquil", -0.1807, -78.4678, "2027-11-07", "2027-11-07T10:53:46+00:00", "2027-11-07T23:01:18+00:00"},
	{"Reykjavik", "Atlantic/Reykjavik", 64.1466, -21.9426, "2026-12-21", "2026-12-21T11:21:55+00:00", "2026-12-21T15:29:48+00:00"},
	{"Reykjavik", "Atlantic/Reykjavik", 64.1466, -21.9426, "2027-03-20", "2027-03-20T07:28:24+00:00", "2027-03-20T19:42:08+00:00"},
	{"Reykjavik", "Atlantic/Reykjavik", 64.1466, -21.9426, "2027-06-21", "2027-06-21T02:54:54+00:00", "2027-06-22T00:04:12+00:00"},
	{"Reykjavik", "Atlantic/Reykjavik", 64.1466, -21.9426, "2027-09-22", "2027-09-22T07:10:33+00:00", "2027-09-22T19:30:32+00:00"},
	{"Reykjavik", "Atlantic/Reykjavik", 64.1466, -21.9426, "2027-03-14", "2027-03-14T07:49:42+00:00", "2027-03-14T19:24:16+00:00"},
	{"Reykjavik", "Atlantic/Reykjavik", 64.1466, -21.9426, "2027-11-07", "2027-11-07T09:29:56+00:00", "2027-11-07T16:52:56+00:00"},
	{"Auckland", "Pacific/Auckland", -36.8485, 174.7633, "2026-12-21", "2026-12-20T16:58:00+00:00", "2026-12-21T07:39:31+00:00"},
	{"Auckland", "Pacific/Auckland", -36.8485, 174.7633, "2027-03-20", "2027-03-19T18:23:22+00:00", "2027-03-20T06:33:51+00:00"},
	{"Auckland", "Pacific/Auckland", -36.8485, 174.7633, "2027-06-21", "2027-06-20T19:33:35+00:00", "2027-06-21T05:11:38+00:00"},
	{"Auckland", "Pacific/Auckland", -36.8485, 174.7633, "2027-09-22", "2027-09-21T18:11:06+00:00", "2027-09-22T06:16:43+00:00"},
	{"Auckland", "Pacific/Auckland", -36.8485, 174.7633, "2027-03-14", "2027-03-13T18:17:57+00:00", "2027-03-14T06:42:41+00:00"},
	{"Auckland", "Pacific/Auckland", -36.8485, 174.7633, "2027-11-07", "2027-11-06T17:09:54+00:00", "2027-11-07T06:59:15+00:00"},
	{"Honolulu", "Pacific/Honolulu", 21.3069, -157.8583, "2026-12-21", "2026-12-21T17:04:36+00:00", "2026-12-22T03:54:49+00:00"},
	{"Honolulu", "Pacific/Honolulu", 21.3069, -157.8583, "2027-03-20", "2027-03-20T16:35:07+00:00", "2027-03-21T04:42:32+00:00"},
	{"Honolulu", "Pacific/Honolulu", 21.3069, -157.8583, "2027-06-21", "2027-06-21T15:50:21+00:00", "2027-06-22T05:16:15+00:00"},
	{"Honolulu", "Pacific/Honolulu", 21.3069, -157.8583, "2027-09-22", "2027-09-22T16:20:14+00:00", "2027-09-23T04:27:54+00:00"},
	{"Honolulu", "Pacific/Honolulu", 21.3069, -157.8583, "2027-03-14", "2027-03-14T16:40:32+00:00", "2027-03-15T04:40:34+00:00"},
	{"Honolulu", "Pacific/Honolulu", 21.3069, -157.8583, "2027-11-07", "2027-11-07T16:37:40+00:00", "2027-11-08T03:52:33+00:00"},
	{"Tromso", "Europe/Oslo", 69.6492, 18.9553, "2027-03-20", "2027-03-20T04:43:38+00:00", "2027-03-20T16:59:48+00:00"},
	{"Tromso", "Europe/Oslo", 69.6492, 18.9553, "2027-09-22", "2027-09-22T04:23:52+00:00", "2027-09-22T16:50:07+00:00"},
	{"Tromso", "Europe/Oslo", 69.6492, 18.9553, "2027-03-14", "2027-03-14T05:10:57+00:00", "2027-03-14T16:35:55+00:00"},
	{"Tromso", "Europe/Oslo", 69.6492, 18.9553, "2027-11-07", "2027-11-07T07:39:36+00:00", "2027-11-07T13:16:04+00:00"},
}

// tolerance against the reference by latitude. Mid-latitudes agree to
// well inside a minute (worst seen: 40 s, London); above 60 degrees the
// sun crosses the horizon at a shallow angle, so small model differences
// stretch into minutes (worst seen: 80 s, Tromso).
func tolerance(lat float64) time.Duration {
	if math.Abs(lat) < 60 {
		return 60 * time.Second
	}
	return 2 * time.Minute
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return loc
}

func TestOnMatchesReference(t *testing.T) {
	for _, tc := range references {
		t.Run(tc.place+"/"+tc.date, func(t *testing.T) {
			loc := mustZone(t, tc.zone)
			d, err := time.ParseInLocation("2006-01-02", tc.date, loc)
			if err != nil {
				t.Fatal(err)
			}
			got, err := On(d, tc.lat, tc.lng)
			if err != nil {
				t.Fatalf("On: %v", err)
			}
			for _, ev := range []struct {
				name string
				got  time.Time
				want string
			}{{"sunrise", got.Sunrise, tc.sunrise}, {"sunset", got.Sunset, tc.sunset}} {
				want, err := time.Parse(time.RFC3339, ev.want)
				if err != nil {
					t.Fatal(err)
				}
				if diff := ev.got.Sub(want); diff > tolerance(tc.lat) || diff < -tolerance(tc.lat) {
					t.Errorf("%s = %s; want %s (off by %s)", ev.name, ev.got.Format(time.RFC3339), want.In(loc).Format(time.RFC3339), diff)
				}
				if ev.got.Location() != loc {
					t.Errorf("%s location = %s; want %s", ev.name, ev.got.Location(), loc)
				}
				// Same local date as the reference (Reykjavik's June sunset is
				// after midnight, on the next date).
				if g, w := ev.got.Format("2006-01-02"), want.In(loc).Format("2006-01-02"); g != w {
					t.Errorf("%s on %s; want %s", ev.name, g, w)
				}
			}
		})
	}
}

func TestOnPolar(t *testing.T) {
	oslo := mustZone(t, "Europe/Oslo")
	const lat, lng = 69.6492, 18.9553 // Tromso
	if _, err := On(time.Date(2026, 12, 21, 0, 0, 0, 0, oslo), lat, lng); !errors.Is(err, ErrPolarNight) {
		t.Errorf("winter solstice err = %v; want ErrPolarNight", err)
	}
	if _, err := On(time.Date(2027, 6, 21, 0, 0, 0, 0, oslo), lat, lng); !errors.Is(err, ErrMidnightSun) {
		t.Errorf("summer solstice err = %v; want ErrMidnightSun", err)
	}
	// Southern hemisphere is the mirror image.
	if _, err := On(time.Date(2027, 6, 21, 0, 0, 0, 0, time.UTC), -77.85, 166.67); !errors.Is(err, ErrPolarNight) {
		t.Errorf("McMurdo June err = %v; want ErrPolarNight", err)
	}
}

func TestOnCoordinates(t *testing.T) {
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range [][2]float64{{91, 0}, {-91, 0}, {0, 181}, {0, -181}, {math.NaN(), 0}, {0, math.NaN()}} {
		if _, err := On(day, c[0], c[1]); !errors.Is(err, ErrCoordinates) {
			t.Errorf("On(%v, %v) err = %v; want ErrCoordinates", c[0], c[1], err)
		}
	}
	for _, c := range [][2]float64{{0, 180}, {0, -180}, {37.7793, -122.4193}} {
		if _, err := On(day, c[0], c[1]); err != nil {
			t.Errorf("On(%v, %v) err = %v; want nil", c[0], c[1], err)
		}
	}
}

// The time of day and zone of the argument only select the calendar date.
func TestOnIgnoresTimeOfDay(t *testing.T) {
	la := mustZone(t, "America/Los_Angeles")
	const lat, lng = 37.7793, -122.4193
	a, err := On(time.Date(2027, 3, 14, 0, 0, 0, 0, la), lat, lng)
	if err != nil {
		t.Fatal(err)
	}
	b, err := On(time.Date(2027, 3, 14, 23, 59, 59, 0, la), lat, lng)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Sunrise.Equal(b.Sunrise) || !a.Sunset.Equal(b.Sunset) {
		t.Errorf("midnight %v vs late %v", a, b)
	}
	// DST starts that morning: sunset is reported in PDT.
	if name, _ := a.Sunset.Zone(); name != "PDT" {
		t.Errorf("sunset zone = %s; want PDT", name)
	}
}

// A zone far from its meridian still gets the solar day whose noon is on
// the requested local date (Kiribati's Line Islands are UTC+14 at about
// 157 W).
func TestOnZoneFarFromMeridian(t *testing.T) {
	kiri := mustZone(t, "Pacific/Kiritimati")
	day := time.Date(2027, 3, 20, 0, 0, 0, 0, kiri)
	got, err := On(day, 1.87, -157.43)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sunrise.Format("2006-01-02") != "2027-03-20" || got.Sunset.Format("2006-01-02") != "2027-03-20" {
		t.Errorf("got %s / %s; want both on 2027-03-20", got.Sunrise, got.Sunset)
	}
	if !got.Sunrise.Before(got.Sunset) {
		t.Errorf("sunrise %s not before sunset %s", got.Sunrise, got.Sunset)
	}
}

func BenchmarkOn(b *testing.B) {
	day := time.Date(2027, 6, 21, 0, 0, 0, 0, time.UTC)
	for b.Loop() {
		if _, err := On(day, 37.7793, -122.4193); err != nil {
			b.Fatal(err)
		}
	}
}
