package usx_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func docPlayableWords(doc *usx.Document) string {
	var parts []string
	for _, b := range doc.Blocks {
		parts = append(parts, runsText(b.Runs))
		for _, line := range b.Lines {
			parts = append(parts, runsText(line))
		}
	}
	return normalizeCompareText(strings.Join(parts, " "))
}

func runsText(runs []usx.Run) string {
	var parts []string
	for _, r := range runs {
		if r.Kind == "text" {
			parts = append(parts, r.Text)
		}
	}
	return strings.Join(parts, " ")
}

func normalizeCompareText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func collectAnnotations(doc *usx.Document, annType string) []usx.Run {
	var out []usx.Run
	for _, b := range doc.Blocks {
		out = appendMatchingRuns(out, b.Runs, annType)
		for _, line := range b.Lines {
			out = appendMatchingRuns(out, line, annType)
		}
	}
	return out
}

func appendMatchingRuns(dst, src []usx.Run, annType string) []usx.Run {
	for _, r := range src {
		if r.Kind == "annotation" && r.AnnotationType == annType {
			dst = append(dst, r)
		}
	}
	return dst
}

func TestHelloAO_DifferentialParity_BSB(t *testing.T) {
	cases := []struct {
		name        string
		book        string
		chapter     int
		jsonFile    string
		usxFile     string
		wantSuper   bool
		wantMinText int
	}{
		{
			name:        "3jn_1_prose_and_headings",
			book:        "3JN",
			chapter:     1,
			jsonFile:    "helloao_bsb_3jn_1.json",
			usxFile:     "usx_bsb_3jn_1.usx",
			wantMinText: 500,
		},
		{
			name:        "psa_3_superscription_and_poetry",
			book:        "PSA",
			chapter:     3,
			jsonFile:    "helloao_bsb_psa_3.json",
			usxFile:     "usx_bsb_psa_3.usx",
			wantSuper:   true,
			wantMinText: 200,
		},
		{
			name:        "gen_1_long_prose_and_refrains",
			book:        "GEN",
			chapter:     1,
			jsonFile:    "helloao_bsb_gen_1.json",
			usxFile:     "usx_bsb_gen_1.usx",
			wantMinText: 2000,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref := usx.PassageRef{Book: tc.book, Chapter: tc.chapter}
			hDoc, err := usx.AssembleHelloAOChapter("bible", "u1", "en", tc.name, loadFixture(t, tc.jsonFile), ref)
			if err != nil {
				t.Fatalf("AssembleHelloAOChapter: %v", err)
			}
			uDoc, err := usx.AssembleChapter("bible", "u1", "en", tc.name, loadFixture(t, tc.usxFile), ref)
			if err != nil {
				t.Fatalf("AssembleChapter: %v", err)
			}
			assertParity(t, hDoc, uDoc, tc.wantSuper, tc.wantMinText)
		})
	}
}

func assertParity(t *testing.T, hDoc, uDoc *usx.Document, wantSuper bool, wantMinText int) {
	t.Helper()
	hText := docPlayableWords(hDoc)
	uText := docPlayableWords(uDoc)
	if len(hText) < wantMinText {
		t.Fatalf("helloao playable text too short: %d", len(hText))
	}
	if hText != uText {
		t.Fatalf("playable text mismatch\nhelloao: %s\nusx:     %s", hText[:min(240, len(hText))], uText[:min(240, len(uText))])
	}
	hVerses := collectAnnotations(hDoc, "verse")
	uVerses := collectAnnotations(uDoc, "verse")
	if len(hVerses) != len(uVerses) {
		t.Fatalf("verse annotation count mismatch: helloao=%d usx=%d", len(hVerses), len(uVerses))
	}
	if wantSuper {
		hSupers := collectAnnotations(hDoc, "superscription")
		if len(hSupers) != 1 || hSupers[0].Playability != "visual-only" {
			t.Fatalf("expected 1 visual-only superscription, got %+v", hSupers)
		}
	}
}

func TestHelloAO_KeySectionHeadings(t *testing.T) {
	data := loadFixture(t, "helloao_bsb_3jn_1.json")
	ref := usx.PassageRef{Book: "3JN", Chapter: 1}

	visual, err := usx.AssembleHelloAOChapter("bible", "u1", "en", "3 John 1", data, ref, usx.AssembleOptions{KeySectionHeadings: false})
	if err != nil {
		t.Fatalf("visual AssembleHelloAOChapter: %v", err)
	}
	keyed, err := usx.AssembleHelloAOChapter("bible", "u1", "en", "3 John 1", data, ref, usx.AssembleOptions{KeySectionHeadings: true})
	if err != nil {
		t.Fatalf("keyed AssembleHelloAOChapter: %v", err)
	}
	vHeads := collectAnnotations(visual, "heading")
	kHeads := collectAnnotations(keyed, "heading")
	if len(vHeads) == 0 || len(vHeads) != len(kHeads) {
		t.Fatalf("unexpected heading counts: visual=%d keyed=%d", len(vHeads), len(kHeads))
	}
	if vHeads[0].Playability != "visual-only" || kHeads[0].Playability != "keyed" {
		t.Fatalf("unexpected playability: visual=%s keyed=%s", vHeads[0].Playability, kHeads[0].Playability)
	}
}

func TestHelloAO_HebrewSubtitleAndRangeFilter(t *testing.T) {
	data := loadFixture(t, "helloao_webu_psa_3.json")

	full, err := usx.AssembleHelloAOChapter("bible", "u1", "en", "Psalm 3", data, usx.PassageRef{Book: "PSA", Chapter: 3})
	if err != nil {
		t.Fatalf("full AssembleHelloAOChapter: %v", err)
	}
	supers := collectAnnotations(full, "superscription")
	if len(supers) != 1 || supers[0].Playability != "visual-only" {
		t.Fatalf("expected 1 visual-only superscription, got %+v", supers)
	}

	sliced, err := usx.AssembleHelloAOChapter("bible", "u1", "en", "Psalm 3:2-3", data, usx.PassageRef{Book: "PSA", Chapter: 3, VerseFrom: 2, VerseTo: 3})
	if err != nil {
		t.Fatalf("sliced AssembleHelloAOChapter: %v", err)
	}
	if got := collectAnnotations(sliced, "superscription"); len(got) != 0 {
		t.Fatalf("expected superscription excluded when VerseFrom > 1, got %+v", got)
	}
	verses := collectAnnotations(sliced, "verse")
	if len(verses) != 2 || verses[0].Label != "2" || verses[1].Label != "3" {
		t.Fatalf("expected verses 2 and 3, got %+v", verses)
	}
}

func TestHelloAO_Mat5WordsOfJesusAndPoetry(t *testing.T) {
	doc, err := usx.AssembleHelloAOChapter("bible", "u1", "en", "Matthew 5", loadFixture(t, "helloao_bsb_mat_5.json"), usx.PassageRef{Book: "MAT", Chapter: 5})
	if err != nil {
		t.Fatalf("AssembleHelloAOChapter: %v", err)
	}
	text := docPlayableWords(doc)
	if !strings.Contains(text, "blessed are the poor in spirit") {
		t.Fatalf("expected Beatitudes text in Matthew 5")
	}
	hasPoetry := false
	for _, b := range doc.Blocks {
		if b.Kind == "poetry" {
			hasPoetry = true
			break
		}
	}
	if !hasPoetry {
		t.Fatalf("expected poetry block in Matthew 5")
	}
}

func TestHelloAO_DeuterocanonicalWisdom1(t *testing.T) {
	doc, err := usx.AssembleHelloAOChapter("bible", "u1", "en", "Wisdom 1", loadFixture(t, "helloao_dra_wis_1.json"), usx.PassageRef{Book: "WIS", Chapter: 1})
	if err != nil {
		t.Fatalf("AssembleHelloAOChapter: %v", err)
	}
	verses := collectAnnotations(doc, "verse")
	if len(verses) == 0 {
		t.Fatalf("expected verse annotations in Wisdom 1")
	}
	if !strings.Contains(docPlayableWords(doc), "love justice") {
		t.Fatalf("expected Wisdom 1:1 text")
	}
}

func TestHelloAO_PassagesOptionsAndErrors(t *testing.T) {
	sample := []byte(`{
		"chapter": {
			"number": 1,
			"content": [
				{"type": "heading", "content": ["Title"]},
				{"type": "verse", "number": "1a", "content": ["First part.", {"noteId": 0}]},
				{"type": "verse", "number": 2, "content": ["Second verse."]}
			]
		}
	}`)
	key := usx.HelloAOChapterKey{Book: "TST", Chapter: 1}
	doc, err := usx.AssembleHelloAOPassages(
		"bible", "plan-1", "en", "Test",
		map[usx.HelloAOChapterKey][]byte{key: sample},
		[]usx.PassageRef{{Book: "tst", Chapter: 1, VerseFrom: 1, VerseTo: 1}},
		usx.AssembleOptions{BlockIDPrefix: "p1", RangeIndices: []int{3}},
	)
	if err != nil {
		t.Fatalf("AssembleHelloAOPassages: %v", err)
	}
	if len(doc.Blocks) == 0 || !strings.HasPrefix(doc.Blocks[0].BlockID, "p1-r3-b-") {
		t.Fatalf("expected BlockIDPrefix p1-r3-b-, got %+v", doc.Blocks)
	}
	if got := collectAnnotations(doc, "heading"); len(got) != 1 || got[0].Label != "Title" {
		t.Fatalf("expected heading Title to be preserved for included verse 1a, got %+v", got)
	}
	if len(doc.Warnings) == 0 || !strings.Contains(doc.Warnings[0], "sub-verse marker 1a") {
		t.Fatalf("expected sub-verse warning, got %+v", doc.Warnings)
	}

	// Missing chapter key.
	if _, err := usx.AssembleHelloAOPassages("bible", "u", "en", "T", nil, []usx.PassageRef{{Book: "GEN", Chapter: 1}}); !errors.Is(err, usx.ErrChapterNotFound) {
		t.Fatalf("expected ErrChapterNotFound for missing key, got %v", err)
	}
	// Empty slice.
	if _, err := usx.AssembleHelloAOChapter("bible", "u", "en", "T", sample, usx.PassageRef{Book: "TST", Chapter: 1, VerseFrom: 99, VerseTo: 99}); !errors.Is(err, usx.ErrChapterNotFound) {
		t.Fatalf("expected ErrChapterNotFound for empty slice, got %v", err)
	}
	// Malformed JSON.
	if _, err := usx.AssembleHelloAOChapter("bible", "u", "en", "T", []byte("{bad"), usx.PassageRef{Book: "TST", Chapter: 1}); !errors.Is(err, usx.ErrMalformedJSON) {
		t.Fatalf("expected ErrMalformedJSON, got %v", err)
	}
}
