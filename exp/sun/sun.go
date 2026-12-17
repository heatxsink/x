// Package sun computes sunrise and sunset times from latitude, longitude
// and date, with no network access.
//
// It implements the equations of NOAA's Solar Calculator
// (https://gml.noaa.gov/grad/solcalc/), which are based on Jean Meeus,
// "Astronomical Algorithms". Sunrise and sunset are the moments the
// center of the sun is 0.833 degrees below the horizon (its apparent
// radius plus standard atmospheric refraction). Against
// api.sunrise-sunset.org, results agree to within 40 seconds at
// mid-latitudes and about a minute and a half near 70 degrees, where the
// sun meets the horizon at a shallow angle and every model drifts apart.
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

// zenith is the sun's zenith angle at sunrise and sunset, in degrees.
const zenith = 90.833

// Times holds the sunrise and sunset of one day.
type Times struct {
	Sunrise time.Time
	Sunset  time.Time
}

// On returns sunrise and sunset for the calendar date of day, as read in
// day's location, at the given latitude and longitude in decimal degrees
// (north and east positive). The returned times are in day's location.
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
	loc := day.Location()
	base := utcBase(day, longitude)
	rise, err := event(true, base, latitude, longitude)
	if err != nil {
		return Times{}, err
	}
	set, err := event(false, base, latitude, longitude)
	if err != nil {
		return Times{}, err
	}
	return Times{Sunrise: rise.In(loc), Sunset: set.In(loc)}, nil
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

// event returns the UTC time of sunrise (rise) or sunset on the solar day
// counted from base (a UTC midnight). The first pass uses the sun's
// position at base; the second recomputes it at the first estimate, as
// NOAA's calculator does.
func event(rise bool, base time.Time, latitude, longitude float64) (time.Time, error) {
	jd := julianDay(base)
	minutes, err := eventMinutes(rise, jd, latitude, longitude)
	if err != nil {
		return time.Time{}, err
	}
	minutes, err = eventMinutes(rise, jd+minutes/1440, latitude, longitude)
	if err != nil {
		return time.Time{}, err
	}
	return base.Add(time.Duration(minutes * float64(time.Minute))).Round(time.Second), nil
}

// eventMinutes is minutes after the base UTC midnight; it can be negative
// or exceed 1440.
func eventMinutes(rise bool, jd, latitude, longitude float64) (float64, error) {
	t := julianCentury(jd)
	ha, err := hourAngle(latitude, declination(t))
	if err != nil {
		return 0, err
	}
	if !rise {
		ha = -ha
	}
	return 720 - 4*(longitude+degrees(ha)) - equationOfTime(t), nil
}

// julianDay of t (UTC).
func julianDay(t time.Time) float64 {
	return float64(t.Unix())/86400 + 2440587.5
}

// julianCentury since J2000.0.
func julianCentury(jd float64) float64 { return (jd - 2451545.0) / 36525 }

func radians(d float64) float64 { return d * math.Pi / 180 }
func degrees(r float64) float64 { return r * 180 / math.Pi }

// geomMeanLongSun in degrees, [0, 360).
func geomMeanLongSun(t float64) float64 {
	l := math.Mod(280.46646+t*(36000.76983+t*0.0003032), 360)
	if l < 0 {
		l += 360
	}
	return l
}

func geomMeanAnomalySun(t float64) float64 { return 357.52911 + t*(35999.05029-0.0001537*t) }

func eccentricityEarthOrbit(t float64) float64 {
	return 0.016708634 - t*(0.000042037+0.0000001267*t)
}

func sunEqOfCenter(t float64) float64 {
	m := radians(geomMeanAnomalySun(t))
	return math.Sin(m)*(1.914602-t*(0.004817+0.000014*t)) +
		math.Sin(2*m)*(0.019993-0.000101*t) +
		math.Sin(3*m)*0.000289
}

func sunApparentLong(t float64) float64 {
	omega := 125.04 - 1934.136*t
	return geomMeanLongSun(t) + sunEqOfCenter(t) - 0.00569 - 0.00478*math.Sin(radians(omega))
}

func obliquityCorrection(t float64) float64 {
	seconds := 21.448 - t*(46.8150+t*(0.00059-t*0.001813))
	e0 := 23 + (26+seconds/60)/60
	omega := 125.04 - 1934.136*t
	return e0 + 0.00256*math.Cos(radians(omega))
}

// declination of the sun in radians.
func declination(t float64) float64 {
	return math.Asin(math.Sin(radians(obliquityCorrection(t))) * math.Sin(radians(sunApparentLong(t))))
}

// equationOfTime in minutes.
func equationOfTime(t float64) float64 {
	eps := radians(obliquityCorrection(t))
	l0 := radians(geomMeanLongSun(t))
	e := eccentricityEarthOrbit(t)
	m := radians(geomMeanAnomalySun(t))
	y := math.Tan(eps / 2)
	y *= y
	et := y*math.Sin(2*l0) - 2*e*math.Sin(m) + 4*e*y*math.Sin(m)*math.Cos(2*l0) -
		0.5*y*y*math.Sin(4*l0) - 1.25*e*e*math.Sin(2*m)
	return degrees(et) * 4
}

// hourAngle of sunrise in radians.
func hourAngle(latitude, decl float64) (float64, error) {
	lat := radians(latitude)
	arg := math.Cos(radians(zenith))/(math.Cos(lat)*math.Cos(decl)) - math.Tan(lat)*math.Tan(decl)
	switch {
	case arg > 1:
		return 0, ErrPolarNight
	case arg < -1:
		return 0, ErrMidnightSun
	}
	return math.Acos(arg), nil
}
