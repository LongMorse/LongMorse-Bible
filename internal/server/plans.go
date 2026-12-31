package server

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/LongMorse/LongMorse-Bible/internal/plans"
	"github.com/LongMorse/LongMorse-Bible/internal/upstream"
	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

func (s *Server) handleBrowsePlans(w http.ResponseWriter, cat catalogView, node, uiLang string) bool {
	if node == "plans" {
		writeJSON(w, http.StatusOK, map[string]any{"nodes": s.buildPlanListNodes()})
		return true
	}
	if !strings.HasPrefix(node, "plan:") {
		return false
	}
	rest := strings.TrimPrefix(node, "plan:")
	planID, sub, hasSub := strings.Cut(rest, "/")
	if !plans.IsValidSlug(planID) {
		writeError(w, http.StatusBadRequest, "invalid_node", "invalid reading plan identifier")
		return true
	}
	plan, ok := s.plans.Get(planID)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "reading plan not found")
		return true
	}
	if !hasSub {
		writeJSON(w, http.StatusOK, map[string]any{"nodes": s.buildPlanLanguageNodes(cat, plan, uiLang)})
		return true
	}
	if strings.HasPrefix(sub, "lang:") {
		langCode := strings.TrimPrefix(sub, "lang:")
		writeJSON(w, http.StatusOK, map[string]any{"nodes": s.buildPlanTranslationNodes(cat, plan, langCode, uiLang, false)})
		return true
	}
	if strings.HasPrefix(sub, "obsolete:") {
		langCode := strings.TrimPrefix(sub, "obsolete:")
		writeJSON(w, http.StatusOK, map[string]any{"nodes": s.buildPlanTranslationNodes(cat, plan, langCode, uiLang, true)})
		return true
	}
	writeError(w, http.StatusNotFound, "not_found", "reading plan browse node not found")
	return true
}

func (s *Server) buildPlanListNodes() []map[string]any {
	all := s.plans.Plans()
	nodes := make([]map[string]any, 0, len(all))
	for _, p := range all {
		nodes = append(nodes, planGroupBrowseNode(p))
	}
	return nodes
}

func planGroupBrowseNode(p plans.ReadingPlan) map[string]any {
	return map[string]any{
		"id":           "plan:" + p.ID,
		"kind":         "group",
		"title":        p.Title,
		"workId":       "plan:" + p.ID,
		"workTitle":    p.Title,
		"libraryEntry": false,
	}
}

func (s *Server) buildPlanLanguageNodes(cat catalogView, plan plans.ReadingPlan, uiLang string) []map[string]any {
	langOrder := s.sortedLanguages(cat, uiLang)
	nodes := make([]map[string]any, 0, len(langOrder))
	for _, langCode := range langOrder {
		if len(s.orderedTranslations(cat, langCode, false)) == 0 {
			continue
		}
		label := langLabel(cat, langCode, uiLang)
		nodes = append(nodes, map[string]any{
			"id":           "plan:" + plan.ID + "/lang:" + langCode,
			"kind":         "group",
			"title":        label,
			"workId":       "plan:" + plan.ID + "/lang:" + langCode,
			"workTitle":    plan.Title,
			"libraryEntry": false,
		})
	}
	return nodes
}

func (s *Server) buildPlanTranslationNodes(cat catalogView, plan plans.ReadingPlan, langCode, uiLang string, includeObsolete bool) []map[string]any {
	ids := s.orderedTranslations(cat, langCode, includeObsolete)
	nodes := make([]map[string]any, 0, len(ids)+1)
	for _, trID := range ids {
		tr := cat.entries[trID].Meta
		workRef := plans.WorkRef(plan.ID, trID)
		displayTitle := fmt.Sprintf("%s (%s)", plan.Title, tr.DisplayName(uiLang))
		nodes = append(nodes, map[string]any{
			"id":              workRef,
			"kind":            "group",
			"title":           tr.DisplayName(uiLang),
			"workId":          workRef,
			"workTitle":       displayTitle,
			"workRef":         workRef,
			"libraryEntry":    true,
			"acquisition":     "on-demand",
			"canonicalWorkId": plans.CanonicalWorkID(plan.ID),
			"editionLabel":    tr.DisplayName(uiLang),
			"topBarNavDepth":  3,
			"language":        iso3To2(langCode),
		})
	}
	if !includeObsolete && len(s.orderedTranslations(cat, langCode, true)) > 0 {
		title := getUIStrings(uiLang).obsoleteGroupTitle
		nodes = append(nodes, map[string]any{
			"id":           "plan:" + plan.ID + "/obsolete:" + langCode,
			"kind":         "group",
			"title":        title,
			"workId":       "plan:" + plan.ID + "/obsolete:" + langCode,
			"workTitle":    plan.Title,
			"libraryEntry": false,
		})
	}
	return nodes
}

func (s *Server) handlePlanOutline(w http.ResponseWriter, r *http.Request, workRef string) {
	parts := strings.Split(workRef, "/")
	if len(parts) != 3 || parts[0] != "plan" {
		writeError(w, http.StatusBadRequest, "invalid_work_ref", "expected plan/<planId>/<translationId>")
		return
	}
	planID, trID := parts[1], parts[2]
	if !plans.IsValidSlug(planID) || !upstream.TranslationIDRe.MatchString(trID) {
		writeError(w, http.StatusBadRequest, "invalid_work_ref", "invalid reading plan or translation identifier")
		return
	}
	plan, ok := s.plans.Get(planID)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "reading plan not found")
		return
	}
	entry, ok, err := s.upstream.LookupTranslation(r.Context(), trID)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "translation not found")
		return
	}
	bookInfos, err := s.upstream.Books(r.Context(), trID)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}

	available := make(map[string]bool, len(bookInfos))
	for _, b := range bookInfos {
		available[strings.ToLower(b.Code)] = true
	}

	showDaily := r.URL.Query().Get(pluginID+".showDailyReadings") != "false"
	track := resolvePlanTrack(planID, r)
	sections := plan.FilteredSections(showDaily, track)

	uiLang := requestLang(r)
	displayTitle := fmt.Sprintf("%s (%s)", plan.Title, entry.Meta.DisplayName(uiLang))
	nodes := buildPlanOutlineNodes(planID, trID, sections, available)

	writeJSON(w, http.StatusOK, map[string]any{
		"workId":          workRef,
		"workTitle":       displayTitle,
		"canonicalWorkId": plans.CanonicalWorkID(planID),
		"editionLabel":    entry.Meta.DisplayName(uiLang),
		"topBarNavDepth":  3,
		"language":        iso3To2(entry.Meta.Language),
		"nodes":           nodes,
	})
}

func buildPlanOutlineNodes(planID, trID string, sections []plans.PlanSection, available map[string]bool) []map[string]any {
	nodes := make([]map[string]any, 0, len(sections))
	for _, sec := range sections {
		entryNodes := make([]map[string]any, 0, len(sec.Entries))
		for _, entry := range sec.Entries {
			entryNodes = append(entryNodes, buildPlanEntryOutlineNode(planID, trID, sec.ID, entry, available))
		}
		nodes = append(nodes, map[string]any{
			"nodeId":   sec.ID,
			"kind":     "group",
			"title":    sec.Title,
			"children": entryNodes,
		})
	}
	return nodes
}

func buildPlanEntryOutlineNode(planID, trID, secID string, entry plans.PlanEntry, available map[string]bool) map[string]any {
	unitNodes := make([]map[string]any, 0, len(entry.Readings))
	for _, rd := range entry.Readings {
		title := rd.Title
		if !available[rd.Book()] {
			title += " (unavailable)"
		}
		unitID := plans.UnitID(planID, trID, entry.ID, rd.ID)
		unitNodes = append(unitNodes, map[string]any{
			"nodeId":           entry.ID + "/" + rd.ID,
			"kind":             "unit",
			"title":            title,
			"unitId":           unitID,
			"canonicalUnitKey": plans.CanonicalUnitKey(entry.ID, rd.ID),
			"role":             "bodymatter",
		})
	}
	return map[string]any{
		"nodeId":   secID + "/" + entry.ID,
		"kind":     "group",
		"title":    entry.Title,
		"children": unitNodes,
	}
}

func resolvePlanTrack(planID string, r *http.Request) string {
	q := r.URL.Query()
	for _, key := range []string{pluginID + ".fiveDayTrack", pluginID + ".track", pluginID + ".otTrack"} {
		if v := strings.TrimSpace(q.Get(key)); v != "" {
			return v
		}
	}
	if planID == "five-day-2027" {
		return "full"
	}
	return ""
}

func (s *Server) handlePlanContent(w http.ResponseWriter, r *http.Request, unitID string) {
	planID, trID, entryID, readingID, ok := parsePlanUnitID(unitID)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_unit_id", "invalid reading plan unit identifier")
		return
	}
	_, entry, rd, ok := s.plans.LookupReading(planID, entryID, readingID)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "reading not found")
		return
	}
	trEntry, ok, err := s.upstream.LookupTranslation(r.Context(), trID)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "translation not found")
		return
	}
	lang := iso3To2(trEntry.Meta.Language)
	book := rd.Book()
	bookInfos, err := s.upstream.Books(r.Context(), trID)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	if !bookInfosHasBook(bookInfos, book) {
		writeNoticeDoc(w, unitID, lang, rd.Title, fmt.Sprintf("Book %s is not available in %s.", strings.ToUpper(book), trID))
		return
	}

	includeOptional := r.URL.Query().Get(pluginID+".includeOptionalVerses") != "false"
	active := rd.ActiveRanges(includeOptional)
	if len(active) == 0 {
		writeNoticeDoc(w, unitID, lang, rd.Title, fmt.Sprintf("No readings selected for %s with current settings.", rd.Title))
		return
	}

	s.assembleAndWritePlanDoc(w, r, unitID, trID, lang, entry, rd, active)
}

func parsePlanUnitID(unitID string) (planID, trID, entryID, readingID string, ok bool) {
	parts := strings.Split(unitID, "/")
	if len(parts) != 5 || parts[0] != "plan" {
		return "", "", "", "", false
	}
	planID, trID, entryID, readingID = parts[1], parts[2], parts[3], parts[4]
	if !plans.IsValidSlug(planID) || !upstream.TranslationIDRe.MatchString(trID) || !plans.IsValidSlug(entryID) || !plans.IsValidSlug(readingID) {
		return "", "", "", "", false
	}
	return planID, trID, entryID, readingID, true
}

func bookInfosHasBook(infos []upstream.BookInfo, book string) bool {
	return slices.ContainsFunc(infos, func(b upstream.BookInfo) bool {
		return strings.EqualFold(b.Code, book)
	})
}

func writeNoticeDoc(w http.ResponseWriter, unitID, lang, title, msg string) {
	writeJSONWithCT(w, http.StatusOK, "application/vnd.longmorse.doc+json",
		usx.NoticeDocument(pluginID, unitID, lang, title, msg, msg))
}

func (s *Server) assembleAndWritePlanDoc(
	w http.ResponseWriter,
	r *http.Request,
	unitID, trID, lang string,
	entry plans.PlanEntry,
	rd plans.PlanReading,
	active []plans.IndexedRange,
) {
	refs := make([]usx.PassageRef, len(active))
	indices := make([]int, len(active))
	for i, ir := range active {
		refs[i] = usx.PassageRef{
			Book:      ir.Ref.Book,
			Chapter:   ir.Ref.Chapter,
			VerseFrom: ir.Ref.VerseFrom,
			VerseTo:   ir.Ref.VerseTo,
		}
		indices[i] = ir.Index
	}

	keySectionHeadings := r.URL.Query().Get(pluginID+".keySectionHeadings") == "true"
	doc, err := s.upstream.AssemblePassages(r.Context(), trID, upstream.PassagesRequest{
		PluginID: pluginID,
		UnitID:   unitID,
		Language: lang,
		Title:    rd.Title,
		Refs:     refs,
		Options: usx.AssembleOptions{
			KeySectionHeadings: keySectionHeadings,
			BlockIDPrefix:      entry.ID + "-" + rd.ID,
			RangeIndices:       indices,
		},
	})
	if errors.Is(err, usx.ErrChapterNotFound) {
		writeNoticeDoc(w, unitID, lang, rd.Title, fmt.Sprintf("Passage %s is unavailable in %s.", rd.Title, trID))
		return
	}
	if errors.Is(err, upstream.ErrNotFound) {
		writeNoticeDoc(w, unitID, lang, rd.Title, fmt.Sprintf("Book %s was not found in %s.", strings.ToUpper(rd.Book()), trID))
		return
	}
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	writeJSONWithCT(w, http.StatusOK, "application/vnd.longmorse.doc+json", doc)
}
