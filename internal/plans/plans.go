// Package plans defines the shared data model, strict JSON loader, registry,
// filtering helpers, and contract identifier helpers for non-sequential
// Bible reading plans.
package plans

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

var (
	// ErrInvalidPlan is returned when a reading plan fails schema validation.
	ErrInvalidPlan = errors.New("invalid reading plan")

	slugRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	bookCodeRe = regexp.MustCompile(`^[a-z0-9]{3}$`)
)

// ReadingPlan represents a static, embedded reading schedule.
type ReadingPlan struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Attribution string        `json:"attribution,omitempty"`
	SourceURL   string        `json:"sourceUrl,omitempty"`
	Sections    []PlanSection `json:"sections"`
}

// PlanSection is an ordered outer group (e.g., Week or Liturgical Season).
type PlanSection struct {
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Entries []PlanEntry `json:"entries"`
}

// PlanEntry is an ordered day or liturgical occasion group.
type PlanEntry struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	DateHint string        `json:"dateHint,omitempty"`
	IsDaily  bool          `json:"isDaily,omitempty"`
	Readings []PlanReading `json:"readings"`
}

// PlanReading is a single playable unit containing one or more ordered
// PassageRef slices sharing the same Book code.
type PlanReading struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Label  string       `json:"label,omitempty"`
	Tracks []string     `json:"tracks,omitempty"`
	Ranges []PassageRef `json:"ranges"`
}

// PassageRef identifies a contiguous passage slice within a book.
// VerseFrom == 0 means start of chapter; VerseTo == 0 means end of chapter.
type PassageRef struct {
	Book      string `json:"book"`
	Chapter   int    `json:"chapter"`
	VerseFrom int    `json:"verseFrom,omitempty"`
	VerseTo   int    `json:"verseTo,omitempty"`
	Optional  bool   `json:"optional,omitempty"`
}

// IndexedRange pairs a PassageRef with its original slice index within
// PlanReading.Ranges so toggling optional ranges never shifts blockId values.
type IndexedRange struct {
	Index int
	Ref   PassageRef
}

// Registry stores validated reading plans in registration order.
type Registry struct {
	ordered []ReadingPlan
	byID    map[string]ReadingPlan
}

//go:embed five-day-2027.json
var fiveDay2027JSON []byte

//go:embed rcl.json
var rclJSON []byte

// LoadDefault returns the default built-in plan registry.
func LoadDefault() (*Registry, error) {
	fiveDay, err := LoadFromJSON(fiveDay2027JSON)
	if err != nil {
		return nil, fmt.Errorf("load five-day-2027: %w", err)
	}
	rcl, err := LoadFromJSON(rclJSON)
	if err != nil {
		return nil, fmt.Errorf("load rcl: %w", err)
	}
	return NewRegistry(fiveDay, rcl)
}

// LoadFromJSON parses and strictly validates a single ReadingPlan JSON payload.
func LoadFromJSON(data []byte) (ReadingPlan, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var plan ReadingPlan
	if err := dec.Decode(&plan); err != nil {
		return ReadingPlan{}, fmt.Errorf("%w: %v", ErrInvalidPlan, err)
	}
	// Reject trailing garbage after the JSON object.
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return ReadingPlan{}, fmt.Errorf("%w: trailing data after plan object", ErrInvalidPlan)
	}
	if err := Validate(plan); err != nil {
		return ReadingPlan{}, err
	}
	return plan, nil
}

// NewRegistry validates and indexes the provided plans in order.
func NewRegistry(plans ...ReadingPlan) (*Registry, error) {
	reg := &Registry{
		ordered: make([]ReadingPlan, 0, len(plans)),
		byID:    make(map[string]ReadingPlan, len(plans)),
	}
	for _, p := range plans {
		if err := Validate(p); err != nil {
			return nil, err
		}
		if _, dup := reg.byID[p.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate plan id %q", ErrInvalidPlan, p.ID)
		}
		reg.ordered = append(reg.ordered, p)
		reg.byID[p.ID] = p
	}
	return reg, nil
}

// Validate checks structural invariants required by the reading-plan contract:
// flat slug IDs, uniqueness, non-empty titles, single book per reading, and
// valid chapter/verse ranges.
func Validate(p ReadingPlan) error {
	if !IsValidSlug(p.ID) {
		return fmt.Errorf("%w: invalid plan id %q", ErrInvalidPlan, p.ID)
	}
	if strings.TrimSpace(p.Title) == "" {
		return fmt.Errorf("%w: plan %q has empty title", ErrInvalidPlan, p.ID)
	}
	if len(p.Sections) == 0 {
		return fmt.Errorf("%w: plan %q has no sections", ErrInvalidPlan, p.ID)
	}
	seenSections := make(map[string]bool, len(p.Sections))
	seenEntries := make(map[string]bool)
	for _, sec := range p.Sections {
		if err := validateSection(p.ID, sec, seenSections, seenEntries); err != nil {
			return err
		}
	}
	return nil
}

func validateSection(planID string, sec PlanSection, seenSections, seenEntries map[string]bool) error {
	if !IsValidSlug(sec.ID) {
		return fmt.Errorf("%w: plan %q invalid section id %q", ErrInvalidPlan, planID, sec.ID)
	}
	if seenSections[sec.ID] {
		return fmt.Errorf("%w: plan %q duplicate section id %q", ErrInvalidPlan, planID, sec.ID)
	}
	seenSections[sec.ID] = true
	if strings.TrimSpace(sec.Title) == "" {
		return fmt.Errorf("%w: plan %q section %q has empty title", ErrInvalidPlan, planID, sec.ID)
	}
	if len(sec.Entries) == 0 {
		return fmt.Errorf("%w: plan %q section %q has no entries", ErrInvalidPlan, planID, sec.ID)
	}
	for _, entry := range sec.Entries {
		if err := validateEntry(planID, entry, seenEntries); err != nil {
			return err
		}
	}
	return nil
}

func validateEntry(planID string, entry PlanEntry, seenEntries map[string]bool) error {
	if !IsValidSlug(entry.ID) {
		return fmt.Errorf("%w: plan %q invalid entry id %q", ErrInvalidPlan, planID, entry.ID)
	}
	if seenEntries[entry.ID] {
		return fmt.Errorf("%w: plan %q duplicate entry id %q", ErrInvalidPlan, planID, entry.ID)
	}
	seenEntries[entry.ID] = true
	if strings.TrimSpace(entry.Title) == "" {
		return fmt.Errorf("%w: plan %q entry %q has empty title", ErrInvalidPlan, planID, entry.ID)
	}
	if len(entry.Readings) == 0 {
		return fmt.Errorf("%w: plan %q entry %q has no readings", ErrInvalidPlan, planID, entry.ID)
	}
	seenReadings := make(map[string]bool, len(entry.Readings))
	for _, rd := range entry.Readings {
		if !IsValidSlug(rd.ID) {
			return fmt.Errorf("%w: plan %q entry %q invalid reading id %q", ErrInvalidPlan, planID, entry.ID, rd.ID)
		}
		if seenReadings[rd.ID] {
			return fmt.Errorf("%w: plan %q entry %q duplicate reading id %q", ErrInvalidPlan, planID, entry.ID, rd.ID)
		}
		seenReadings[rd.ID] = true
		if strings.TrimSpace(rd.Title) == "" {
			return fmt.Errorf("%w: plan %q entry %q reading %q has empty title", ErrInvalidPlan, planID, entry.ID, rd.ID)
		}
		if err := validateReadingRanges(planID, entry.ID, rd); err != nil {
			return err
		}
	}
	return nil
}

func validateReadingRanges(planID, entryID string, rd PlanReading) error {
	if len(rd.Ranges) == 0 {
		return fmt.Errorf("%w: plan %q entry %q reading %q has no ranges", ErrInvalidPlan, planID, entryID, rd.ID)
	}
	firstBook := ""
	for i, ref := range rd.Ranges {
		if !bookCodeRe.MatchString(ref.Book) {
			return fmt.Errorf("%w: plan %q entry %q reading %q range %d invalid book %q", ErrInvalidPlan, planID, entryID, rd.ID, i, ref.Book)
		}
		if firstBook == "" {
			firstBook = ref.Book
		} else if ref.Book != firstBook {
			return fmt.Errorf("%w: plan %q entry %q reading %q mixes books %q and %q", ErrInvalidPlan, planID, entryID, rd.ID, firstBook, ref.Book)
		}
		if ref.Chapter <= 0 {
			return fmt.Errorf("%w: plan %q entry %q reading %q range %d invalid chapter %d", ErrInvalidPlan, planID, entryID, rd.ID, i, ref.Chapter)
		}
		if ref.VerseFrom < 0 || ref.VerseTo < 0 {
			return fmt.Errorf("%w: plan %q entry %q reading %q range %d negative verse", ErrInvalidPlan, planID, entryID, rd.ID, i)
		}
		if ref.VerseFrom > 0 && ref.VerseTo > 0 && ref.VerseFrom > ref.VerseTo {
			return fmt.Errorf("%w: plan %q entry %q reading %q range %d verseFrom %d > verseTo %d", ErrInvalidPlan, planID, entryID, rd.ID, i, ref.VerseFrom, ref.VerseTo)
		}
	}
	return nil
}

// Plans returns a shallow copy of registered plans in registration order.
func (r *Registry) Plans() []ReadingPlan {
	if r == nil || len(r.ordered) == 0 {
		return nil
	}
	out := make([]ReadingPlan, len(r.ordered))
	copy(out, r.ordered)
	return out
}

// Get returns the plan with the given id, if registered.
func (r *Registry) Get(id string) (ReadingPlan, bool) {
	if r == nil {
		return ReadingPlan{}, false
	}
	p, ok := r.byID[id]
	return p, ok
}

// Search performs a case-insensitive substring match against plan ID and Title.
func (r *Registry) Search(query string) []ReadingPlan {
	if r == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var matches []ReadingPlan
	for _, p := range r.ordered {
		if strings.Contains(strings.ToLower(p.ID), q) || strings.Contains(strings.ToLower(p.Title), q) {
			matches = append(matches, p)
		}
	}
	return matches
}

// LookupReading resolves (planID, entryID, readingID) to its plan, entry, and reading.
func (r *Registry) LookupReading(planID, entryID, readingID string) (ReadingPlan, PlanEntry, PlanReading, bool) {
	plan, ok := r.Get(planID)
	if !ok {
		return ReadingPlan{}, PlanEntry{}, PlanReading{}, false
	}
	for _, sec := range plan.Sections {
		for _, entry := range sec.Entries {
			if entry.ID != entryID {
				continue
			}
			for _, rd := range entry.Readings {
				if rd.ID == readingID {
					return plan, entry, rd, true
				}
			}
			return ReadingPlan{}, PlanEntry{}, PlanReading{}, false
		}
	}
	return ReadingPlan{}, PlanEntry{}, PlanReading{}, false
}

// MatchesTrack reports whether r is included for the requested track filter.
// Readings with no Tracks declared always match. When track is empty, only
// untracked readings match.
func (r PlanReading) MatchesTrack(track string) bool {
	if len(r.Tracks) == 0 {
		return true
	}
	if track == "" {
		return false
	}
	return slices.Contains(r.Tracks, track)
}

// ActiveRanges returns the reading's PassageRefs filtered by includeOptional,
// preserving each range's original index in r.Ranges.
func (r PlanReading) ActiveRanges(includeOptional bool) []IndexedRange {
	out := make([]IndexedRange, 0, len(r.Ranges))
	for i, ref := range r.Ranges {
		if ref.Optional && !includeOptional {
			continue
		}
		out = append(out, IndexedRange{Index: i, Ref: ref})
	}
	return out
}

// Book returns the shared lowercase 3-letter USX book code for this reading.
func (r PlanReading) Book() string {
	if len(r.Ranges) == 0 {
		return ""
	}
	return r.Ranges[0].Book
}

// FilteredSections returns sections with daily entries and non-matching track
// readings removed while preserving exact scheduled order. Empty entries and
// empty sections are omitted.
func (p ReadingPlan) FilteredSections(showDaily bool, track string) []PlanSection {
	var sections []PlanSection
	for _, sec := range p.Sections {
		entries := filterEntries(sec.Entries, showDaily, track)
		if len(entries) == 0 {
			continue
		}
		sCopy := sec
		sCopy.Entries = entries
		sections = append(sections, sCopy)
	}
	return sections
}

func filterEntries(in []PlanEntry, showDaily bool, track string) []PlanEntry {
	var entries []PlanEntry
	for _, entry := range in {
		if entry.IsDaily && !showDaily {
			continue
		}
		readings := filterReadings(entry.Readings, track)
		if len(readings) == 0 {
			continue
		}
		eCopy := entry
		eCopy.Readings = readings
		entries = append(entries, eCopy)
	}
	return entries
}

func filterReadings(in []PlanReading, track string) []PlanReading {
	var readings []PlanReading
	for _, rd := range in {
		if rd.MatchesTrack(track) {
			readings = append(readings, rd)
		}
	}
	return readings
}

// IsValidSlug reports whether s is a valid flat reading-plan identifier slug.
func IsValidSlug(s string) bool {
	return slugRe.MatchString(s)
}

// CanonicalWorkID returns the alignment work ID for a reading plan.
func CanonicalWorkID(planID string) string {
	return "reading-plan/" + planID
}

// CanonicalUnitKey returns the alignment unit key for a reading within a plan.
func CanonicalUnitKey(entryID, readingID string) string {
	return entryID + "/" + readingID
}

// WorkRef returns the 3-segment outline workRef for a (plan, translation) pair.
func WorkRef(planID, translationID string) string {
	return "plan/" + planID + "/" + translationID
}

// UnitID returns the 5-segment content unitId for a scheduled reading.
func UnitID(planID, translationID, entryID, readingID string) string {
	return "plan/" + planID + "/" + translationID + "/" + entryID + "/" + readingID
}
