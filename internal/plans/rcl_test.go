package plans_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/plans"
)

var deuteroBooks = map[string]bool{
	"wis": true, "sir": true, "bar": true, "tob": true,
	"jdt": true, "1ma": true, "2ma": true, "esg": true,
}

type rclCounts struct {
	optRanges       int
	deuteroReadings int
	dailyEntries    int
	sundayEntries   int
}

func TestRCLInvariants(t *testing.T) {
	reg, err := plans.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	plan, ok := reg.Get("rcl")
	if !ok {
		t.Fatalf("rcl not registered in default registry")
	}
	assertRCLSectionTitles(t, plan.Sections)

	seenEntries := make(map[string]bool)
	var counts rclCounts
	for _, sec := range plan.Sections {
		for _, entry := range sec.Entries {
			assertRCLEntry(t, entry, seenEntries, &counts)
		}
	}

	if counts.sundayEntries < 200 || counts.dailyEntries < 800 {
		t.Fatalf("unexpected entry counts: sundays=%d daily=%d", counts.sundayEntries, counts.dailyEntries)
	}
	if counts.optRanges == 0 {
		t.Fatalf("expected optional bracketed/parenthesized verse ranges in RCL")
	}
	if counts.deuteroReadings == 0 {
		t.Fatalf("expected deuterocanonical readings in RCL")
	}
	assertRCLTracks(t, plan)
}

func assertRCLSectionTitles(t *testing.T, sections []plans.PlanSection) {
	t.Helper()
	if len(sections) != 21 {
		t.Fatalf("sections = %d, want 21 (7 seasons x 3 years)", len(sections))
	}
	for _, sec := range sections {
		if !strings.HasSuffix(sec.Title, " (A)") &&
			!strings.HasSuffix(sec.Title, " (B)") &&
			!strings.HasSuffix(sec.Title, " (C)") {
			t.Fatalf("section title should end with year suffix: %q", sec.Title)
		}
	}
}

func assertRCLEntry(t *testing.T, entry plans.PlanEntry, seenEntries map[string]bool, counts *rclCounts) {
	t.Helper()
	if seenEntries[entry.ID] {
		t.Fatalf("duplicate entryId %q", entry.ID)
	}
	seenEntries[entry.ID] = true
	if entry.IsDaily {
		counts.dailyEntries++
	} else {
		counts.sundayEntries++
	}
	seenReadingID := make(map[string]bool, len(entry.Readings))
	for _, rd := range entry.Readings {
		assertRCLReading(t, entry.ID, rd, seenReadingID, counts)
	}
}

func assertRCLReading(t *testing.T, entryID string, rd plans.PlanReading, seenReadingID map[string]bool, counts *rclCounts) {
	t.Helper()
	if seenReadingID[rd.ID] {
		t.Fatalf("duplicate readingId %q in %q", rd.ID, entryID)
	}
	seenReadingID[rd.ID] = true
	if len(rd.Ranges) == 0 {
		t.Fatalf("reading %s/%s has no ranges", entryID, rd.ID)
	}
	book := rd.Ranges[0].Book
	maxCh, isProt := protestantChapterCounts[book]
	isDeut := deuteroBooks[book]
	if !isProt && !isDeut {
		t.Fatalf("unknown USX book code %q in %s/%s", book, entryID, rd.ID)
	}
	if isDeut {
		counts.deuteroReadings++
	}
	for _, ref := range rd.Ranges {
		counts.optRanges += assertRCLRange(t, entryID, rd.ID, book, maxCh, isProt, ref)
	}
	// Verify ActiveRanges(false) keeps original slice indices.
	if slices.ContainsFunc(rd.Ranges, func(r plans.PassageRef) bool { return r.Optional }) {
		for _, ir := range rd.ActiveRanges(false) {
			if ir.Ref != rd.Ranges[ir.Index] {
				t.Fatalf("ActiveRanges index mismatch in %s/%s", entryID, rd.ID)
			}
		}
	}
}

func assertRCLRange(t *testing.T, entryID, rdID, book string, maxCh int, isProt bool, ref plans.PassageRef) int {
	t.Helper()
	if ref.Book != book {
		t.Fatalf("reading %s/%s mixes books %s and %s", entryID, rdID, book, ref.Book)
	}
	if ref.Chapter <= 0 || (isProt && ref.Chapter > maxCh) {
		t.Fatalf("out-of-range chapter %s %d in %s/%s", book, ref.Chapter, entryID, rdID)
	}
	if ref.VerseFrom < 0 || ref.VerseTo < 0 || (ref.VerseFrom > 0 && ref.VerseTo > 0 && ref.VerseFrom > ref.VerseTo) {
		t.Fatalf("invalid verse range %+v in %s/%s", ref, entryID, rdID)
	}
	if ref.Optional {
		return 1
	}
	return 0
}

func assertRCLTracks(t *testing.T, plan plans.ReadingPlan) {
	t.Helper()
	// Verify both OT tracks yield distinct track-specific readings while keeping
	// shared readings (second/gospel) identical within each occasion.
	semi := plan.FilteredSections(false, "semi-continuous")
	comp := plan.FilteredSections(false, "complementary")
	if len(semi) != len(comp) {
		t.Fatalf("track section count mismatch: semi=%d comp=%d", len(semi), len(comp))
	}
	foundDual := false
	for si := range semi {
		for ei := range semi[si].Entries {
			if assertRCLDualEntry(t, semi[si].Entries[ei], comp[si].Entries[ei]) {
				foundDual = true
			}
		}
	}
	if !foundDual {
		t.Fatalf("expected at least one Ordinary Time entry with paired first-sc / first-comp readings")
	}
}

func assertRCLDualEntry(t *testing.T, sE, cE plans.PlanEntry) bool {
	t.Helper()
	if sE.ID != cE.ID {
		t.Fatalf("entry order mismatch: %s vs %s", sE.ID, cE.ID)
	}
	sIDs := readingIDSet(sE.Readings)
	cIDs := readingIDSet(cE.Readings)
	if sIDs["gospel"] != cIDs["gospel"] {
		t.Fatalf("shared gospel reading differed across tracks in %s", sE.ID)
	}
	return sIDs["first-sc"] && cIDs["first-comp"]
}

func readingIDSet(readings []plans.PlanReading) map[string]bool {
	ids := make(map[string]bool, len(readings))
	for _, r := range readings {
		ids[r.ID] = true
	}
	return ids
}
