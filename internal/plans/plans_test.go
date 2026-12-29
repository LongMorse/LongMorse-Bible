package plans_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/plans"
)

func samplePlan() plans.ReadingPlan {
	return plans.ReadingPlan{
		ID:          "sample-plan",
		Title:       "Sample Reading Plan",
		Attribution: "Test Attribution",
		SourceURL:   "https://example.com/plan",
		Sections: []plans.PlanSection{
			{
				ID:    "sec-1",
				Title: "Week 1",
				Entries: []plans.PlanEntry{
					{
						ID:       "w01-d1",
						Title:    "Day 1",
						DateHint: "2027-01-03",
						Readings: []plans.PlanReading{
							{
								ID:    "chr-2",
								Title: "2 Chronicles 1",
								Ranges: []plans.PassageRef{
									{Book: "2ch", Chapter: 1},
								},
							},
							{
								ID:     "first",
								Title:  "Genesis 1:1-5, 10-12",
								Tracks: []string{"semi-continuous"},
								Ranges: []plans.PassageRef{
									{Book: "gen", Chapter: 1, VerseFrom: 1, VerseTo: 5},
									{Book: "gen", Chapter: 1, VerseFrom: 6, VerseTo: 9, Optional: true},
									{Book: "gen", Chapter: 1, VerseFrom: 10, VerseTo: 12},
								},
							},
							{
								ID:     "alt-first",
								Title:  "Exodus 1:1-4",
								Tracks: []string{"complementary"},
								Ranges: []plans.PassageRef{
									{Book: "exo", Chapter: 1, VerseFrom: 1, VerseTo: 4},
								},
							},
						},
					},
					{
						ID:      "w01-d2-daily",
						Title:   "Weekday Reading",
						IsDaily: true,
						Readings: []plans.PlanReading{
							{
								ID:     "psalm",
								Title:  "Psalm 1",
								Ranges: []plans.PassageRef{{Book: "psa", Chapter: 1}},
							},
						},
					},
				},
			},
			{
				ID:    "sec-daily-only",
				Title: "Daily Only Section",
				Entries: []plans.PlanEntry{
					{
						ID:      "daily-only",
						Title:   "Friday",
						IsDaily: true,
						Readings: []plans.PlanReading{
							{
								ID:     "mat-5",
								Title:  "Matthew 5",
								Ranges: []plans.PassageRef{{Book: "mat", Chapter: 5}},
							},
						},
					},
				},
			},
		},
	}
}

func TestLoadFromJSONAndValidation(t *testing.T) {
	validJSON := `{
		"id": "five-day-test",
		"title": "Five Day Test",
		"sections": [{
			"id": "w01",
			"title": "Week 1",
			"entries": [{
				"id": "w01-d1",
				"title": "Day 1",
				"readings": [{
					"id": "gen-1",
					"title": "Genesis 1",
					"ranges": [{"book": "gen", "chapter": 1}]
				}]
			}]
		}]
	}`
	p, err := plans.LoadFromJSON([]byte(validJSON))
	if err != nil {
		t.Fatalf("LoadFromJSON valid: %v", err)
	}
	if p.ID != "five-day-test" || p.Sections[0].Entries[0].Readings[0].Book() != "gen" {
		t.Fatalf("unexpected plan: %+v", p)
	}

	for name, raw := range map[string]string{
		"syntax error":     `{broken`,
		"unknown field":    `{"id":"a","title":"A","bogus":1,"sections":[]}`,
		"trailing garbage": validJSON + ` {}`,
	} {
		if _, err := plans.LoadFromJSON([]byte(raw)); !errors.Is(err, plans.ErrInvalidPlan) {
			t.Fatalf("%s: got %v, want ErrInvalidPlan", name, err)
		}
	}

	mutate := func(fn func(*plans.ReadingPlan)) plans.ReadingPlan {
		cp := samplePlan()
		// Deep-copy slices mutated in table below.
		cp.Sections = slices.Clone(cp.Sections)
		cp.Sections[0].Entries = slices.Clone(cp.Sections[0].Entries)
		cp.Sections[0].Entries[0].Readings = slices.Clone(cp.Sections[0].Entries[0].Readings)
		cp.Sections[0].Entries[0].Readings[0].Ranges = slices.Clone(cp.Sections[0].Entries[0].Readings[0].Ranges)
		fn(&cp)
		return cp
	}

	invalidCases := []struct {
		name string
		plan plans.ReadingPlan
	}{
		{"bad plan id", mutate(func(p *plans.ReadingPlan) { p.ID = "Bad/ID" })},
		{"empty plan title", mutate(func(p *plans.ReadingPlan) { p.Title = "  " })},
		{"no sections", mutate(func(p *plans.ReadingPlan) { p.Sections = nil })},
		{"bad section id", mutate(func(p *plans.ReadingPlan) { p.Sections[0].ID = "W1" })},
		{"dup section id", mutate(func(p *plans.ReadingPlan) { p.Sections[1].ID = p.Sections[0].ID })},
		{"empty section title", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Title = "" })},
		{"no entries", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries = nil })},
		{"bad entry id", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].ID = "a/b" })},
		{"dup entry id across sections", mutate(func(p *plans.ReadingPlan) { p.Sections[1].Entries[0].ID = p.Sections[0].Entries[0].ID })},
		{"empty entry title", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Title = "" })},
		{"no readings", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Readings = nil })},
		{"bad reading id", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Readings[0].ID = "gen/1" })},
		{"dup reading id", mutate(func(p *plans.ReadingPlan) {
			p.Sections[0].Entries[0].Readings[1].ID = p.Sections[0].Entries[0].Readings[0].ID
		})},
		{"empty reading title", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Readings[0].Title = "" })},
		{"no ranges", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Readings[0].Ranges = nil })},
		{"bad book code", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Readings[0].Ranges[0].Book = "GENESIS" })},
		{"mixed books in reading", mutate(func(p *plans.ReadingPlan) {
			p.Sections[0].Entries[0].Readings[0].Ranges = append(
				p.Sections[0].Entries[0].Readings[0].Ranges,
				plans.PassageRef{Book: "1ki", Chapter: 1},
			)
		})},
		{"chapter zero", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Readings[0].Ranges[0].Chapter = 0 })},
		{"negative verse", mutate(func(p *plans.ReadingPlan) { p.Sections[0].Entries[0].Readings[0].Ranges[0].VerseFrom = -1 })},
		{"verseFrom > verseTo", mutate(func(p *plans.ReadingPlan) {
			p.Sections[0].Entries[0].Readings[0].Ranges[0].VerseFrom = 10
			p.Sections[0].Entries[0].Readings[0].Ranges[0].VerseTo = 5
		})},
	}

	for _, tc := range invalidCases {
		if err := plans.Validate(tc.plan); !errors.Is(err, plans.ErrInvalidPlan) {
			t.Fatalf("%s: Validate() = %v, want ErrInvalidPlan", tc.name, err)
		}
	}

	p1 := samplePlan()
	if _, err := plans.NewRegistry(p1, p1); !errors.Is(err, plans.ErrInvalidPlan) {
		t.Fatalf("duplicate plan id: got %v, want ErrInvalidPlan", err)
	}
}

func TestRegistryFilteringAndIDs(t *testing.T) {
	def, err := plans.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	if _, ok := def.Get("five-day-2027"); !ok {
		t.Fatalf("expected five-day-2027 in default registry, got %+v", def.Plans())
	}

	assertNilRegistryBehavior(t)

	reg, err := plans.NewRegistry(samplePlan())
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	got := assertRegistryLookupAndSearch(t, reg)
	assertActiveRangesAndFiltering(t, reg, got)
	assertIdentifierHelpers(t)
}

func assertNilRegistryBehavior(t *testing.T) {
	t.Helper()
	var nilReg *plans.Registry
	if nilReg.Plans() != nil || nilReg.Search("x") != nil {
		t.Fatalf("expected nil registry to return nil slices")
	}
	if _, ok := nilReg.Get("x"); ok {
		t.Fatalf("expected nil registry Get to return false")
	}
	if _, _, _, ok := nilReg.LookupReading("a", "b", "c"); ok {
		t.Fatalf("expected nil registry LookupReading to return false")
	}
}

func assertRegistryLookupAndSearch(t *testing.T, reg *plans.Registry) plans.ReadingPlan {
	t.Helper()
	list := reg.Plans()
	if len(list) != 1 || list[0].ID != "sample-plan" {
		t.Fatalf("Plans() = %+v", list)
	}
	list[0].Title = "Mutated"
	got, ok := reg.Get("sample-plan")
	if !ok || got.Title != "Sample Reading Plan" {
		t.Fatalf("Plans() should return a copy, got %+v", got)
	}

	if hits := reg.Search("SAMPLE"); len(hits) != 1 || hits[0].ID != "sample-plan" {
		t.Fatalf("Search(SAMPLE) = %+v", hits)
	}
	if hits := reg.Search("   "); hits != nil {
		t.Fatalf("Search(blank) = %+v", hits)
	}
	if hits := reg.Search("nonexistent"); len(hits) != 0 {
		t.Fatalf("Search(nonexistent) = %+v", hits)
	}
	if _, _, _, ok := reg.LookupReading("sample-plan", "w01-d1", "missing"); ok {
		t.Fatalf("expected missing reading")
	}
	if _, _, _, ok := reg.LookupReading("sample-plan", "missing", "first"); ok {
		t.Fatalf("expected missing entry")
	}
	if _, _, _, ok := reg.LookupReading("missing", "w01-d1", "first"); ok {
		t.Fatalf("expected missing plan")
	}
	return got
}

func assertActiveRangesAndFiltering(t *testing.T, reg *plans.Registry, got plans.ReadingPlan) {
	t.Helper()
	_, entry, rd, ok := reg.LookupReading("sample-plan", "w01-d1", "first")
	if !ok || entry.ID != "w01-d1" || rd.ID != "first" {
		t.Fatalf("LookupReading hit failed: ok=%v entry=%+v rd=%+v", ok, entry, rd)
	}

	// ActiveRanges preserves original slice indices when optional range is omitted.
	activeNoOpt := rd.ActiveRanges(false)
	if len(activeNoOpt) != 2 || activeNoOpt[0].Index != 0 || activeNoOpt[1].Index != 2 {
		t.Fatalf("ActiveRanges(false) = %+v", activeNoOpt)
	}
	activeWithOpt := rd.ActiveRanges(true)
	if len(activeWithOpt) != 3 || activeWithOpt[1].Index != 1 {
		t.Fatalf("ActiveRanges(true) = %+v", activeWithOpt)
	}
	if (plans.PlanReading{}).Book() != "" {
		t.Fatalf("empty reading Book() should be empty")
	}

	// FilteredSections preserves scheduled order and filters daily + track.
	semi := got.FilteredSections(false, "semi-continuous")
	if len(semi) != 1 || len(semi[0].Entries) != 1 {
		t.Fatalf("semi filtered = %+v", semi)
	}
	ids := []string{semi[0].Entries[0].Readings[0].ID, semi[0].Entries[0].Readings[1].ID}
	if !slices.Equal(ids, []string{"chr-2", "first"}) {
		t.Fatalf("expected exact order [chr-2 first], got %v", ids)
	}
	untracked := got.FilteredSections(true, "")
	if len(untracked) != 2 || len(untracked[0].Entries[0].Readings) != 1 || untracked[0].Entries[0].Readings[0].ID != "chr-2" {
		t.Fatalf("untracked filtered = %+v", untracked)
	}
}

func assertIdentifierHelpers(t *testing.T) {
	t.Helper()
	if plans.CanonicalWorkID("rcl") != "reading-plan/rcl" {
		t.Fatalf("CanonicalWorkID mismatch")
	}
	if plans.CanonicalUnitKey("a-advent-1", "gospel") != "a-advent-1/gospel" {
		t.Fatalf("CanonicalUnitKey mismatch")
	}
	if plans.WorkRef("rcl", "eng_bsb") != "plan/rcl/eng_bsb" {
		t.Fatalf("WorkRef mismatch")
	}
	if plans.UnitID("rcl", "eng_bsb", "a-advent-1", "gospel") != "plan/rcl/eng_bsb/a-advent-1/gospel" {
		t.Fatalf("UnitID mismatch")
	}
}
