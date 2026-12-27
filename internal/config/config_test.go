package config_test

import (
	"slices"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/config"
)

func TestPromotedAndLicenseFilters(t *testing.T) {
	promoted, err := config.LoadPromoted()
	if err != nil {
		t.Fatalf("LoadPromoted: %v", err)
	}
	if !slices.Equal(promoted["eng"], []string{"eng_webu", "eng_bsb"}) {
		t.Fatalf("unexpected eng promoted: %v", promoted["eng"])
	}
	if !slices.Equal(promoted["spa"], []string{"spa_bib"}) {
		t.Fatalf("unexpected spa promoted: %v", promoted["spa"])
	}

	for _, lic := range []string{"public", "cc-by", "cc-by-sa", "cc-by-nc", "cc-by-nc-sa", "cc-by-nd", "cc-by-nc-nd"} {
		if !config.AllLicensesAllowed([]string{lic}) {
			t.Errorf("expected license %q allowed", lic)
		}
	}
	if config.AllLicensesAllowed(nil) || config.AllLicensesAllowed([]string{"proprietary"}) || config.AllLicensesAllowed([]string{"public", "unknown"}) {
		t.Fatal("expected missing/unknown licenses rejected")
	}

	if !config.IsObsolete(1909, nil) || !config.IsObsolete(2020, []string{"niche"}) || !config.IsObsolete(2020, []string{"archaic"}) {
		t.Fatal("expected pre-1997, niche, and archaic translations marked obsolete")
	}
	if config.IsObsolete(1997, []string{"byz"}) || config.IsObsolete(2020, []string{"recommended"}) {
		t.Fatal("expected modern non-niche translations not obsolete")
	}
}
