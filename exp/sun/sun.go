// Package sun computes sunrise, sunset, solar noon, day length and the
// civil, nautical and astronomical twilights for a date, latitude and
// longitude, with no network access.
//
// The events are defined as:
//
//   - sunrise and sunset: the sun's upper limb 35 arc minutes below the
//     horizon (standard refraction);
//   - civil, nautical and astronomical twilight: the sun's center 6, 12
//     and 18 degrees below the horizon;
//   - solar noon: the sun's transit of the meridian;
//
// with the sun's position computed once, at local mean noon, from a
// low-precision orbital model of the sun, and every time truncated to
// whole seconds. Times.MarshalJSON writes the events as a flat JSON
// object (see its documentation).
//
// The orbital model and the rise/set method are Paul Schlyter's
// public-domain sunrise/sunset algorithm.
package sun

import (
	"encoding/json"
	"errors"
	"math"
	"time"
)

// ErrCoordinates means latitude or longitude is out of range or NaN.
var ErrCoordinates = errors.New("sun: latitude must be within [-90, 90] and longitude within [-180, 180]")

// Altitudes of the events, in degrees. Sunrise and sunset measure the
// sun's upper limb; the twilights measure its center.
const (
	altitudeSunrise      = -35.0 / 60
	altitudeCivil        = -6.0
	altitudeNautical     = -12.0
	altitudeAstronomical = -18.0
)

// Sines of the twilight altitudes, computed once.
var (
	sinCivil        = sind(altitudeCivil)
	sinNautical     = sind(altitudeNautical)
	sinAstronomical = sind(altitudeAstronomical)
)

// epoch is day zero of the orbital model, 2000 Jan 0.0 UT (1999-12-31T00:00Z).
var epoch = time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)

// Crossing says whether the sun crosses an altitude on a given day.
type Crossing int

const (
	// Crosses means the sun rises above and sets below the altitude;
	// Span.Begin and Span.End are set.
	Crosses Crossing = iota
	// AlwaysAbove means the sun stays above the altitude all day (for
	// sunrise and sunset: the midnight sun).
	AlwaysAbove
	// AlwaysBelow means the sun stays below the altitude all day (for
	// sunrise and sunset: the polar night).
	AlwaysBelow
)

func (c Crossing) String() string {
	switch c {
	case Crosses:
		return "crosses"
	case AlwaysAbove:
		return "always above"
	case AlwaysBelow:
		return "always below"
	}
	return "unknown"
}

// Span is the part of the day the sun is above one altitude: Begin is when
// it rises through it and End when it sets through it. Both are zero
// unless Crossing is Crosses.
type Span struct {
	Begin, End time.Time
	Crossing   Crossing
}

// Times is one day's sun events, in the location of the day passed to On.
type Times struct {
	// Sun is sunrise (Begin) to sunset (End).
	Sun Span
	// CivilTwilight, NauticalTwilight and AstronomicalTwilight run from
	// morning twilight's start (Begin) to evening twilight's end (End).
	CivilTwilight        Span
	NauticalTwilight     Span
	AstronomicalTwilight Span
	// SolarNoon is when the sun crosses the meridian (highest in the sky).
	SolarNoon time.Time
	// DayLength is sunset minus sunrise: 24 hours during the midnight
	// sun (Sun.Crossing AlwaysAbove) and zero during the polar night.
	DayLength time.Duration
}

// Sunrise is t.Sun.Begin: zero during a polar night or midnight sun.
func (t Times) Sunrise() time.Time { return t.Sun.Begin }

// Sunset is t.Sun.End: zero during a polar night or midnight sun.
func (t Times) Sunset() time.Time { return t.Sun.End }

// On returns the sun's events for the calendar date of day, as read in
// day's location, at the given latitude and longitude in decimal degrees
// (north and east positive). The returned times are in day's location and
// whole seconds.
//
// The day is the solar day whose noon falls on that calendar date, so in
// a time zone far from its meridian an event can land on the neighboring
// date. The only error is ErrCoordinates; a sun that doesn't cross an
// altitude is reported by that span's Crossing.
func On(day time.Time, latitude, longitude float64) (Times, error) {
	if math.IsNaN(latitude) || math.IsNaN(longitude) ||
		latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 {
		return Times{}, ErrCoordinates
	}
	loc := day.Location()
	base := utcBase(day, longitude).Unix()

	// Days since the epoch at local mean noon.
	d := float64(base-epoch.Unix())/86400 + 0.5 - longitude/360
	sidtime := revolution(gmst0(d) + 180 + longitude)
	ra, decl, r := sunRADec(d)
	south := 12 - rev180(sidtime-ra)/15 // UT hours of the sun's transit

	// The latitude and declination terms are the same for every span.
	sinLatDecl := sind(latitude) * sind(decl)
	cosLatDecl := cosd(latitude) * cosd(decl)
	span := func(sinAlt float64) Span {
		cost := (sinAlt - sinLatDecl) / cosLatDecl
		switch {
		case cost >= 1:
			return Span{Crossing: AlwaysBelow}
		case cost <= -1:
			return Span{Crossing: AlwaysAbove}
		}
		half := acosd(cost) / 15 // hours from transit to rise or set
		return Span{Begin: at(base, south-half).In(loc), End: at(base, south+half).In(loc)}
	}

	t := Times{
		Sun:                  span(sind(altitudeSunrise - 0.2666/r)), // upper limb: subtract the apparent radius
		CivilTwilight:        span(sinCivil),
		NauticalTwilight:     span(sinNautical),
		AstronomicalTwilight: span(sinAstronomical),
		SolarNoon:            at(base, south).In(loc),
	}
	switch t.Sun.Crossing {
	case Crosses:
		t.DayLength = t.Sun.End.Sub(t.Sun.Begin)
	case AlwaysAbove:
		t.DayLength = 24 * time.Hour
	}
	return t, nil
}

// MarshalJSON writes t as a flat object with the keys sunrise, sunset,
// solar_noon, day_length and {civil,nautical,astronomical}_twilight_{begin,end}:
// RFC 3339 times in UTC, day_length in seconds (0 whenever the sun
// doesn't cross the horizon, midnight sun included), and for a span the sun
// doesn't cross, 1970-01-01T00:00:00+00:00 when the sun stays below it and
// 1970-01-01T00:00:01+00:00 when it stays above.
func (t Times) MarshalJSON() ([]byte, error) {
	type results struct {
		Sunrise                   string `json:"sunrise"`
		Sunset                    string `json:"sunset"`
		SolarNoon                 string `json:"solar_noon"`
		DayLength                 int64  `json:"day_length"`
		CivilTwilightBegin        string `json:"civil_twilight_begin"`
		CivilTwilightEnd          string `json:"civil_twilight_end"`
		NauticalTwilightBegin     string `json:"nautical_twilight_begin"`
		NauticalTwilightEnd       string `json:"nautical_twilight_end"`
		AstronomicalTwilightBegin string `json:"astronomical_twilight_begin"`
		AstronomicalTwilightEnd   string `json:"astronomical_twilight_end"`
	}
	sunrise, sunset := jsonTimes(t.Sun)
	civilBegin, civilEnd := jsonTimes(t.CivilTwilight)
	nauticalBegin, nauticalEnd := jsonTimes(t.NauticalTwilight)
	astroBegin, astroEnd := jsonTimes(t.AstronomicalTwilight)
	return json.Marshal(results{
		Sunrise:                   sunrise,
		Sunset:                    sunset,
		SolarNoon:                 jsonTime(t.SolarNoon),
		DayLength:                 jsonDayLength(t),
		CivilTwilightBegin:        civilBegin,
		CivilTwilightEnd:          civilEnd,
		NauticalTwilightBegin:     nauticalBegin,
		NauticalTwilightEnd:       nauticalEnd,
		AstronomicalTwilightBegin: astroBegin,
		AstronomicalTwilightEnd:   astroEnd,
	})
}

// jsonDayLength is t.DayLength in seconds, or 0 when the sun doesn't
// cross the horizon.
func jsonDayLength(t Times) int64 {
	if t.Sun.Crossing != Crosses {
		return 0
	}
	return int64(t.DayLength / time.Second)
}

// jsonTimes is a span's begin and end as MarshalJSON writes them.
func jsonTimes(s Span) (begin, end string) {
	switch s.Crossing {
	case AlwaysBelow:
		v := jsonTime(time.Unix(0, 0))
		return v, v
	case AlwaysAbove:
		v := jsonTime(time.Unix(1, 0))
		return v, v
	}
	return jsonTime(s.Begin), jsonTime(s.End)
}

func jsonTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05-07:00") }

// at is hours after base (Unix seconds), truncated to whole seconds.
func at(base int64, hours float64) time.Time {
	return time.Unix(base+int64(math.Floor(hours*3600)), 0)
}

// utcBase picks the UTC midnight whose solar noon at longitude falls on
// day's calendar date in day's location. For most places that is UTC
// midnight of the same date; zones far from their meridian need the
// neighboring one.
func utcBase(day time.Time, longitude float64) time.Time {
	y, m, d := day.Date()
	loc := day.Location()
	want := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	for _, offset := range [...]time.Duration{0, -24 * time.Hour, 24 * time.Hour} {
		base := want.Add(offset) // UTC: every day is 24 hours
		noon := base.Add(time.Duration((720 - 4*longitude) * float64(time.Minute)))
		ny, nm, nd := noon.In(loc).Date()
		if ny == y && nm == m && nd == d {
			return base
		}
	}
	return want
}

const radeg = 180 / math.Pi

func sind(x float64) float64      { return math.Sin(x / radeg) }
func cosd(x float64) float64      { return math.Cos(x / radeg) }
func acosd(x float64) float64     { return radeg * math.Acos(x) }
func atan2d(y, x float64) float64 { return radeg * math.Atan2(y, x) }

// sincosd is sind and cosd of the same angle in one call.
func sincosd(x float64) (sin, cos float64) { return math.Sincos(x / radeg) }

// revolution reduces an angle to [0, 360).
func revolution(x float64) float64 { return x - 360*math.Floor(x/360) }

// rev180 reduces an angle to [-180, 180).
func rev180(x float64) float64 { return x - 360*math.Floor(x/360+0.5) }

// gmst0 is Greenwich mean sidereal time at 0h UT, in degrees.
func gmst0(d float64) float64 {
	return revolution((180 + 356.0470 + 282.9404) + (0.9856002585+4.70935e-5)*d)
}

// sunPos returns the sun's ecliptic longitude (degrees) and distance (AU).
func sunPos(d float64) (lon, r float64) {
	m := revolution(356.0470 + 0.9856002585*d) // mean anomaly
	w := 282.9404 + 4.70935e-5*d               // argument of perihelion
	e := 0.016709 - 1.151e-9*d                 // eccentricity
	sinM, cosM := sincosd(m)
	ea := m + e*radeg*sinM*(1+e*cosM) // eccentric anomaly
	sinEA, cosEA := sincosd(ea)
	x := cosEA - e
	y := math.Sqrt(1-e*e) * sinEA
	r = math.Sqrt(x*x + y*y)
	lon = atan2d(y, x) + w
	if lon >= 360 {
		lon -= 360
	}
	return lon, r
}

// sunRADec returns the sun's right ascension and declination (degrees)
// and distance (AU).
func sunRADec(d float64) (ra, decl, r float64) {
	lon, r := sunPos(d)
	sinLon, cosLon := sincosd(lon)
	x := r * cosLon
	y := r * sinLon
	sinObl, cosObl := sincosd(23.4393 - 3.563e-7*d) // obliquity of the ecliptic
	z := y * sinObl
	y *= cosObl
	return atan2d(y, x), atan2d(z, math.Sqrt(x*x+y*y)), r
}
