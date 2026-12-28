package record

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Errors of the number parsers.
var (
	ErrSpeeds = errors.New("speeds are written max/normal/min in Mbit/s, each at most the one before")
	ErrSize   = errors.New("a size is a number followed by kB, MB, GB or TB")
)

const (
	kbitPerMbit  = 1000
	speedParts   = 3
	maxMbit      = 1_000_000
	bytesPerKB   = 1000
	decimalBase  = 10
	floatBitSize = 64
)

// ParseSpeeds reads "max/normal/min" in Mbit/s, such as 1000/800/600.
func ParseSpeeds(text string) (Speeds, error) {
	parts := strings.Split(text, "/")
	if len(parts) != speedParts {
		return Speeds{}, fmt.Errorf("%w: %q", ErrSpeeds, text)
	}

	var kbit [speedParts]int64

	for index, part := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(part), floatBitSize)
		if err != nil || math.IsNaN(value) || value <= 0 || value > maxMbit {
			return Speeds{}, fmt.Errorf("%w: %q", ErrSpeeds, text)
		}

		kbit[index] = int64(math.Round(value * kbitPerMbit))
	}

	if kbit[0] < kbit[1] || kbit[1] < kbit[2] {
		return Speeds{}, fmt.Errorf("%w: %q", ErrSpeeds, text)
	}

	return Speeds{Max: kbit[0], Normal: kbit[1], Min: kbit[2]}, nil
}

// FormatMbit writes a speed in kbit/s as Mbit/s without needless zeros.
func FormatMbit(kbit int64) string {
	if kbit%kbitPerMbit == 0 {
		return strconv.FormatInt(kbit/kbitPerMbit, decimalBase)
	}

	return strconv.FormatFloat(float64(kbit)/kbitPerMbit, 'f', 1, floatBitSize)
}

// ParseSize reads a size in bytes such as 50GB. A unit is 1000 times the one before.
func ParseSize(text string) (int64, error) {
	trimmed := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(text), " ", ""))
	factor := int64(1)

	for _, unit := range []struct {
		suffix string
		power  int
	}{{"tb", 4}, {"gb", 3}, {"mb", 2}, {"kb", 1}} {
		if before, ok := strings.CutSuffix(trimmed, unit.suffix); ok {
			trimmed = before
			factor = int64(math.Pow(bytesPerKB, float64(unit.power)))

			break
		}
	}

	if factor == 1 {
		return 0, fmt.Errorf("%w: %q", ErrSize, text)
	}

	value, err := strconv.ParseFloat(trimmed, floatBitSize)
	if err != nil || math.IsNaN(value) || value <= 0 || value > 1e6 {
		return 0, fmt.Errorf("%w: %q", ErrSize, text)
	}

	return int64(math.Round(value * float64(factor))), nil
}

// FormatSize writes a number of bytes with a unit, such as 3.7 GB.
func FormatSize(bytes int64) string {
	value := float64(bytes)

	for _, unit := range []string{"B", "kB", "MB", "GB"} {
		if value < bytesPerKB {
			if unit == "B" {
				return fmt.Sprintf("%d B", bytes)
			}

			return fmt.Sprintf("%.1f %s", value, unit)
		}

		value /= bytesPerKB
	}

	return fmt.Sprintf("%.1f TB", value)
}
