// Package sun computes sunrise and sunset times from latitude, longitude
// and date, with no network access.
//
// It implements Paul Schlyter's sunriset.c algorithm, the one behind PHP's
// date_sun_info and api.sunrise-sunset.org: sunrise and sunset are the
// moments the sun's upper limb is 35 arc minutes below the horizon (the
// standard refraction), with the sun's position taken once at local mean
// noon. Results match api.sunrise-sunset.org to the second.
package sun

import (
	"errors"
	"math"
	"time"
)

var (
	// ErrPolarNight means the sun stays below the horizon all day.
	ErrPolarNight = errors.New("sun: the sun does not rise on this date")
	// ErrMidnightSun means the sun stays above the horizon all day.
	ErrMidnightSun = errors.New("sun: the sun does not set on this date")
	// ErrCoordinates means latitude or longitude is out of range or NaN.
	ErrCoordinates = errors.New("sun: latitude must be within [-90, 90] and longitude within [-180, 180]")
)

// altitude of the sun's upper limb at sunrise and sunset, in degrees:
// 35 arc minutes of atmospheric refraction below the horizon.
const altitude = -35.0 / 60

// epoch is Schlyter's day zero, 2000 Jan 0.0 UT (1999-12-31T00:00Z).
var epoch = time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)

// Times holds the sunrise and sunset of one day.
type Times struct {
	Sunrise time.Time
	Sunset  time.Time
}

// On returns sunrise and sunset for the calendar date of day, as read in
// day's location, at the given latitude and longitude in decimal degrees
// (north and east positive). The returned times are in day's location and
// whole seconds.
//
// The day is the solar day whose noon falls on that calendar date, so in
// a time zone far from its meridian a sunrise or sunset can land on the
// neighboring date. It returns ErrPolarNight or ErrMidnightSun when the
// sun doesn't cross the horizon, and ErrCoordinates for invalid
// coordinates.
func On(day time.Time, latitude, longitude float64) (Times, error) {
	if math.IsNaN(latitude) || math.IsNaN(longitude) ||
		latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 {
		return Times{}, ErrCoordinates
	}
	base := utcBase(day, longitude)

	// Days since the epoch at local mean noon.
	d := base.Sub(epoch).Hours()/24 + 0.5 - longitude/360

	sidtime := revolution(gmst0(d) + 180 + longitude)
	ra, decl, r := sunRADec(d)
	south := 12 - rev180(sidtime-ra)/15 // UT hours of the sun's transit
	alt := altitude - 0.2666/r          // upper limb: subtract the apparent radius

	cost := (sind(alt) - sind(latitude)*sind(decl)) / (cosd(latitude) * cosd(decl))
	switch {
	case cost >= 1:
		return Times{}, ErrPolarNight
	case cost <= -1:
		return Times{}, ErrMidnightSun
	}
	half := acosd(cost) / 15 // hours from transit to rise or set

	loc := day.Location()
	return Times{
		Sunrise: at(base, south-half).In(loc),
		Sunset:  at(base, south+half).In(loc),
	}, nil
}

// at is hours after base, truncated to whole seconds as sunriset.c's
// callers do.
func at(base time.Time, hours float64) time.Time {
	return base.Add(time.Duration(math.Floor(hours*3600)) * time.Second)
}

// utcBase picks the UTC midnight whose solar noon at longitude falls on
// day's calendar date in day's location. For most places that is UTC
// midnight of the same date; zones far from their meridian need the
// neighboring one.
func utcBase(day time.Time, longitude float64) time.Time {
	y, m, d := day.Date()
	loc := day.Location()
	want := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	for _, offset := range []int{0, -1, 1} {
		base := want.AddDate(0, 0, offset)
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
	ea := m + e*radeg*sind(m)*(1+e*cosd(m))    // eccentric anomaly
	x := cosd(ea) - e
	y := math.Sqrt(1-e*e) * sind(ea)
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
	x := r * cosd(lon)
	y := r * sind(lon)
	obl := 23.4393 - 3.563e-7*d // obliquity of the ecliptic
	z := y * sind(obl)
	y *= cosd(obl)
	return atan2d(y, x), atan2d(z, math.Sqrt(x*x+y*y)), r
}
