// Package plan chooses the moments of the day at which a measurement is due.
package plan

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strconv"
	"time"
)

// MinGap is the least time between two planned measurements of one day.
const MinGap = 90 * time.Minute

// MaxPerDay is the most measurements one day can hold with that gap.
const MaxPerDay = 16

// Day returns the planned moments of the local day that starts at midnight.
// They are spread evenly at random over the whole day, are at least MinGap apart,
// and follow from the seed and the date alone, so a second call gives the same answer.
func Day(seed []byte, midnight time.Time, perDay int) []time.Time {
	if perDay < 1 {
		return nil
	}

	perDay = min(perDay, MaxPerDay)
	year, month, day := midnight.Date()
	start := time.Date(year, month, day, 0, 0, 0, 0, midnight.Location())
	span := time.Date(year, month, day+1, 0, 0, 0, 0, midnight.Location()).Sub(start)
	gap := min(MinGap, span/time.Duration(perDay))
	room := span - time.Duration(perDay-1)*gap

	offsets := make([]time.Duration, perDay)
	for index := range offsets {
		offsets[index] = draw(seed, start, index, room)
	}

	slices.Sort(offsets)

	moments := make([]time.Time, perDay)
	for index, offset := range offsets {
		moments[index] = start.Add(offset + time.Duration(index)*gap)
	}

	return moments
}

func draw(seed []byte, start time.Time, index int, room time.Duration) time.Duration {
	digest := sha256.New()
	digest.Write(seed)
	digest.Write([]byte(start.Format(time.DateOnly)))
	digest.Write([]byte(strconv.Itoa(index)))

	value := binary.BigEndian.Uint64(digest.Sum(nil))

	return time.Duration((value >> 1) % uint64(room)) //nolint:gosec // room is positive and a shifted value fits
}
