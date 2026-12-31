package usx

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// HelloAOChapterKey identifies a single helloao chapter JSON payload.
type HelloAOChapterKey struct {
	Book    string
	Chapter int
}

// ErrMalformedJSON is returned when a helloao chapter JSON payload cannot be parsed cleanly.
var ErrMalformedJSON = fmt.Errorf("malformed helloao chapter JSON")

type helloAOChapterEnvelope struct {
	Chapter helloAOChapter `json:"chapter"`
}

type helloAOChapter struct {
	Number  int                  `json:"number"`
	Content []helloAOContentItem `json:"content"`
}

type helloAOContentItem struct {
	Type      string            `json:"type"`
	Number    json.RawMessage   `json:"number,omitempty"`
	Paragraph string            `json:"paragraph,omitempty"`
	Content   []json.RawMessage `json:"content,omitempty"`
}

type helloAOInlineObject struct {
	Text         string `json:"text,omitempty"`
	NoteID       *int   `json:"noteId,omitempty"`
	LineBreak    bool   `json:"lineBreak,omitempty"`
	Paragraph    string `json:"paragraph,omitempty"`
	Poem         int    `json:"poem,omitempty"`
	WordsOfJesus bool   `json:"wordsOfJesus,omitempty"`
	Descriptive  bool   `json:"descriptive,omitempty"`
}

// AssembleHelloAOChapter parses a single helloao chapter JSON payload into a LongMorseDocument.
func AssembleHelloAOChapter(pluginID, unitID, language, title string, chapterJSON []byte, ref PassageRef, opts ...AssembleOptions) (*Document, error) {
	key := HelloAOChapterKey{Book: strings.ToUpper(ref.Book), Chapter: ref.Chapter}
	return AssembleHelloAOPassages(pluginID, unitID, language, title, map[HelloAOChapterKey][]byte{key: chapterJSON}, []PassageRef{ref}, opts...)
}

// AssembleHelloAOPassages assembles an ordered slice of PassageRef values from helloao chapter JSON payloads.
func AssembleHelloAOPassages(pluginID, unitID, language, title string, chapters map[HelloAOChapterKey][]byte, refs []PassageRef, opts ...AssembleOptions) (*Document, error) {
	var opt AssembleOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	var blocks []Block
	warnings := []string{}
	seenWarnings := make(map[string]bool)
	for i, ref := range refs {
		key := HelloAOChapterKey{Book: strings.ToUpper(ref.Book), Chapter: ref.Chapter}
		data, ok := chapters[key]
		if !ok {
			return nil, ErrChapterNotFound
		}
		rangeIdx := i
		if i < len(opt.RangeIndices) {
			rangeIdx = opt.RangeIndices[i]
		}
		chBlocks, chWarnings, err := parseHelloAOChapterBlocks(data, ref, rangeIdx, opt)
		if err != nil {
			return nil, err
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

type helloAOParser struct {
	ref                PassageRef
	keySectionHeadings bool
	blockIDPrefix      string
	rangeIndex         int
	mode               string // "", "prose", "poetry"
	curRuns            []Run
	curPoetry          [][]Run
	pendingHeadings    []Block
	blocks             []Block
	blockCounter       int
	warnings           []string
	seenWarnings       map[string]bool
	pendingVerseRun    *Run
}

func parseHelloAOChapterBlocks(data []byte, ref PassageRef, rangeIndex int, opt AssembleOptions) ([]Block, []string, error) {
	var env helloAOChapterEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrMalformedJSON, err)
	}
	p := helloAOParser{
		ref:                ref,
		keySectionHeadings: opt.KeySectionHeadings,
		blockIDPrefix:      opt.BlockIDPrefix,
		rangeIndex:         rangeIndex,
	}
	for _, item := range env.Chapter.Content {
		p.handleItem(item)
	}
	p.flushCurrent()
	p.flushPoetry()
	p.pendingHeadings = nil
	return p.blocks, p.warnings, nil
}

func (p *helloAOParser) isRangeFiltered() bool {
	return p.ref.VerseFrom > 0 || p.ref.VerseTo > 0
}

func (p *helloAOParser) addWarning(msg string) {
	if p.seenWarnings == nil {
		p.seenWarnings = make(map[string]bool)
	}
	if p.seenWarnings[msg] {
		return
	}
	p.seenWarnings[msg] = true
	p.warnings = append(p.warnings, msg)
}

func (p *helloAOParser) nextBlockID() string {
	p.blockCounter++
	if p.blockIDPrefix != "" {
		return fmt.Sprintf("%s-r%d-b-%04d", p.blockIDPrefix, p.rangeIndex, p.blockCounter)
	}
	return fmt.Sprintf("%s-%d-b-%04d", p.ref.Book, p.ref.Chapter, p.blockCounter)
}

func (p *helloAOParser) emitPendingHeadings() {
	if len(p.pendingHeadings) == 0 {
		return
	}
	for _, h := range p.pendingHeadings {
		h.BlockID = p.nextBlockID()
		p.blocks = append(p.blocks, h)
	}
	p.pendingHeadings = nil
}

func (p *helloAOParser) flushCurrent() {
	if len(p.curRuns) == 0 {
		p.pendingVerseRun = nil
		return
	}
	runs := compactRuns(p.curRuns)
	p.curRuns = nil
	p.pendingVerseRun = nil
	if len(runs) == 0 {
		return
	}
	if p.mode == "poetry" {
		p.emitPendingHeadings()
		p.curPoetry = append(p.curPoetry, runs)
		return
	}
	p.flushPoetry()
	p.emitPendingHeadings()
	p.blocks = append(p.blocks, Block{
		BlockID: p.nextBlockID(),
		Kind:    "prose",
		Runs:    runs,
	})
}

func (p *helloAOParser) flushPoetry() {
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

func (p *helloAOParser) handleItem(item helloAOContentItem) {
	switch item.Type {
	case "heading":
		p.handleHeading(item.Content)
	case "hebrew_subtitle":
		p.handleSuperscription(item.Content)
	case "line_break":
		p.flushCurrent()
		p.flushPoetry()
		p.mode = "prose"
	case "verse":
		p.handleVerse(item)
	}
}

func (p *helloAOParser) handleHeading(raw []json.RawMessage) {
	p.flushCurrent()
	p.flushPoetry()
	runs := extractTextRuns(raw)
	hRuns := wrapHeadingRuns(runs, p.keySectionHeadings)
	if len(hRuns) == 0 {
		return
	}
	hBlock := Block{Kind: "heading", Level: 2, Runs: hRuns}
	if p.isRangeFiltered() {
		p.pendingHeadings = append(p.pendingHeadings, hBlock)
		return
	}
	hBlock.BlockID = p.nextBlockID()
	p.blocks = append(p.blocks, hBlock)
}

func (p *helloAOParser) handleSuperscription(raw []json.RawMessage) {
	p.flushCurrent()
	p.flushPoetry()
	p.emitSuperscriptionRuns(extractTextRuns(raw))
}

func (p *helloAOParser) emitSuperscriptionRuns(runs []Run) {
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
}

func (p *helloAOParser) handleVerse(item helloAOContentItem) {
	numStr := decodeVerseNumber(item.Number)
	from, to, hasSub := parseVerseNumber(numStr)
	if p.isRangeFiltered() && (from == 0 || !verseOverlaps(from, to, p.ref.VerseFrom, p.ref.VerseTo)) {
		if len(p.curRuns) == 0 {
			p.pendingHeadings = nil
		}
		return
	}
	if hasSub && p.isRangeFiltered() {
		p.addWarning(fmt.Sprintf("sub-verse marker %s included as full verse", numStr))
	}
	p.pendingVerseRun = &Run{
		Kind:           "annotation",
		AnnotationType: "verse",
		Label:          numStr,
		Playability:    "visual-only",
	}
	for _, raw := range item.Content {
		p.handleInline(raw)
	}
	p.pendingVerseRun = nil
}

func (p *helloAOParser) attachPendingVerse() {
	if p.pendingVerseRun == nil {
		return
	}
	p.curRuns = append(p.curRuns, *p.pendingVerseRun)
	p.pendingVerseRun = nil
}

func (p *helloAOParser) handleInline(raw json.RawMessage) {
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		p.appendText(str)
		return
	}
	var obj helloAOInlineObject
	if err := json.Unmarshal(raw, &obj); err != nil {
		return
	}
	p.handleInlineObject(obj)
}

func (p *helloAOParser) handleInlineObject(obj helloAOInlineObject) {
	if obj.NoteID != nil {
		return
	}
	if obj.Descriptive {
		savedVerse := p.pendingVerseRun
		p.flushCurrent()
		p.flushPoetry()
		p.emitSuperscriptionRuns([]Run{{Kind: "text", Text: obj.Text}})
		p.pendingVerseRun = savedVerse
		return
	}
	if obj.LineBreak {
		if obj.Paragraph != "" {
			p.flushCurrent()
			p.flushPoetry()
			p.mode = "prose"
			return
		}
		p.flushCurrent()
		return
	}
	if obj.Poem > 0 {
		p.startPoetryLine()
		p.appendText(obj.Text)
		return
	}
	if obj.Text != "" {
		p.appendText(obj.Text)
	}
}

func (p *helloAOParser) startPoetryLine() {
	savedVerse := p.pendingVerseRun
	p.flushCurrent()
	p.mode = "poetry"
	p.pendingVerseRun = savedVerse
}

func (p *helloAOParser) appendText(text string) {
	if text == "" {
		return
	}
	if p.mode == "" {
		p.mode = "prose"
	}
	p.attachPendingVerse()
	if len(p.curRuns) > 0 && p.curRuns[len(p.curRuns)-1].Kind == "text" {
		prev := p.curRuns[len(p.curRuns)-1].Text
		if !strings.HasSuffix(prev, " ") && !strings.HasPrefix(text, " ") {
			text = " " + text
		}
	}
	p.curRuns = append(p.curRuns, Run{Kind: "text", Text: text})
}

func extractTextRuns(raw []json.RawMessage) []Run {
	var runs []Run
	for _, entry := range raw {
		var s string
		if err := json.Unmarshal(entry, &s); err == nil {
			if s != "" {
				runs = append(runs, Run{Kind: "text", Text: s})
			}
			continue
		}
		var obj helloAOInlineObject
		if err := json.Unmarshal(entry, &obj); err == nil && obj.NoteID == nil && obj.Text != "" {
			runs = append(runs, Run{Kind: "text", Text: obj.Text})
		}
	}
	return runs
}

func decodeVerseNumber(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var n int
	if err := json.Unmarshal(raw, &n); err == nil && n > 0 {
		return strconv.Itoa(n)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return ""
}
