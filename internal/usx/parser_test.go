package usx_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

const sampleUSX = `<?xml version="1.0" encoding="utf-8"?>
<usx version="3.0">
  <book code="3JN" style="id">Sample</book>
  <para style="h">3 John</para>
  <chapter number="1" style="c" sid="3JN 1" />
  <para style="s1">A Greeting</para>
  <para style="r">(2 John 1:1-3)</para>
  <para style="p"><verse number="1" style="v" sid="3JN 1:1" /><char style="w" strong="G3588">The</char> elder,</para>
  <para style="p" vid="3JN 1:1">to Gaius.<verse eid="3JN 1:1" /></para>
  <para style="q1"><verse number="2-3" style="v" sid="3JN 1:2-3" />Beloved, peace to you.<verse eid="3JN 1:2-3" /></para>
  <note caller="+" style="f"><char style="ft">Footnote text</char></note>
  <chapter eid="3JN 1" />
</usx>`

func TestListChaptersAndAssembleChapter(t *testing.T) {
	chaps, err := usx.ListChapters([]byte(sampleUSX))
	if err != nil || len(chaps) != 1 || chaps[0] != 1 {
		t.Fatalf("ListChapters = (%v, %v), want [1]", chaps, err)
	}
	doc, err := usx.AssembleChapter("bible", "eng_bsb/3jn/1", "en", "3 John 1", []byte(sampleUSX), usx.PassageRef{
		Book:    "3jn",
		Chapter: 1,
	})
	if err != nil {
		t.Fatalf("AssembleChapter: %v", err)
	}
	if doc.SchemaVersion != 1 || len(doc.Blocks) < 3 {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	if doc.Blocks[0].Kind != "heading" || doc.Blocks[0].Runs[0].Label != "A Greeting" || doc.Blocks[0].Runs[0].Playability != "visual-only" {
		t.Fatalf("expected visual-only heading block first, got %+v", doc.Blocks[0])
	}
	if doc.Blocks[1].Kind != "prose" || doc.Blocks[1].Runs[0].AnnotationType != "verse" || doc.Blocks[1].Runs[0].Label != "1" {
		t.Fatalf("expected prose block with verse 1 annotation, got %+v", doc.Blocks[1])
	}
	if !strings.Contains(doc.Blocks[1].Runs[1].Text, "The elder,") {
		t.Fatalf("expected Strong's char inner text extracted, got %+v", doc.Blocks[1].Runs[1])
	}
	last := doc.Blocks[len(doc.Blocks)-1]
	if last.Kind != "poetry" || last.Lines[0][0].Label != "2-3" {
		t.Fatalf("expected poetry block with verse range 2-3, got %+v", last)
	}
	assertSampleChapterKeyedAndErrors(t)
}

func assertSampleChapterKeyedAndErrors(t *testing.T) {
	t.Helper()
	keyedDoc, err := usx.AssembleChapter("bible", "eng_bsb/3jn/1", "en", "3 John 1", []byte(sampleUSX), usx.PassageRef{
		Book:    "3jn",
		Chapter: 1,
	}, usx.AssembleOptions{KeySectionHeadings: true})
	if err != nil {
		t.Fatalf("AssembleChapter(keyed): %v", err)
	}
	if keyedDoc.Blocks[0].Kind != "heading" || keyedDoc.Blocks[0].Runs[0].Playability != "keyed" {
		t.Fatalf("expected keyed heading block, got %+v", keyedDoc.Blocks[0])
	}
	if _, err := usx.AssembleChapter("bible", "eng_bsb/3jn/9", "en", "3 John 9", []byte(sampleUSX), usx.PassageRef{Book: "3jn", Chapter: 9}); !errors.Is(err, usx.ErrChapterNotFound) {
		t.Fatalf("expected ErrChapterNotFound, got %v", err)
	}
	if _, err := usx.ListChapters([]byte("<usx><broken")); !errors.Is(err, usx.ErrMalformedXML) {
		t.Fatalf("expected ErrMalformedXML, got %v", err)
	}
}

const rangedUSX = `<?xml version="1.0" encoding="utf-8"?>
<usx version="3.0">
  <book code="PSA" style="id">Psalms</book>
  <chapter number="1" style="c" sid="PSA 1" />
  <para style="s1">Excluded Heading</para>
  <para style="d">A Psalm of David.</para>
  <para style="p"><verse number="1a" style="v" sid="PSA 1:1a" />First half <verse eid="PSA 1:1a" /><verse number="1b" style="v" sid="PSA 1:1b" />second half.<verse eid="PSA 1:1b" /></para>
  <para style="s1">Included Heading</para>
  <para style="q1"><verse number="2-4" style="v" sid="PSA 1:2-4" />Combined verses two to four.<verse eid="PSA 1:2-4" /></para>
  <para style="p"><verse number="5" style="v" sid="PSA 1:5" />Verse five.<verse eid="PSA 1:5" /></para>
  <para style="s1">Trailing Heading</para>
  <para style="p"><verse number="6" style="v" sid="PSA 1:6" />Verse six.<verse eid="PSA 1:6" /></para>
  <chapter eid="PSA 1" />
  <chapter number="2" style="c" sid="PSA 2" />
  <para style="p"><verse number="1" style="v" sid="PSA 2:1" />Chapter two verse one.<verse eid="PSA 2:1" /></para>
  <chapter eid="PSA 2" />
</usx>`

func TestVerseRangeSlicingHeadingsSuperscriptionsAndWarnings(t *testing.T) {
	assertVerseRangeSlice3To5(t)
	assertSubVerseAndSuperscription(t)
	assertOpenAndMultiRangePassages(t)
}

func assertVerseRangeSlice3To5(t *testing.T) {
	t.Helper()
	// Range 3..5 overlaps milestone 2-4, buffers "Included Heading", drops "Excluded Heading",
	// drops superscription (VerseFrom > 1), drops "Trailing Heading" and verse 6.
	doc, err := usx.AssembleChapter("bible", "plan/p/eng/e/r", "en", "Ps 1:3-5", []byte(rangedUSX), usx.PassageRef{
		Book:      "psa",
		Chapter:   1,
		VerseFrom: 3,
		VerseTo:   5,
	}, usx.AssembleOptions{BlockIDPrefix: "e-r", RangeIndices: []int{2}})
	if err != nil {
		t.Fatalf("AssembleChapter(3-5): %v", err)
	}
	if len(doc.Blocks) != 3 {
		t.Fatalf("expected 3 blocks (heading, poetry 2-4, prose 5), got %+v", doc.Blocks)
	}
	if doc.Blocks[0].BlockID != "e-r-r2-b-0001" || doc.Blocks[0].Runs[0].Label != "Included Heading" || doc.Blocks[0].Runs[0].Playability != "visual-only" {
		t.Fatalf("unexpected heading block: %+v", doc.Blocks[0])
	}
	if doc.Blocks[1].Kind != "poetry" || doc.Blocks[1].Lines[0][0].Label != "2-4" {
		t.Fatalf("unexpected poetry block: %+v", doc.Blocks[1])
	}
	if doc.Blocks[2].Kind != "prose" || doc.Blocks[2].Runs[0].Label != "5" {
		t.Fatalf("unexpected prose block: %+v", doc.Blocks[2])
	}
}

func assertSubVerseAndSuperscription(t *testing.T) {
	t.Helper()
	// Range 1..1 includes superscription (visual-only) and sub-verse markers with warnings.
	subDoc, err := usx.AssembleChapter("bible", "plan/p/eng/e/r1", "en", "Ps 1:1", []byte(rangedUSX), usx.PassageRef{
		Book:      "psa",
		Chapter:   1,
		VerseFrom: 1,
		VerseTo:   1,
	})
	if err != nil {
		t.Fatalf("AssembleChapter(1): %v", err)
	}
	if len(subDoc.Warnings) != 2 || !strings.Contains(subDoc.Warnings[0], "1a") || !strings.Contains(subDoc.Warnings[1], "1b") {
		t.Fatalf("expected sub-verse warnings, got %+v", subDoc.Warnings)
	}
	hasSuper := false
	for _, b := range subDoc.Blocks {
		if b.Kind == "heading" && len(b.Runs) > 0 && b.Runs[0].AnnotationType == "superscription" && b.Runs[0].Playability == "visual-only" {
			hasSuper = true
		}
	}
	if !hasSuper {
		t.Fatalf("expected visual-only superscription block in %+v", subDoc.Blocks)
	}
}

func assertOpenAndMultiRangePassages(t *testing.T) {
	t.Helper()
	// Open start (VerseFrom: 0, VerseTo: 1) and open end (VerseFrom: 6, VerseTo: 0).
	openStart, err := usx.AssembleChapter("bible", "u", "en", "T", []byte(rangedUSX), usx.PassageRef{Book: "psa", Chapter: 1, VerseTo: 1})
	if err != nil || len(openStart.Blocks) == 0 {
		t.Fatalf("openStart failed: %v, %+v", err, openStart)
	}
	openEnd, err := usx.AssembleChapter("bible", "u", "en", "T", []byte(rangedUSX), usx.PassageRef{Book: "psa", Chapter: 1, VerseFrom: 6})
	if err != nil || len(openEnd.Blocks) != 2 || openEnd.Blocks[1].Runs[0].Label != "6" {
		t.Fatalf("openEnd unexpected: %v, %+v", err, openEnd)
	}

	// Out-of-order chapters preserved (chapter 2 before chapter 1).
	multi, err := usx.AssemblePassages("bible", "u", "en", "Ps 2, 1:5",
		map[string][]byte{"psa": []byte(rangedUSX)},
		[]usx.PassageRef{
			{Book: "psa", Chapter: 2, VerseFrom: 1, VerseTo: 1},
			{Book: "psa", Chapter: 1, VerseFrom: 5, VerseTo: 5},
		},
		usx.AssembleOptions{BlockIDPrefix: "d1-r1", RangeIndices: []int{0, 2}},
	)
	if err != nil {
		t.Fatalf("AssemblePassages: %v", err)
	}
	if multi.Blocks[0].BlockID != "d1-r1-r0-b-0001" || multi.Blocks[1].BlockID != "d1-r1-r2-b-0001" {
		t.Fatalf("expected non-shifting range block IDs, got %s, %s", multi.Blocks[0].BlockID, multi.Blocks[1].BlockID)
	}

	// Empty verse slice yields ErrChapterNotFound.
	if _, err := usx.AssembleChapter("bible", "u", "en", "T", []byte(rangedUSX), usx.PassageRef{Book: "psa", Chapter: 1, VerseFrom: 99, VerseTo: 100}); !errors.Is(err, usx.ErrChapterNotFound) {
		t.Fatalf("expected ErrChapterNotFound for empty slice, got %v", err)
	}

	// NoticeDocument contract.
	notice := usx.NoticeDocument("bible", "u-n", "en", "Tobit 1", "Book TOB is unavailable.", "missing TOB")
	if len(notice.Blocks) != 1 || notice.Blocks[0].Runs[0].AnnotationType != "notice" || notice.Blocks[0].Runs[0].Playability != "visual-only" {
		t.Fatalf("unexpected NoticeDocument: %+v", notice)
	}
	if len(notice.Warnings) != 1 || notice.Warnings[0] != "missing TOB" {
		t.Fatalf("unexpected NoticeDocument warnings: %+v", notice.Warnings)
	}
}
