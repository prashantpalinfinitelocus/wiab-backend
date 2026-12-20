package domain

import "time"

// IST is fixed at +05:30 so day boundaries never depend on the host's tzdata.
var IST = time.FixedZone("IST", 5*3600+1800)

const istDateLayout = "2006-01-02"

// ISTDay returns the IST calendar date of t as YYYY-MM-DD, the campaign's unit of "per day".
func ISTDay(t time.Time) string { return t.In(IST).Format(istDateLayout) }

// ISTMonth returns the IST calendar month of t as YYYY-MM.
func ISTMonth(t time.Time) string { return t.In(IST).Format("2006-01") }

// ParseISTDay parses YYYY-MM-DD as midnight IST.
func ParseISTDay(s string) (time.Time, error) { return time.ParseInLocation(istDateLayout, s, IST) }

// StartOfISTDay is midnight IST of the day containing t.
func StartOfISTDay(t time.Time) time.Time {
	y, m, d := t.In(IST).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, IST)
}

// StartOfISTMonth is midnight IST on the first day of the month containing t.
func StartOfISTMonth(t time.Time) time.Time {
	y, m, _ := t.In(IST).Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, IST)
}

// StartOfISTWeek is midnight IST on the Monday of the week containing t.
func StartOfISTWeek(t time.Time) time.Time {
	day := StartOfISTDay(t)
	sinceMonday := (int(day.Weekday()) + 6) % 7 // Sunday is 0 in Go; the campaign week starts on Monday
	return day.AddDate(0, 0, -sinceMonday)
}
