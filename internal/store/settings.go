package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Settings are the choices of the user, kept next to the data they belong to.
type Settings struct {
	ServerKind  string `json:"server_kind"`
	ServerURL   string `json:"server_url"`
	TokenFile   string `json:"token_file"`
	MLabConsent string `json:"mlab_consent"`
	PerDay      int    `json:"per_day"`
	MonthLimit  int64  `json:"month_limit"`
	Seconds     int    `json:"seconds"`
	Connections int    `json:"connections"`
}

// The defaults, which keep the use of data small.
const (
	DefaultPerDay      = 4
	DefaultMonthLimit  = 50_000_000_000
	DefaultSeconds     = 6
	DefaultConnections = 1
	seedBytes          = 16
)

const (
	settingsKey = "settings"
	seedKey     = "seed"
)

// Defaults returns the settings of a database that was just made.
func Defaults() Settings {
	return Settings{PerDay: DefaultPerDay, MonthLimit: DefaultMonthLimit, Seconds: DefaultSeconds, Connections: DefaultConnections}
}

// Settings reads the settings, or the defaults when none were saved.
func (store *Store) Settings(ctx context.Context) (Settings, error) {
	settings := Defaults()

	text, found, err := store.Get(ctx, settingsKey)
	if err != nil || !found {
		return settings, err
	}

	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		return Defaults(), fmt.Errorf("reading the settings: %w", err)
	}

	return settings, nil
}

// SaveSettings stores the settings.
func (store *Store) SaveSettings(ctx context.Context, settings *Settings) error {
	text, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("writing the settings: %w", err)
	}

	return store.Set(ctx, settingsKey, string(text))
}

// Seed returns the random bytes that decide the planned moments. They are made once.
func (store *Store) Seed(ctx context.Context) ([]byte, error) {
	text, found, err := store.Get(ctx, seedKey)
	if err != nil {
		return nil, err
	}

	if found {
		seed, err := hex.DecodeString(text)
		if err != nil {
			return nil, fmt.Errorf("reading the seed: %w", err)
		}

		return seed, nil
	}

	seed := make([]byte, seedBytes)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("making the seed: %w", err)
	}

	if err := store.Set(ctx, seedKey, hex.EncodeToString(seed)); err != nil {
		return nil, err
	}

	return seed, nil
}
