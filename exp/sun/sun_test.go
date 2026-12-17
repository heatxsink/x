package sun

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"testing"
	"time"
)

// referenceCase is one day from testdata/reference.json: solstices,
// equinoxes and the 2027 US DST dates for nine cities, 60 random places
// and dates, and polar and high-latitude twilight cases.
type referenceCase struct {
	Lat     float64         `json:"lat"`
	Lng     float64         `json:"lng"`
	Date    string          `json:"date"` // a UTC calendar date
	Results json.RawMessage `json:"results"`
}

func loadReferences(t *testing.T) []referenceCase {
	t.Helper()
	b, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []referenceCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) < 100 {
		t.Fatalf("only %d cases in testdata/reference.json", len(f.Cases))
	}
	return f.Cases
}

// Every field of every reference, to the second, including the
// 1970-01-01 placeholders.
func TestMatchesReference(t *testing.T) {
	for _, tc := range loadReferences(t) {
		d, err := time.Parse("2006-01-02", tc.Date)
		if err != nil {
			t.Fatal(err)
		}
		got, err := On(d, tc.Lat, tc.Lng)
		if err != nil {
			t.Errorf("On(%s, %v, %v): %v", tc.Date, tc.Lat, tc.Lng, err)
			continue
		}
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var gotFields, wantFields map[string]any
		if err := json.Unmarshal(b, &gotFields); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(tc.Results, &wantFields); err != nil {
			t.Fatal(err)
		}
		for k, want := range wantFields {
			if !reflect.DeepEqual(gotFields[k], want) {
				t.Errorf("On(%s, %v, %v).%s = %v; want %v", tc.Date, tc.Lat, tc.Lng, k, gotFields[k], want)
			}
		}
		if len(gotFields) != len(wantFields) {
			t.Errorf("fields = %d; want %d", len(gotFields), len(wantFields))
		}
	}
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return loc
}

// The day is a local calendar date and results come back in its location.
func TestOnLocalDate(t *testing.T) {
	for _, tc := range []struct {
		zone            string
		lat, lng        float64
		date            string
		sunrise, sunset string // reference, RFC 3339
	}{
		{"America/Los_Angeles", 37.7793, -122.4193, "2026-12-21", "2026-12-21T15:21:27Z", "2026-12-22T00:54:21Z"},
		{"Asia/Tokyo", 35.6762, 139.6503, "2026-12-21", "2026-12-20T21:46:59Z", "2026-12-21T07:31:33Z"},
		{"Pacific/Auckland", -36.8485, 174.7633, "2026-12-21", "2026-12-20T16:58:00Z", "2026-12-21T07:39:31Z"},
		{"Pacific/Honolulu", 21.3069, -157.8583, "2026-12-21", "2026-12-21T17:04:36Z", "2026-12-22T03:54:49Z"},
	} {
		loc := mustZone(t, tc.zone)
		d, err := time.ParseInLocation("2006-01-02", tc.date, loc)
		if err != nil {
			t.Fatal(err)
		}
		got, err := On(d, tc.lat, tc.lng)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range []struct {
			got  time.Time
			want string
		}{{got.Sunrise(), tc.sunrise}, {got.Sunset(), tc.sunset}} {
			want, _ := time.Parse(time.RFC3339, ev.want)
			if !ev.got.Equal(want) {
				t.Errorf("%s: %s; want %s", tc.zone, ev.got, want.In(loc))
			}
			if ev.got.Location() != loc {
				t.Errorf("%s: location %s", tc.zone, ev.got.Location())
			}
			if ev.got.Format("2006-01-02") != tc.date {
				t.Errorf("%s: %s not on %s", tc.zone, ev.got, tc.date)
			}
		}
		if got.SolarNoon.Location() != loc {
			t.Errorf("%s: solar noon location %s", tc.zone, got.SolarNoon.Location())
		}
	}
}

func TestSpansAndDayLength(t *testing.T) {
	la := mustZone(t, "America/Los_Angeles")
	got, err := On(time.Date(2027, 6, 21, 0, 0, 0, 0, la), 37.7793, -122.4193)
	if err != nil {
		t.Fatal(err)
	}
	// Each wider twilight starts earlier and ends later; noon is between.
	spans := []Span{got.AstronomicalTwilight, got.NauticalTwilight, got.CivilTwilight, got.Sun}
	for i, s := range spans {
		if s.Crossing != Crosses {
			t.Fatalf("span %d crossing = %s", i, s.Crossing)
		}
		if !s.Begin.Before(got.SolarNoon) || !got.SolarNoon.Before(s.End) {
			t.Errorf("span %d %s..%s doesn't contain noon %s", i, s.Begin, s.End, got.SolarNoon)
		}
		if i > 0 && (!spans[i-1].Begin.Before(s.Begin) || !s.End.Before(spans[i-1].End)) {
			t.Errorf("span %d not inside span %d", i, i-1)
		}
	}
	if got.DayLength != got.Sunset().Sub(got.Sunrise()) || got.DayLength < 14*time.Hour {
		t.Errorf("day length = %s", got.DayLength)
	}
}

func TestPolar(t *testing.T) {
	oslo := mustZone(t, "Europe/Oslo")
	const lat, lng = 69.6492, 18.9553 // Tromso

	night, err := On(time.Date(2026, 12, 21, 0, 0, 0, 0, oslo), lat, lng)
	if err != nil {
		t.Fatal(err)
	}
	if night.Sun.Crossing != AlwaysBelow || !night.Sunrise().IsZero() || night.DayLength != 0 {
		t.Errorf("polar night sun = %+v, day length %s", night.Sun, night.DayLength)
	}
	if night.CivilTwilight.Crossing != Crosses {
		t.Errorf("polar night civil twilight = %s; want crosses", night.CivilTwilight.Crossing)
	}

	summer, err := On(time.Date(2027, 6, 21, 0, 0, 0, 0, oslo), lat, lng)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Span{"sun": summer.Sun, "civil": summer.CivilTwilight, "astronomical": summer.AstronomicalTwilight} {
		if s.Crossing != AlwaysAbove || !s.Begin.IsZero() || !s.End.IsZero() {
			t.Errorf("midnight sun %s = %+v", name, s)
		}
	}
	if summer.DayLength != 24*time.Hour {
		t.Errorf("midnight sun day length = %s; want 24h", summer.DayLength)
	}
	// JSON keeps day_length 0 whenever the sun doesn't cross the horizon.
	for name, ts := range map[string]Times{"midnight sun": summer, "polar night": night} {
		b, err := json.Marshal(ts)
		if err != nil {
			t.Fatal(err)
		}
		var fields struct {
			DayLength *int64 `json:"day_length"`
		}
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		if fields.DayLength == nil || *fields.DayLength != 0 {
			t.Errorf("%s day_length = %v; want 0", name, fields.DayLength)
		}
	}
	if summer.SolarNoon.IsZero() {
		t.Error("solar noon is zero")
	}
}

func TestCrossingString(t *testing.T) {
	for c, want := range map[Crossing]string{Crosses: "crosses", AlwaysAbove: "always above", AlwaysBelow: "always below", Crossing(9): "unknown"} {
		if c.String() != want {
			t.Errorf("%d.String() = %q; want %q", int(c), c.String(), want)
		}
	}
}

func TestCoordinates(t *testing.T) {
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range [][2]float64{{91, 0}, {-91, 0}, {0, 181}, {0, -181}, {math.NaN(), 0}, {0, math.NaN()}} {
		if _, err := On(day, c[0], c[1]); !errors.Is(err, ErrCoordinates) {
			t.Errorf("On(%v, %v) err = %v; want ErrCoordinates", c[0], c[1], err)
		}
	}
	for _, c := range [][2]float64{{0, 180}, {0, -180}, {90, 0}, {-90, 0}} {
		if _, err := On(day, c[0], c[1]); err != nil {
			t.Errorf("On(%v, %v) err = %v; want nil", c[0], c[1], err)
		}
	}
}

// The time of day only selects the calendar date.
func TestIgnoresTimeOfDay(t *testing.T) {
	la := mustZone(t, "America/Los_Angeles")
	a, err := On(time.Date(2027, 3, 14, 0, 0, 0, 0, la), 37.7793, -122.4193)
	if err != nil {
		t.Fatal(err)
	}
	b, err := On(time.Date(2027, 3, 14, 23, 59, 59, 0, la), 37.7793, -122.4193)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("midnight %+v vs late %+v", a, b)
	}
	// DST starts that morning: sunset is reported in PDT.
	if name, _ := a.Sunset().Zone(); name != "PDT" {
		t.Errorf("sunset zone = %s; want PDT", name)
	}
}

// A zone far from its meridian still gets the solar day whose noon is on
// the requested local date (Kiribati's Line Islands: UTC+14 at 157 W).
func TestZoneFarFromMeridian(t *testing.T) {
	kiri := mustZone(t, "Pacific/Kiritimati")
	got, err := On(time.Date(2027, 3, 20, 0, 0, 0, 0, kiri), 1.87, -157.43)
	if err != nil {
		t.Fatal(err)
	}
	for _, ts := range []time.Time{got.Sunrise(), got.SolarNoon, got.Sunset()} {
		if ts.Format("2006-01-02") != "2027-03-20" {
			t.Errorf("%s not on 2027-03-20", ts)
		}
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
