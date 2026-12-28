// Package usx parses USX 3.0 XML books using Go's stdlib encoding/xml and
// assembles LongMorseDocument units from ordered PassageRef slices.
package usx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ErrChapterNotFound is returned when a requested chapter does not exist in the book XML.
var ErrChapterNotFound = errors.New("chapter not found in USX book")

// ErrMalformedXML is returned when the USX XML cannot be parsed cleanly.
var ErrMalformedXML = errors.New("malformed USX XML")

// PassageRef identifies a contiguous passage slice within a book.
// VerseFrom == 0 means start of chapter; VerseTo == 0 means end of chapter.
type PassageRef struct {
	Book      string
	Chapter   int
	VerseFrom int
	VerseTo   int
}

// Document mirrors LongMorseDocument schemaVersion 1.
type Document struct {
	SchemaVersion int      `json:"schemaVersion"`
	PluginID      string   `json:"pluginId"`
	UnitID        string   `json:"unitId"`
	ParserVersion int      `json:"parserVersion"`
	Language      string   `json:"language"`
	Title         string   `json:"title"`
	Role          string   `json:"role"`
	Header        *Header  `json:"header,omitempty"`
	Blocks        []Block  `json:"blocks"`
	Warnings      []string `json:"warnings"`
}

// Header holds optional display and Morse-announcement headings.
type Header struct {
	Display         string `json:"display"`
	AnnounceInMorse string `json:"announceInMorse,omitempty"`
}

// Block represents a LongMorseDocument block (prose, poetry, heading, or divider).
type Block struct {
	BlockID string  `json:"blockId"`
	Kind    string  `json:"kind"`
	Level   int     `json:"level,omitempty"`
	Runs    []Run   `json:"runs,omitempty"`
	Lines   [][]Run `json:"lines,omitempty"`
}

// Run represents an inline text or annotation run.
type Run struct {
	Kind           string `json:"kind"`
	Text           string `json:"text,omitempty"`
	AnnotationType string `json:"annotationType,omitempty"`
	Label          string `json:"label,omitempty"`
	Playability    string `json:"playability,omitempty"`
}

// ListChapters returns all numeric chapter numbers present in a USX 3.0 book XML file.
func ListChapters(data []byte) ([]int, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var chapters []int
	seen := make(map[int]bool)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrMalformedXML, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "chapter" {
			continue
		}
		numStr := attrVal(se.Attr, "number")
		if numStr == "" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(numStr))
		if err != nil || n <= 0 || seen[n] {
			continue
		}
		seen[n] = true
		chapters = append(chapters, n)
	}
	return chapters, nil
}

// AssembleOptions configures optional assembly behavior for USX documents.
type AssembleOptions struct {
	KeySectionHeadings bool
}

// AssembleChapter parses a single chapter from bookUSX into a LongMorseDocument.
// Internally it delegates to AssemblePassages so non-sequential reading plans
// share the same code path.
func AssembleChapter(pluginID, unitID, language, title string, bookUSX []byte, ref PassageRef, opts ...AssembleOptions) (*Document, error) {
	return AssemblePassages(pluginID, unitID, language, title, map[string][]byte{ref.Book: bookUSX}, []PassageRef{ref}, opts...)
}

// AssemblePassages assembles an ordered slice of PassageRef values into one LongMorseDocument.
func AssemblePassages(pluginID, unitID, language, title string, books map[string][]byte, refs []PassageRef, opts ...AssembleOptions) (*Document, error) {
	var opt AssembleOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	var blocks []Block
	for _, ref := range refs {
		data, ok := books[ref.Book]
		if !ok {
			return nil, ErrChapterNotFound
		}
		chBlocks, found, err := parseChapterBlocks(data, ref, len(blocks), opt)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, ErrChapterNotFound
		}
		blocks = append(blocks, chBlocks...)
	}
	if len(blocks) == 0 {
		return nil, ErrChapterNotFound
	}
	return &Document{
		SchemaVersion: 1,
		PluginID:      pluginID,
		UnitID:        unitID,
		ParserVersion: 1,
		Language:      language,
		Title:         title,
		Role:          "bodymatter",
		Header:        &Header{Display: title, AnnounceInMorse: title},
		Blocks:        blocks,
		Warnings:      []string{},
	}, nil
}

type parserState struct {
	ref                PassageRef
	keySectionHeadings bool
	activeChap         int
	foundChap    bool
	skipDepth    int
	inPara       bool
	paraStyle    string
	curRuns      []Run
	curPoetry    [][]Run
	blocks       []Block
	blockCounter int
}

func (p *parserState) flushBlock() {
	if len(p.curRuns) == 0 {
		return
	}
	runs := compactRuns(p.curRuns)
	p.curRuns = nil
	if len(runs) == 0 {
		return
	}
	switch paraKind(p.paraStyle) {
	case "heading":
		p.blockCounter++
		p.blocks = append(p.blocks, Block{
			BlockID: fmt.Sprintf("%s-%d-b-%04d", p.ref.Book, p.ref.Chapter, p.blockCounter),
			Kind:    "heading",
			Level:   2,
			Runs:    wrapHeadingRuns(runs, p.keySectionHeadings),
		})
	case "poetry":
		p.curPoetry = append(p.curPoetry, runs)
	case "prose":
		p.flushPoetry()
		p.blockCounter++
		p.blocks = append(p.blocks, Block{
			BlockID: fmt.Sprintf("%s-%d-b-%04d", p.ref.Book, p.ref.Chapter, p.blockCounter),
			Kind:    "prose",
			Runs:    runs,
		})
	}
}

func (p *parserState) flushPoetry() {
	if len(p.curPoetry) == 0 {
		return
	}
	p.blockCounter++
	p.blocks = append(p.blocks, Block{
		BlockID: fmt.Sprintf("%s-%d-b-%04d", p.ref.Book, p.ref.Chapter, p.blockCounter),
		Kind:    "poetry",
		Lines:   p.curPoetry,
	})
	p.curPoetry = nil
}

func parseChapterBlocks(data []byte, ref PassageRef, _ int, opt AssembleOptions) ([]Block, bool, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	p := parserState{
		ref:                ref,
		keySectionHeadings: opt.KeySectionHeadings,
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, fmt.Errorf("%w: %v", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			p.handleStart(t)
		case xml.EndElement:
			p.handleEnd(t)
		case xml.CharData:
			p.handleText(string(t))
		}
	}
	p.flushBlock()
	p.flushPoetry()
	return p.blocks, p.foundChap, nil
}

func (p *parserState) handleStart(se xml.StartElement) {
	if p.skipDepth > 0 {
		p.skipDepth++
		return
	}
	switch se.Name.Local {
	case "chapter":
		p.handleChapterStart(se.Attr)
	case "para":
		p.handleParaStart(se.Attr)
	case "note", "figure":
		p.skipDepth = 1
	case "verse":
		p.handleVerseStart(se.Attr)
	}
}

func (p *parserState) handleChapterStart(attrs []xml.Attr) {
	if numStr := attrVal(attrs, "number"); numStr != "" {
		n, err := strconv.Atoi(strings.TrimSpace(numStr))
		if err != nil {
			return
		}
		p.flushBlock()
		p.flushPoetry()
		p.activeChap = n
		if n == p.ref.Chapter {
			p.foundChap = true
		}
		return
	}
	if attrVal(attrs, "eid") != "" {
		p.flushBlock()
		p.flushPoetry()
		p.activeChap = 0
	}
}

func (p *parserState) handleParaStart(attrs []xml.Attr) {
	style := strings.ToLower(attrVal(attrs, "style"))
	p.inPara = true
	p.paraStyle = style
	if paraKind(style) != "poetry" {
		p.flushPoetry()
	}
	if shouldSkipPara(style) {
		p.skipDepth = 1
	}
}

func (p *parserState) handleVerseStart(attrs []xml.Attr) {
	if p.activeChap != p.ref.Chapter {
		return
	}
	if num := strings.TrimSpace(attrVal(attrs, "number")); num != "" {
		p.curRuns = append(p.curRuns, Run{
			Kind:           "annotation",
			AnnotationType: "verse",
			Label:          num,
			Playability:    "visual-only",
		})
	}
}

func (p *parserState) handleEnd(ee xml.EndElement) {
	if p.skipDepth > 0 {
		p.skipDepth--
		if p.skipDepth == 0 && ee.Name.Local == "para" {
			p.inPara = false
		}
		return
	}
	if ee.Name.Local == "para" && p.inPara {
		p.flushBlock()
		p.inPara = false
	}
}

func (p *parserState) handleText(text string) {
	if p.skipDepth > 0 || !p.inPara || p.activeChap != p.ref.Chapter {
		return
	}
	if paraKind(p.paraStyle) == "skip" {
		return
	}
	if text == "" {
		return
	}
	p.curRuns = append(p.curRuns, Run{Kind: "text", Text: text})
}

func paraKind(style string) string {
	switch style {
	case "s", "s1", "s2", "s3", "ms", "ms1", "ms2":
		return "heading"
	case "q", "q1", "q2", "q3", "qm", "qm1", "qm2", "qr":
		return "poetry"
	case "p", "m", "pi", "pi1", "pi2", "pc", "nb", "li", "li1", "li2":
		return "prose"
	default:
		return "skip"
	}
}

func shouldSkipPara(style string) bool {
	return paraKind(style) == "skip"
}

func wrapHeadingRuns(runs []Run, keySectionHeadings bool) []Run {
	var b strings.Builder
	for _, r := range runs {
		if r.Kind == "text" {
			b.WriteString(r.Text)
		}
	}
	label := strings.TrimSpace(b.String())
	if label == "" {
		return nil
	}
	playability := "visual-only"
	if keySectionHeadings {
		playability = "keyed"
	}
	return []Run{{
		Kind:           "annotation",
		AnnotationType: "heading",
		Label:          label,
		Playability:    playability,
	}}
}

func compactRuns(in []Run) []Run {
	var out []Run
	hasText := false
	for _, r := range in {
		if r.Kind == "text" {
			if strings.TrimSpace(r.Text) != "" {
				hasText = true
			}
			if len(out) > 0 && out[len(out)-1].Kind == "text" {
				out[len(out)-1].Text += r.Text
				continue
			}
			out = append(out, r)
			continue
		}
		out = append(out, r)
	}
	if !hasText {
		return nil
	}
	return out
}

func attrVal(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
