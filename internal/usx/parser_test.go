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

	if _, err := usx.AssembleChapter("bible", "eng_bsb/3jn/9", "en", "3 John 9", []byte(sampleUSX), usx.PassageRef{Book: "3jn", Chapter: 9}); !errors.Is(err, usx.ErrChapterNotFound) {
		t.Fatalf("expected ErrChapterNotFound, got %v", err)
	}
	if _, err := usx.ListChapters([]byte("<usx><broken")); !errors.Is(err, usx.ErrMalformedXML) {
		t.Fatalf("expected ErrMalformedXML, got %v", err)
	}
}
