// Package config provides server settings, license allowlists, non-obsolete
// filtering, and embedded promoted translation ordering data.
package config

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	// DefaultListenAddr is the default HTTP bind address for longmorse-bible.
	DefaultListenAddr = ":8084"
	// DefaultCacheDir is the default directory for cached manifest and scripture files.
	DefaultCacheDir = "/tmp/longmorse-bible-cache"
	// DefaultCacheMaxMB is the default content-tier LRU disk cache cap in megabytes.
	DefaultCacheMaxMB = 256
	// DefaultCacheMaxEntries is the default content-tier LRU disk cache entry cap.
	DefaultCacheMaxEntries = 10000
	// DefaultMetadataCacheMaxMB is the default metadata-tier LRU disk cache cap in megabytes.
	DefaultMetadataCacheMaxMB = 32
	// DefaultMetadataCacheMaxEntries is the default metadata-tier LRU disk cache entry cap.
	DefaultMetadataCacheMaxEntries = 2000
	// DefaultHelloAOBaseURL is the primary bible.helloao.org API base URL.
	DefaultHelloAOBaseURL = "https://bible.helloao.org"
	// DefaultFetchBibleBaseURL is the secondary fetch.bible CDN base URL.
	DefaultFetchBibleBaseURL = "https://v1.fetch.bible"
	// NonObsoleteMinYear is the minimum publication year for the default non-obsolete filter.
	NonObsoleteMinYear = 1997
)

//go:embed promoted.json
var promotedJSON []byte

// AllowedLicenses lists the seven open/Creative Commons license IDs accepted in MVP.
var AllowedLicenses = map[string]bool{
	"public":      true,
	"cc-by":       true,
	"cc-by-sa":    true,
	"cc-by-nc":    true,
	"cc-by-nc-sa": true,
	"cc-by-nd":    true,
	"cc-by-nc-nd": true,
}

// Config holds runtime settings for longmorse-bible.
type Config struct {
	ListenAddr              string
	CacheDir                string
	CacheMaxBytes           int64
	CacheMaxEntries         int
	MetadataCacheMaxBytes   int64
	MetadataCacheMaxEntries int
	HelloAOBaseURL          string
	FetchBibleBaseURL       string
}

// DefaultConfig returns default settings overlaid with environment variables.
// For source URLs, unset uses the default and an explicit empty string disables that source.
func DefaultConfig() Config {
	cfg := Config{
		ListenAddr:              DefaultListenAddr,
		CacheDir:                DefaultCacheDir,
		CacheMaxBytes:           DefaultCacheMaxMB * 1024 * 1024,
		CacheMaxEntries:         DefaultCacheMaxEntries,
		MetadataCacheMaxBytes:   DefaultMetadataCacheMaxMB * 1024 * 1024,
		MetadataCacheMaxEntries: DefaultMetadataCacheMaxEntries,
		HelloAOBaseURL:          DefaultHelloAOBaseURL,
		FetchBibleBaseURL:       DefaultFetchBibleBaseURL,
	}
	if v := strings.TrimSpace(os.Getenv("LONGMORSE_BIBLE_LISTEN_ADDR")); v != "" {
		cfg.ListenAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("LONGMORSE_BIBLE_CACHE_DIR")); v != "" {
		cfg.CacheDir = v
	}
	if v := strings.TrimSpace(os.Getenv("LONGMORSE_BIBLE_CACHE_MAX_MB")); v != "" {
		if mb, err := strconv.ParseInt(v, 10, 64); err == nil && mb > 0 {
			cfg.CacheMaxBytes = mb * 1024 * 1024
		}
	}
	if v, ok := os.LookupEnv("LONGMORSE_BIBLE_HELLOAO_URL"); ok {
		cfg.HelloAOBaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := os.LookupEnv("LONGMORSE_BIBLE_FETCHBIBLE_URL"); ok {
		cfg.FetchBibleBaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	return cfg
}

// Validate checks that at least one upstream source is enabled and all enabled URLs are valid http(s) URLs.
func (c Config) Validate() error {
	if c.HelloAOBaseURL == "" && c.FetchBibleBaseURL == "" {
		return errors.New("at least one upstream source must be configured (LONGMORSE_BIBLE_HELLOAO_URL or LONGMORSE_BIBLE_FETCHBIBLE_URL)")
	}
	if c.HelloAOBaseURL != "" {
		if err := validateSourceURL("LONGMORSE_BIBLE_HELLOAO_URL", c.HelloAOBaseURL); err != nil {
			return err
		}
	}
	if c.FetchBibleBaseURL != "" {
		if err := validateSourceURL("LONGMORSE_BIBLE_FETCHBIBLE_URL", c.FetchBibleBaseURL); err != nil {
			return err
		}
	}
	return nil
}

func validateSourceURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", name, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid %s: must be an http or https URL with a host", name)
	}
	return nil
}

// LoadPromoted parses the embedded promoted translation ordering table.
func LoadPromoted() (map[string][]string, error) {
	return ParsePromoted(promotedJSON)
}

// ParsePromoted parses a JSON map from ISO 639-3 language code to ordered translation IDs.
func ParsePromoted(raw []byte) (map[string][]string, error) {
	var out map[string][]string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse promoted translations: %w", err)
	}
	if out == nil {
		out = make(map[string][]string)
	}
	return out, nil
}

// AllLicensesAllowed reports whether licenses is non-empty and every entry is in AllowedLicenses.
func AllLicensesAllowed(licenses []string) bool {
	if len(licenses) == 0 {
		return false
	}
	for _, lic := range licenses {
		if !AllowedLicenses[strings.ToLower(strings.TrimSpace(lic))] {
			return false
		}
	}
	return true
}

// IsObsolete reports whether a translation is excluded by the default non-obsolete filter
// (tags "niche"/"archaic" or non-zero year < 1997). Translations with year == 0 are kept
// unless tagged "niche" or "archaic".
func IsObsolete(year int, tags []string) bool {
	if year > 0 && year < NonObsoleteMinYear {
		return true
	}
	return slices.ContainsFunc(tags, func(t string) bool {
		lt := strings.ToLower(strings.TrimSpace(t))
		return lt == "niche" || lt == "archaic"
	})
}
