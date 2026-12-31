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
	if config.IsObsolete(0, nil) || !config.IsObsolete(0, []string{"niche"}) || !config.IsObsolete(0, []string{"archaic"}) {
		t.Fatal("expected year == 0 kept unless tagged niche or archaic")
	}
}

func TestSourceEnvAndValidation(t *testing.T) {
	t.Setenv("LONGMORSE_BIBLE_HELLOAO_URL", "")
	t.Setenv("LONGMORSE_BIBLE_FETCHBIBLE_URL", "https://example.org/fb/")
	cfg := config.DefaultConfig()
	if cfg.HelloAOBaseURL != "" {
		t.Fatalf("expected explicit empty env to disable helloao, got %q", cfg.HelloAOBaseURL)
	}
	if cfg.FetchBibleBaseURL != "https://example.org/fb" {
		t.Fatalf("expected trimmed FetchBibleBaseURL, got %q", cfg.FetchBibleBaseURL)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() unexpected error: %v", err)
	}

	bothDisabled := config.Config{}
	if err := bothDisabled.Validate(); err == nil {
		t.Fatal("expected error when both sources are disabled")
	}
	badScheme := config.Config{HelloAOBaseURL: "ftp://bible.helloao.org"}
	if err := badScheme.Validate(); err == nil {
		t.Fatal("expected error for non-http(s) URL scheme")
	}
	missingHost := config.Config{FetchBibleBaseURL: "https://"}
	if err := missingHost.Validate(); err == nil {
		t.Fatal("expected error for URL missing host")
	}
}
