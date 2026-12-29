package plans_test

import (
	"slices"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/plans"
)

var protestantChapterCounts = map[string]int{
	"gen": 50, "exo": 40, "lev": 27, "num": 36, "deu": 34,
	"jos": 24, "jdg": 21, "rut": 4, "1sa": 31, "2sa": 24,
	"1ki": 22, "2ki": 25, "1ch": 29, "2ch": 36, "ezr": 10,
	"neh": 13, "est": 10, "job": 42, "psa": 150, "pro": 31,
	"ecc": 12, "sng": 8, "isa": 66, "jer": 52, "lam": 5,
	"ezk": 48, "dan": 12, "hos": 14, "jol": 3, "amo": 9,
	"oba": 1, "jon": 4, "mic": 7, "nam": 3, "hab": 3,
	"zep": 3, "hag": 2, "zec": 14, "mal": 4,
	"mat": 28, "mrk": 16, "luk": 24, "jhn": 21, "act": 28,
	"rom": 16, "1co": 16, "2co": 13, "gal": 6, "eph": 6,
	"php": 4, "col": 4, "1th": 5, "2th": 3, "1ti": 6,
	"2ti": 4, "tit": 3, "phm": 1, "heb": 13, "jas": 5,
	"1pe": 5, "2pe": 3, "1jn": 5, "2jn": 1, "3jn": 1,
	"jud": 1, "rev": 22,
}

type fiveDayChapterKey struct {
	book string
	ch   int
}

func TestFiveDay2027Invariants(t *testing.T) {
	reg, err := plans.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	plan, ok := reg.Get("five-day-2027")
	if !ok {
		t.Fatalf("five-day-2027 not registered")
	}
	if len(plan.Sections) != 52 {
		t.Fatalf("weeks = %d, want 52", len(plan.Sections))
	}

	seen := make(map[fiveDayChapterKey]int, 1189)
	totalEntries := 0
	ntCountFull := 0
	for _, sec := range plan.Sections {
		if len(sec.Entries) != 5 {
			t.Fatalf("section %s has %d entries, want 5", sec.ID, len(sec.Entries))
		}
		totalEntries += len(sec.Entries)
		for _, entry := range sec.Entries {
			ntCountFull += assertFiveDayEntry(t, entry, seen)
		}
	}
	if totalEntries != 260 {
		t.Fatalf("total entries = %d, want 260", totalEntries)
	}
	assertFiveDayChapterCoverage(t, seen)
	assertFiveDaySpecialReadings(t, reg)
	assertFiveDayNTTrack(t, plan, ntCountFull)
}

func assertFiveDayEntry(t *testing.T, entry plans.PlanEntry, seen map[fiveDayChapterKey]int) int {
	t.Helper()
	seenReadingID := make(map[string]bool, len(entry.Readings))
	ntCount := 0
	for _, rd := range entry.Readings {
		if seenReadingID[rd.ID] {
			t.Fatalf("duplicate reading ID %s in %s", rd.ID, entry.ID)
		}
		seenReadingID[rd.ID] = true
		if len(rd.Ranges) == 0 {
			t.Fatalf("reading %s/%s has no ranges", entry.ID, rd.ID)
		}
		if rd.MatchesTrack("nt") {
			ntCount++
		}
		assertFiveDayRanges(t, entry.ID, rd, seen)
	}
	return ntCount
}

func assertFiveDayRanges(t *testing.T, entryID string, rd plans.PlanReading, seen map[fiveDayChapterKey]int) {
	t.Helper()
	book := rd.Ranges[0].Book
	maxCh, validBook := protestantChapterCounts[book]
	if !validBook {
		t.Fatalf("unknown Protestant book code %q in %s/%s", book, entryID, rd.ID)
	}
	for _, ref := range rd.Ranges {
		if ref.Book != book {
			t.Fatalf("reading %s/%s mixes books %s and %s", entryID, rd.ID, book, ref.Book)
		}
		if ref.Chapter < 1 || ref.Chapter > maxCh {
			t.Fatalf("out-of-range chapter %s %d in %s/%s", book, ref.Chapter, entryID, rd.ID)
		}
		if ref.VerseFrom != 0 || ref.VerseTo != 0 || ref.Optional {
			t.Fatalf("five-day-2027 must be whole chapters only: %+v", ref)
		}
		seen[fiveDayChapterKey{book, ref.Chapter}]++
	}
}

func assertFiveDayChapterCoverage(t *testing.T, seen map[fiveDayChapterKey]int) {
	t.Helper()
	if len(seen) != 1189 {
		t.Fatalf("unique chapters = %d, want 1189", len(seen))
	}
	for book, maxCh := range protestantChapterCounts {
		for ch := 1; ch <= maxCh; ch++ {
			if seen[fiveDayChapterKey{book, ch}] != 1 {
				t.Fatalf("chapter %s %d count = %d, want 1", book, ch, seen[fiveDayChapterKey{book, ch}])
			}
		}
	}
}

func assertFiveDaySpecialReadings(t *testing.T, reg *plans.Registry) {
	t.Helper()
	// Verify exact non-canonical chapter ordering is preserved.
	_, _, jer, ok := reg.LookupReading("five-day-2027", "w41-d1", "jer-27-28-29-24")
	if !ok {
		t.Fatalf("missing w41-d1/jer-27-28-29-24")
	}
	gotJer := []int{jer.Ranges[0].Chapter, jer.Ranges[1].Chapter, jer.Ranges[2].Chapter, jer.Ranges[3].Chapter}
	if !slices.Equal(gotJer, []int{27, 28, 29, 24}) {
		t.Fatalf("jer order = %v, want [27 28 29 24]", gotJer)
	}
	_, _, psa, ok := reg.LookupReading("five-day-2027", "w20-d5", "psa-51-32")
	if !ok {
		t.Fatalf("missing w20-d5/psa-51-32")
	}
	if psa.Ranges[0].Chapter != 51 || psa.Ranges[1].Chapter != 32 {
		t.Fatalf("psa order = %+v, want [51 32]", psa.Ranges)
	}

	// Verify bare multi-chapter books expanded completely.
	_, _, hag, ok := reg.LookupReading("five-day-2027", "w47-d3", "hag")
	if !ok || len(hag.Ranges) != 2 {
		t.Fatalf("haggai expansion unexpected: ok=%v %+v", ok, hag)
	}
	_, _, mal, ok := reg.LookupReading("five-day-2027", "w50-d2", "mal")
	if !ok || len(mal.Ranges) != 4 {
		t.Fatalf("malachi expansion unexpected: ok=%v %+v", ok, mal)
	}
}

func assertFiveDayNTTrack(t *testing.T, plan plans.ReadingPlan, ntCountFull int) {
	t.Helper()
	// Verify NT-only track preserves exact reading IDs and excludes all OT readings.
	ntSections := plan.FilteredSections(true, "nt")
	ntCount := 0
	for _, sec := range ntSections {
		for _, entry := range sec.Entries {
			for _, rd := range entry.Readings {
				ntCount++
				if !slices.Contains(rd.Tracks, "nt") {
					t.Fatalf("OT reading leaked into nt track: %s/%s", entry.ID, rd.ID)
				}
			}
		}
	}
	if ntCount != ntCountFull || ntCount != 260 {
		t.Fatalf("nt track reading count = %d (full match %d), want 260", ntCount, ntCountFull)
	}
}
