package record_test

import (
	"errors"
	"testing"

	"github.com/umpty/slowproof/internal/record"
)

func TestParseSpeeds(t *testing.T) {
	t.Parallel()

	got, err := record.ParseSpeeds("1000/800/600")
	if err != nil || got != (record.Speeds{Max: 1_000_000, Normal: 800_000, Min: 600_000}) {
		t.Errorf("got %+v, %v", got, err)
	}

	if got, err := record.ParseSpeeds(" 2.5 / 2 / 0.5 "); err != nil || got.Max != 2500 || got.Min != 500 {
		t.Errorf("got %+v, %v", got, err)
	}

	for _, bad := range []string{"", "1000", "1000/800", "1/2/3/4", "600/800/1000", "a/b/c", "0/0/0", "-1/-1/-1", "NaN/NaN/NaN", "9999999/1/1", "1000/800/"} {
		if _, err := record.ParseSpeeds(bad); !errors.Is(err, record.ErrSpeeds) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestFormatMbit(t *testing.T) {
	t.Parallel()

	for kbit, want := range map[int64]string{1_000_000: "1000", 2500: "2.5", 500: "0.5", 80_000: "80"} {
		if got := record.FormatMbit(kbit); got != want {
			t.Errorf("%d: got %q, want %q", kbit, got, want)
		}
	}
}

func TestSizes(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]int64{"50GB": 50_000_000_000, "1.5 gb": 1_500_000_000, "500MB": 500_000_000, "2TB": 2_000_000_000_000, "10kB": 10_000} {
		if got, err := record.ParseSize(text); err != nil || got != want {
			t.Errorf("%q: got %d, %v", text, got, err)
		}
	}

	for _, bad := range []string{"", "50", "GB", "-1GB", "0GB", "lotsGB", "50 bytes", "NaNGB", "9999999999TB"} {
		if _, err := record.ParseSize(bad); !errors.Is(err, record.ErrSize) {
			t.Errorf("%q: %v", bad, err)
		}
	}

	for bytes, want := range map[int64]string{999: "999 B", 1500: "1.5 kB", 3_700_000_000: "3.7 GB", 2_500_000: "2.5 MB", 4_000_000_000_000: "4.0 TB"} {
		if got := record.FormatSize(bytes); got != want {
			t.Errorf("%d: got %q, want %q", bytes, got, want)
		}
	}
}
