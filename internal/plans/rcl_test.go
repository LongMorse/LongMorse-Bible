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

func TestRCLInvariants(t *testing.T) {
	reg, err := plans.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	plan, ok := reg.Get("rcl")
	if !ok {
		t.Fatalf("rcl not registered in default registry")
	}
	if len(plan.Sections) != 21 {
		t.Fatalf("sections = %d, want 21 (7 seasons x 3 years)", len(plan.Sections))
	}
	for _, sec := range plan.Sections {
		if !strings.HasSuffix(sec.Title, " (A)") &&
			!strings.HasSuffix(sec.Title, " (B)") &&
			!strings.HasSuffix(sec.Title, " (C)") {
			t.Fatalf("section title should end with year suffix: %q", sec.Title)
		}
	}

	optRanges := 0
	deuteroReadings := 0
	dailyEntries := 0
	sundayEntries := 0
	seenEntries := make(map[string]bool)

	for _, sec := range plan.Sections {
		for _, entry := range sec.Entries {
			if seenEntries[entry.ID] {
				t.Fatalf("duplicate entryId %q", entry.ID)
			}
			seenEntries[entry.ID] = true
			if entry.IsDaily {
				dailyEntries++
			} else {
				sundayEntries++
			}
			seenReadingID := make(map[string]bool, len(entry.Readings))
			for _, rd := range entry.Readings {
				if seenReadingID[rd.ID] {
					t.Fatalf("duplicate readingId %q in %q", rd.ID, entry.ID)
				}
				seenReadingID[rd.ID] = true
				if len(rd.Ranges) == 0 {
					t.Fatalf("reading %s/%s has no ranges", entry.ID, rd.ID)
				}
				book := rd.Ranges[0].Book
				maxCh, isProt := protestantChapterCounts[book]
				isDeut := deuteroBooks[book]
				if !isProt && !isDeut {
					t.Fatalf("unknown USX book code %q in %s/%s", book, entry.ID, rd.ID)
				}
				if isDeut {
					deuteroReadings++
				}
				for _, ref := range rd.Ranges {
					if ref.Book != book {
						t.Fatalf("reading %s/%s mixes books %s and %s", entry.ID, rd.ID, book, ref.Book)
					}
					if ref.Chapter <= 0 || (isProt && ref.Chapter > maxCh) {
						t.Fatalf("out-of-range chapter %s %d in %s/%s", book, ref.Chapter, entry.ID, rd.ID)
					}
					if ref.VerseFrom < 0 || ref.VerseTo < 0 || (ref.VerseFrom > 0 && ref.VerseTo > 0 && ref.VerseFrom > ref.VerseTo) {
						t.Fatalf("invalid verse range %+v in %s/%s", ref, entry.ID, rd.ID)
					}
					if ref.Optional {
						optRanges++
					}
				}
				// Verify ActiveRanges(false) keeps original slice indices.
				if slices.ContainsFunc(rd.Ranges, func(r plans.PassageRef) bool { return r.Optional }) {
					filtered := rd.ActiveRanges(false)
					for _, ir := range filtered {
						if ir.Ref != rd.Ranges[ir.Index] {
							t.Fatalf("ActiveRanges index mismatch in %s/%s", entry.ID, rd.ID)
						}
					}
				}
			}
		}
	}

	if sundayEntries < 200 || dailyEntries < 800 {
		t.Fatalf("unexpected entry counts: sundays=%d daily=%d", sundayEntries, dailyEntries)
	}
	if optRanges == 0 {
		t.Fatalf("expected optional bracketed/parenthesized verse ranges in RCL")
	}
	if deuteroReadings == 0 {
		t.Fatalf("expected deuterocanonical readings in RCL")
	}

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
			sE := semi[si].Entries[ei]
			cE := comp[si].Entries[ei]
			if sE.ID != cE.ID {
				t.Fatalf("entry order mismatch: %s vs %s", sE.ID, cE.ID)
			}
			sIDs := make(map[string]bool)
			for _, r := range sE.Readings {
				sIDs[r.ID] = true
			}
			cIDs := make(map[string]bool)
			for _, r := range cE.Readings {
				cIDs[r.ID] = true
			}
			if sIDs["first-sc"] && cIDs["first-comp"] {
				foundDual = true
			}
			if sIDs["gospel"] != cIDs["gospel"] {
				t.Fatalf("shared gospel reading differed across tracks in %s", sE.ID)
			}
		}
	}
	if !foundDual {
		t.Fatalf("expected at least one Ordinary Time entry with paired first-sc / first-comp readings")
	}
}
