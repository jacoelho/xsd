package corpus

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ProfilePath holds the measurement profile shared by every observation row.
const ProfilePath = "oracles/profile.json"

// Profile identifies the measurement every observation row comes from. Image
// is the digest of the oracle image's inputs under tools/oracles, since a
// rebuilt image's ID differs even from unchanged inputs.
type Profile struct {
	Providers map[Provider]string `json:"providers"`
	Date      string              `json:"date"`
	Image     string              `json:"image"`
}

// FormatProfile returns the ProfilePath file text for p. It fails if p lacks a
// date, an image or the version of a provider, or names an unknown provider,
// so its text always loads.
func FormatProfile(p Profile) ([]byte, error) {
	if err := validateProfile(p); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func validateProfile(p Profile) error {
	if p.Date == "" || p.Image == "" {
		return errors.New("profile needs a date and an image")
	}
	for _, provider := range Providers() {
		if p.Providers[provider] == "" {
			return fmt.Errorf("profile has no version for %s", provider)
		}
	}
	if len(p.Providers) != len(Providers()) {
		return errors.New("profile lists an unknown provider")
	}
	return nil
}
