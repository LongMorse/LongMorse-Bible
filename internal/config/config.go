// Package config provides server settings, license allowlists, non-obsolete
// filtering, and embedded promoted translation ordering data.
package config

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	// DefaultListenAddr is the default HTTP bind address for longmorse-bible.
	DefaultListenAddr = ":8084"
	// DefaultCacheDir is the default directory for cached manifest and USX book files.
	DefaultCacheDir = "/tmp/longmorse-bible-cache"
	// DefaultCacheMaxMB is the default LRU disk cache cap in megabytes.
	DefaultCacheMaxMB = 256
	// DefaultCacheMaxEntries is the default LRU disk cache entry cap.
	DefaultCacheMaxEntries = 500
	// DefaultUpstreamBaseURL is the live fetch.bible CDN base URL.
	DefaultUpstreamBaseURL = "https://v1.fetch.bible"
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
	ListenAddr      string
	CacheDir        string
	CacheMaxBytes   int64
	CacheMaxEntries int
	UpstreamBaseURL string
}

// DefaultConfig returns default settings overlaid with environment variables.
func DefaultConfig() Config {
	cfg := Config{
		ListenAddr:      DefaultListenAddr,
		CacheDir:        DefaultCacheDir,
		CacheMaxBytes:   DefaultCacheMaxMB * 1024 * 1024,
		CacheMaxEntries: DefaultCacheMaxEntries,
		UpstreamBaseURL: DefaultUpstreamBaseURL,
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
	if v := strings.TrimSpace(os.Getenv("LONGMORSE_BIBLE_UPSTREAM_URL")); v != "" {
		cfg.UpstreamBaseURL = strings.TrimRight(v, "/")
	}
	return cfg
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
// matching fetch.bible's "Hide obsolete" option (tags "niche"/"archaic" or year < 1997).
func IsObsolete(year int, tags []string) bool {
	if year > 0 && year < NonObsoleteMinYear {
		return true
	}
	if year == 0 {
		return true
	}
	return slices.ContainsFunc(tags, func(t string) bool {
		lt := strings.ToLower(strings.TrimSpace(t))
		return lt == "niche" || lt == "archaic"
	})
}
