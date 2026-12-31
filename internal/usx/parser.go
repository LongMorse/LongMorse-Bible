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
	// BlockIDPrefix, when non-empty, formats block IDs deterministically as
	// "<BlockIDPrefix>-r<rangeIndex>-b-<NNNN>" so toggling optional ranges never
	// shifts surrounding block IDs.
	BlockIDPrefix string
	// RangeIndices optionally maps each ref in refs to its original index within
	// the reading's full Ranges slice.
	RangeIndices []int
}

// NoticeDocument returns a valid LongMorseDocument placeholder for a missing
// or unavailable reading book/slice. It uses a visual-only annotation run with
// non-hideable annotationType "notice" so auto-advance continues without
// keying error text in Morse or being hidden by showSectionHeadings.
func NoticeDocument(pluginID, unitID, language, title, notice, warning string) *Document {
	warnings := []string{}
	if strings.TrimSpace(warning) != "" {
		warnings = append(warnings, warning)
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
		Blocks: []Block{{
			BlockID: "notice-0001",
			Kind:    "heading",
			Level:   2,
			Runs: []Run{{
				Kind:           "annotation",
				AnnotationType: "notice",
				Label:          notice,
				Playability:    "visual-only",
			}},
		}},
		Warnings: warnings,
	}
}

// AssembleChapter parses a single chapter from bookUSX into a LongMorseDocument.
// Internally it delegates to AssemblePassages so non-sequential reading plans
// share the same code path.
func AssembleChapter(pluginID, unitID, language, title string, bookUSX []byte, ref PassageRef, opts ...AssembleOptions) (*Document, error) {
	return AssemblePassages(pluginID, unitID, language, title, map[string][]byte{ref.Book: bookUSX}, []PassageRef{ref}, opts...)
}

func appendUniqueWarnings(dst []string, seen map[string]bool, incoming []string) []string {
	for _, w := range incoming {
		if !seen[w] {
			seen[w] = true
			dst = append(dst, w)
		}
	}
	return dst
}

// AssemblePassages assembles an ordered slice of PassageRef values into one LongMorseDocument.
func AssemblePassages(pluginID, unitID, language, title string, books map[string][]byte, refs []PassageRef, opts ...AssembleOptions) (*Document, error) {
	var opt AssembleOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	var blocks []Block
	warnings := []string{}
	seenWarnings := make(map[string]bool)
	for i, ref := range refs {
		data, ok := books[ref.Book]
		if !ok {
			return nil, ErrChapterNotFound
		}
		rangeIdx := i
		if i < len(opt.RangeIndices) {
			rangeIdx = opt.RangeIndices[i]
		}
		chBlocks, chWarnings, found, err := parseChapterBlocks(data, ref, len(blocks), rangeIdx, opt)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, ErrChapterNotFound
		}
		warnings = appendUniqueWarnings(warnings, seenWarnings, chWarnings)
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
		Warnings:      warnings,
	}, nil
}

type parserState struct {
	ref                PassageRef
	keySectionHeadings bool
	blockIDPrefix      string
	rangeIndex         int
	activeChap         int
	foundChap          bool
	activeVerseFrom    int
	activeVerseTo      int
	activeVerseRaw     string
	activeVerseHasSub  bool
	skipDepth          int
	inPara             bool
	paraStyle          string
	curRuns            []Run
	curPoetry          [][]Run
	pendingHeadings    []Block
	blocks             []Block
	blockCounter       int
	warnings           []string
	seenWarnings       map[string]bool
}

func (p *parserState) isRangeFiltered() bool {
	return p.ref.VerseFrom > 0 || p.ref.VerseTo > 0
}

func (p *parserState) isActiveVerseIncluded() bool {
	if !p.isRangeFiltered() {
		return true
	}
	if p.activeVerseFrom == 0 {
		return false
	}
	return verseOverlaps(p.activeVerseFrom, p.activeVerseTo, p.ref.VerseFrom, p.ref.VerseTo)
}

func (p *parserState) addWarning(msg string) {
	if p.seenWarnings == nil {
		p.seenWarnings = make(map[string]bool)
	}
	if p.seenWarnings[msg] {
		return
	}
	p.seenWarnings[msg] = true
	p.warnings = append(p.warnings, msg)
}

func (p *parserState) nextBlockID() string {
	p.blockCounter++
	if p.blockIDPrefix != "" {
		return fmt.Sprintf("%s-r%d-b-%04d", p.blockIDPrefix, p.rangeIndex, p.blockCounter)
	}
	return fmt.Sprintf("%s-%d-b-%04d", p.ref.Book, p.ref.Chapter, p.blockCounter)
}

func (p *parserState) emitPendingHeadings() {
	if len(p.pendingHeadings) == 0 {
		return
	}
	for _, h := range p.pendingHeadings {
		h.BlockID = p.nextBlockID()
		p.blocks = append(p.blocks, h)
	}
	p.pendingHeadings = nil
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
		hRuns := wrapHeadingRuns(runs, p.keySectionHeadings)
		if len(hRuns) == 0 {
			return
		}
		hBlock := Block{
			Kind:  "heading",
			Level: 2,
			Runs:  hRuns,
		}
		if p.isRangeFiltered() {
			p.pendingHeadings = append(p.pendingHeadings, hBlock)
		} else {
			hBlock.BlockID = p.nextBlockID()
			p.blocks = append(p.blocks, hBlock)
		}
	case "superscription":
		if p.isRangeFiltered() && p.ref.VerseFrom > 1 {
			return
		}
		sRuns := wrapAnnotationRuns(runs, "superscription", "visual-only")
		if len(sRuns) == 0 {
			return
		}
		p.emitPendingHeadings()
		p.blocks = append(p.blocks, Block{
			BlockID: p.nextBlockID(),
			Kind:    "heading",
			Level:   2,
			Runs:    sRuns,
		})
	case "poetry":
		p.emitPendingHeadings()
		p.curPoetry = append(p.curPoetry, runs)
	case "prose":
		p.flushPoetry()
		p.emitPendingHeadings()
		p.blocks = append(p.blocks, Block{
			BlockID: p.nextBlockID(),
			Kind:    "prose",
			Runs:    runs,
		})
	}
}

func (p *parserState) flushPoetry() {
	if len(p.curPoetry) == 0 {
		return
	}
	p.blocks = append(p.blocks, Block{
		BlockID: p.nextBlockID(),
		Kind:    "poetry",
		Lines:   p.curPoetry,
	})
	p.curPoetry = nil
}

func parseChapterBlocks(data []byte, ref PassageRef, _ int, rangeIndex int, opt AssembleOptions) ([]Block, []string, bool, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	p := parserState{
		ref:                ref,
		keySectionHeadings: opt.KeySectionHeadings,
		blockIDPrefix:      opt.BlockIDPrefix,
		rangeIndex:         rangeIndex,
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, false, fmt.Errorf("%w: %v", ErrMalformedXML, err)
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
	p.pendingHeadings = nil
	return p.blocks, p.warnings, p.foundChap, nil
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
		p.pendingHeadings = nil
		p.activeVerseFrom = 0
		p.activeVerseTo = 0
		p.activeVerseRaw = ""
		p.activeVerseHasSub = false
		p.activeChap = n
		if n == p.ref.Chapter {
			p.foundChap = true
		}
		return
	}
	if attrVal(attrs, "eid") != "" {
		p.flushBlock()
		p.flushPoetry()
		p.pendingHeadings = nil
		p.activeVerseFrom = 0
		p.activeVerseTo = 0
		p.activeVerseRaw = ""
		p.activeVerseHasSub = false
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
		from, to, hasSub := parseVerseNumber(num)
		p.activeVerseFrom = from
		p.activeVerseTo = to
		p.activeVerseRaw = num
		p.activeVerseHasSub = hasSub
		if !p.isActiveVerseIncluded() {
			// A heading buffered before an excluded verse belongs to that excluded verse.
			p.pendingHeadings = nil
			return
		}
		if hasSub && p.isRangeFiltered() {
			p.addWarning(fmt.Sprintf("sub-verse marker %s included as full verse", num))
		}
		p.curRuns = append(p.curRuns, Run{
			Kind:           "annotation",
			AnnotationType: "verse",
			Label:          num,
			Playability:    "visual-only",
		})
		return
	}
	if attrVal(attrs, "eid") != "" {
		p.activeVerseFrom = 0
		p.activeVerseTo = 0
		p.activeVerseRaw = ""
		p.activeVerseHasSub = false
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
	kind := paraKind(p.paraStyle)
	if kind == "skip" {
		return
	}
	if text == "" {
		return
	}
	if (kind == "prose" || kind == "poetry") && p.isRangeFiltered() && !p.isActiveVerseIncluded() {
		return
	}
	p.curRuns = append(p.curRuns, Run{Kind: "text", Text: text})
}

func paraKind(style string) string {
	switch style {
	case "s", "s1", "s2", "s3", "ms", "ms1", "ms2":
		return "heading"
	case "d":
		return "superscription"
	case "q", "q1", "q2", "q3", "qm", "qm1", "qm2", "qr":
		return "poetry"
	case "p", "m", "lf", "pi", "pi1", "pi2", "pc", "nb", "li", "li1", "li2":
		return "prose"
	default:
		return "skip"
	}
}

func parseVerseNumber(raw string) (from, to int, hasSub bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, 0, false
	}
	left, right, isRange := strings.Cut(s, "-")
	from, subL := parseSingleVerse(left)
	if from == 0 {
		return 0, 0, subL
	}
	if !isRange {
		return from, from, subL
	}
	to, subR := parseSingleVerse(right)
	if to == 0 {
		to = from
	}
	if to < from {
		from, to = to, from
	}
	return from, to, subL || subR
}

func parseSingleVerse(s string) (num int, hasSub bool) {
	s = strings.TrimSpace(s)
	digitsEnd := 0
	for digitsEnd < len(s) && s[digitsEnd] >= '0' && s[digitsEnd] <= '9' {
		digitsEnd++
	}
	if digitsEnd == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(s[:digitsEnd])
	if err != nil || n <= 0 {
		return 0, false
	}
	rest := strings.TrimSpace(s[digitsEnd:])
	return n, rest != ""
}

func verseOverlaps(vFrom, vTo, refFrom, refTo int) bool {
	if refFrom == 0 && refTo == 0 {
		return true
	}
	if refFrom == 0 {
		return vFrom <= refTo
	}
	if refTo == 0 {
		return vTo >= refFrom
	}
	return vFrom <= refTo && vTo >= refFrom
}

func shouldSkipPara(style string) bool {
	return paraKind(style) == "skip"
}

func wrapHeadingRuns(runs []Run, keySectionHeadings bool) []Run {
	playability := "visual-only"
	if keySectionHeadings {
		playability = "keyed"
	}
	return wrapAnnotationRuns(runs, "heading", playability)
}

func wrapAnnotationRuns(runs []Run, annotationType, playability string) []Run {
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
	return []Run{{
		Kind:           "annotation",
		AnnotationType: annotationType,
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
