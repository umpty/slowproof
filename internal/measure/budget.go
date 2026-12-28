package measure

import (
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

// What the data limit counts besides the payload, and how far a test may run past the promised speed.
const (
	overheadPercent = 107
	headroomPercent = 125
	minimumCap      = 10_000_000
	percent         = 100
	bitsPerByte     = 8
	bitsPerKbit     = 1000
	daysPerMonth    = 30
)

// Use is how much data the tests take, in bytes.
type Use struct {
	// PerTest is what a test takes when the line gives the normal speed.
	PerTest int64
	// Worst is what a test takes at most, whatever the line does.
	Worst int64
	// PerMonth is the expected use of a month at the planned number of tests.
	PerMonth int64
	// WorstMonth is the use of a month when every test takes its worst.
	WorstMonth int64
	// DaysInLimit is how many days of a month the limit lasts at the expected use.
	DaysInLimit int
}

// Cap is the most one direction of one test may move: the highest promised speed plus some room, for the time of the test.
func Cap(promised record.Speeds, seconds int) int64 {
	bytes := promised.Max * bitsPerKbit * headroomPercent / percent * int64(seconds) / bitsPerByte

	return max(bytes, minimumCap)
}

// PerDay is the number of planned tests a day that the server allows.
func PerDay(settings *store.Settings) int {
	if settings.ServerKind == record.ServerMLab {
		return min(settings.PerDay, MLabPerDay)
	}

	return settings.PerDay
}

// MLabPerDay is what M-Lab allows a program, as its notes on acceptable use say.
const MLabPerDay = 4

// Estimate works out the use of data for a contract and settings.
func Estimate(contract *record.Contract, settings *store.Settings) Use {
	seconds := int64(settings.Seconds)
	normal := (contract.Down.Normal + contract.Up.Normal) * bitsPerKbit * int64(contract.SharePercent) / percent * seconds / bitsPerByte
	worst := Cap(contract.Down, settings.Seconds) + Cap(contract.Up, settings.Seconds)
	perDay := int64(PerDay(settings))

	use := Use{
		PerTest:    normal * overheadPercent / percent,
		Worst:      worst * overheadPercent / percent,
		PerMonth:   normal * overheadPercent / percent * perDay * daysPerMonth,
		WorstMonth: worst * overheadPercent / percent * perDay * daysPerMonth,
	}

	if perDay > 0 && use.PerTest > 0 {
		use.DaysInLimit = int(settings.MonthLimit / (use.PerTest * perDay))
	}

	return use
}

// Moved is what the data limit counts for a test that moved this much payload.
func Moved(payload int64) int64 {
	return payload * overheadPercent / percent
}
