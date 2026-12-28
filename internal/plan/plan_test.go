package plan_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/plan"
)

func TestDayIsSpreadSortedAndSpaced(t *testing.T) {
	t.Parallel()

	midnight := time.Date(2027, time.March, 3, 0, 0, 0, 0, time.UTC)
	hours := make(map[int]int)

	for day := range 400 {
		moments := plan.Day([]byte("seed"), midnight.AddDate(0, 0, day), 4)
		if len(moments) != 4 {
			t.Fatalf("got %d moments", len(moments))
		}

		for index, moment := range moments {
			hours[moment.Hour()]++

			if moment.Before(midnight.AddDate(0, 0, day)) || !moment.Before(midnight.AddDate(0, 0, day+1)) {
				t.Fatalf("moment %v is outside its day", moment)
			}

			if index > 0 && moment.Sub(moments[index-1]) < plan.MinGap {
				t.Fatalf("moments %v and %v are closer than the gap", moments[index-1], moment)
			}
		}
	}

	for hour := range 24 {
		if hours[hour] < 20 {
			t.Errorf("hour %d holds %d of 1600 moments: the day is not covered", hour, hours[hour])
		}
	}
}

func TestDayFollowsSeedAndDate(t *testing.T) {
	t.Parallel()

	midnight := time.Date(2027, time.March, 3, 0, 0, 0, 0, time.UTC)
	first := plan.Day([]byte("one"), midnight, 6)
	again := plan.Day([]byte("one"), midnight, 6)
	other := plan.Day([]byte("two"), midnight, 6)

	if !equal(first, again) {
		t.Error("the same seed and date gave two answers")
	}

	if equal(first, other) {
		t.Error("two seeds gave the same day")
	}
}

func TestDayHandlesShortAndLongDays(t *testing.T) {
	t.Parallel()

	zone, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Skip("no time zone data")
	}

	for _, date := range []time.Time{
		time.Date(2027, time.March, 28, 0, 0, 0, 0, zone),
		time.Date(2027, time.October, 31, 0, 0, 0, 0, zone),
	} {
		moments := plan.Day(bytes.Repeat([]byte{7}, 16), date, plan.MaxPerDay)
		if len(moments) != plan.MaxPerDay {
			t.Fatalf("got %d moments", len(moments))
		}

		for index := 1; index < len(moments); index++ {
			if moments[index].Sub(moments[index-1]) < time.Hour {
				t.Errorf("moments too close on %v", date)
			}
		}

		if moments[len(moments)-1].YearDay() != date.YearDay() {
			t.Errorf("last moment %v is on another day", moments[len(moments)-1])
		}
	}
}

func TestDayRefusesNoMeasurements(t *testing.T) {
	t.Parallel()

	if got := plan.Day(nil, time.Now(), 0); got != nil {
		t.Errorf("got %v", got)
	}

	if got := plan.Day(nil, time.Now(), 99); len(got) != plan.MaxPerDay {
		t.Errorf("got %d moments, want the maximum", len(got))
	}
}

func equal(left, right []time.Time) bool {
	if len(left) != len(right) {
		return false
	}

	for index := range left {
		if !left[index].Equal(right[index]) {
			return false
		}
	}

	return true
}
