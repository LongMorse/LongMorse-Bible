// Package server implements the LongMorse Four-Part Plugin Contract v1 HTTP
// endpoints for the LongMorse-Bible fetch.bible MVP plugin.
package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LongMorse/LongMorse-Bible/internal/canon"
	"github.com/LongMorse/LongMorse-Bible/internal/config"
	"github.com/LongMorse/LongMorse-Bible/internal/plans"
	"github.com/LongMorse/LongMorse-Bible/internal/upstream"
	"github.com/LongMorse/LongMorse-Bible/internal/usx"
)

const (
	pluginID        = "bible"
	pluginVersion   = "0.1.0"
	canonicalWorkID = "bible-usx"
)

var (
	bookCodeRe = regexp.MustCompile(`^[a-z0-9]{3}$`)
)

// Server serves /v1/* plugin endpoints.
type Server struct {
	upstream *upstream.Registry
	promoted map[string][]string
	plans    *plans.Registry
	mux      *http.ServeMux
}

// New constructs a Server wired to up and promoted ordering data using the
// default built-in reading-plan registry.
func New(up *upstream.Registry, promoted map[string][]string) *Server {
	reg, err := plans.LoadDefault()
	if err != nil {
		log.Printf("failed to load default reading plans: %v", err)
		reg = &plans.Registry{}
	}
	return NewWithPlans(up, promoted, reg)
}

// NewWithPlans constructs a Server wired to an explicit reading-plan registry.
func NewWithPlans(up *upstream.Registry, promoted map[string][]string, reg *plans.Registry) *Server {
	if reg == nil {
		reg = &plans.Registry{}
	}
	s := &Server{
		upstream: up,
		promoted: promoted,
		plans:    reg,
		mux:      http.NewServeMux(),
	}
	s.mux.HandleFunc("GET /v1/healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /v1/manifest", s.handleManifest)
	s.mux.HandleFunc("GET /v1/browse", s.handleBrowse)
	s.mux.HandleFunc("GET /v1/search", s.handleSearch)
	s.mux.HandleFunc("GET /v1/outline/{workRef...}", s.handleOutline)
	s.mux.HandleFunc("GET /v1/content/{unitId...}", s.handleContent)
	s.mux.HandleFunc("GET /v1/help", s.handleHelp)
	return s
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// ServeHTTP dispatches HTTP requests and logs errors and slow responses.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	s.mux.ServeHTTP(rec, r)
	dur := time.Since(start)
	if rec.status >= http.StatusBadRequest || dur >= 2*time.Second {
		path := r.URL.Path
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		log.Printf("%s %s -> %d (%s)", r.Method, path, rec.status, dur.Round(time.Millisecond))
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	manifest := map[string]any{
		"apiVersion":                   1,
		"id":                           pluginID,
		"version":                      pluginVersion,
		"displayName":                  "Bible",
		"minCoreDocumentSchemaVersion": 1,
		"maxCoreDocumentSchemaVersion": 1,
		"requiresAuthenticatedUser":    false,
		"capabilities": map[string]any{
			"browse":          true,
			"search":          true,
			"localExtensions": []string{},
			"userCleanup":     false,
			"workOutline":     true,
			"help":            true,
		},
		"settingsSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"canon": map[string]any{
					"type":           "enum",
					"scope":          "thread",
					"label":          map[string]string{"en": "Canon", "es": "Canon"},
					"default":        canon.Default,
					"visibleForWork": map[string]string{"canonicalWorkId": canonicalWorkID},
					"affectsOutline": true,
					"options": []map[string]any{
						{"value": canon.Protestant, "label": map[string]string{"en": "Protestant (66)", "es": "Protestante (66)"}},
						{"value": canon.Catholic, "label": map[string]string{"en": "Catholic (73)", "es": "Católico (73)"}},
						{"value": canon.OrthodoxEastern, "label": map[string]string{"en": "Eastern / Greek Orthodox", "es": "Ortodoxo Oriental / Griego"}},
						{"value": canon.OrthodoxSlavonic, "label": map[string]string{"en": "Slavonic / Russian Orthodox", "es": "Ortodoxo Eslavo / Ruso"}},
						{"value": canon.OrthodoxEthiopian, "label": map[string]string{"en": "Ethiopian Orthodox Tewahedo", "es": "Ortodoxo Etíope Tewahedo"}},
					},
				},
				"showVerseNumbers": map[string]any{
					"type":         "boolean",
					"scope":        "global",
					"label":        map[string]string{"en": "Show verse numbers", "es": "Mostrar números de versículo"},
					"default":      true,
					"presentation": map[string]string{"annotationType": "verse", "whenFalse": "hide"},
				},
				"showSectionHeadings": map[string]any{
					"type":         "boolean",
					"scope":        "global",
					"label":        map[string]string{"en": "Show section headings", "es": "Mostrar subtítulos"},
					"default":      true,
					"presentation": map[string]string{"annotationType": "heading", "whenFalse": "hide"},
				},
				"keySectionHeadings": map[string]any{
					"type":        "boolean",
					"scope":       "global",
					"label":       map[string]string{"en": "Key section headings in Morse", "es": "Transmitir subtítulos en Morse"},
					"default":     false,
					"visibleWhen": map[string]any{"setting": "showSectionHeadings", "equals": true},
				},
				"fiveDayTrack": map[string]any{
					"type":           "enum",
					"scope":          "thread",
					"label":          map[string]string{"en": "Reading track", "es": "Plan de lectura"},
					"default":        "full",
					"visibleForWork": map[string]string{"canonicalWorkId": "reading-plan/five-day-2027"},
					"affectsOutline": true,
					"options": []map[string]any{
						{"value": "full", "label": map[string]string{"en": "Full Bible", "es": "Biblia completa"}},
						{"value": "nt", "label": map[string]string{"en": "New Testament only", "es": "Solo Nuevo Testamento"}},
					},
				},
				"showDailyReadings": map[string]any{
					"type":           "boolean",
					"scope":          "thread",
					"label":          map[string]string{"en": "Show daily readings", "es": "Mostrar lecturas diarias"},
					"default":        true,
					"visibleForWork": map[string]string{"canonicalWorkId": "reading-plan/rcl"},
					"affectsOutline": true,
				},
				"otTrack": map[string]any{
					"type":           "enum",
					"scope":          "thread",
					"label":          map[string]string{"en": "Ordinary Time OT track", "es": "Serie del AT (Tiempo ordinario)"},
					"default":        "semi-continuous",
					"visibleForWork": map[string]string{"canonicalWorkId": "reading-plan/rcl"},
					"affectsOutline": true,
					"options": []map[string]any{
						{"value": "semi-continuous", "label": map[string]string{"en": "Semi-continuous", "es": "Semicontinua"}},
						{"value": "complementary", "label": map[string]string{"en": "Complementary", "es": "Complementaria"}},
					},
				},
				"includeOptionalVerses": map[string]any{
					"type":           "boolean",
					"scope":          "thread",
					"label":          map[string]string{"en": "Include optional verses", "es": "Incluir versículos opcionales"},
					"default":        true,
					"visibleForWork": map[string]string{"canonicalWorkId": "reading-plan/rcl"},
					"affectsOutline": false,
				},
			},
		},
	}
	writeJSONWithETag(w, r, "application/json; charset=utf-8", manifest)
}

type catalogView struct {
	entries map[string]upstream.RegistryEntry
	langs   map[string]upstream.Language
}

func (s *Server) loadCatalogView(r *http.Request) (catalogView, error) {
	entries, err := s.upstream.ListTranslations(r.Context())
	if err != nil {
		return catalogView{}, err
	}
	langs, _, err := s.upstream.Languages(r.Context())
	if err != nil {
		return catalogView{}, err
	}
	return catalogView{entries: entries, langs: langs}, nil
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	cat, err := s.loadCatalogView(r)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	uiLang := requestLang(r)
	node := strings.TrimSpace(r.URL.Query().Get("node"))
	if !validatePathSegment(node, true) {
		writeError(w, http.StatusBadRequest, "invalid_node", "invalid node identifier")
		return
	}

	if node == "" {
		if len(s.plans.Plans()) > 0 {
			msg := getUIStrings(uiLang)
			writeJSON(w, http.StatusOK, map[string]any{
				"nodes": []map[string]any{
					{
						"id":           "translations",
						"kind":         "group",
						"title":        msg.groupTranslations,
						"workId":       "translations",
						"workTitle":    msg.groupTranslations,
						"libraryEntry": false,
					},
					{
						"id":           "plans",
						"kind":         "group",
						"title":        msg.groupPlans,
						"workId":       "plans",
						"workTitle":    msg.groupPlans,
						"libraryEntry": false,
					},
				},
			})
			return
		}
		// Root browse (no plans registered): list languages directly.
		nodes := s.buildLanguageNodes(cat, uiLang)
		writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
		return
	}
	if node == "translations" {
		nodes := s.buildLanguageNodes(cat, uiLang)
		writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
		return
	}
	if s.handleBrowsePlans(w, cat, node, uiLang) {
		return
	}
	if strings.HasPrefix(node, "lang:") {
		langCode := strings.TrimPrefix(node, "lang:")
		nodes := s.buildTranslationNodes(cat, langCode, uiLang, false)
		writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
		return
	}
	if strings.HasPrefix(node, "obsolete:") {
		langCode := strings.TrimPrefix(node, "obsolete:")
		nodes := s.buildTranslationNodes(cat, langCode, uiLang, true)
		writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
		return
	}
	if s.handleBrowseTranslationOrBook(w, cat, node, r, uiLang) {
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "browse node not found")
}

func (s *Server) handleBrowseTranslationOrBook(w http.ResponseWriter, cat catalogView, node string, r *http.Request, uiLang string) bool {
	if entry, ok := cat.entries[node]; ok {
		s.writeBrowseBooks(w, r, node, entry.Meta, uiLang)
		return true
	}
	trID, book, ok := strings.Cut(node, "/")
	if !ok || !bookCodeRe.MatchString(book) {
		return false
	}
	entry, exists := cat.entries[trID]
	if !exists {
		return false
	}
	s.writeBrowseChapters(w, r, trID, book, entry.Meta, uiLang)
	return true
}

func (s *Server) writeBrowseBooks(w http.ResponseWriter, r *http.Request, trID string, tr upstream.CatalogTranslation, uiLang string) {
	bookInfos, err := s.upstream.Books(r.Context(), trID)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	codes := make([]string, 0, len(bookInfos))
	for _, b := range bookInfos {
		codes = append(codes, b.Code)
	}
	canonID := canon.Normalize(r.URL.Query().Get("bible.canon"))
	ord := canon.OrderBooks(canonID, codes)
	books := append(ord.Ordered, ord.Additional...)
	nodes := make([]map[string]any, 0, len(books))
	for _, book := range books {
		if !bookCodeRe.MatchString(book) {
			continue
		}
		nodes = append(nodes, map[string]any{
			"id":           trID + "/" + book,
			"kind":         "group",
			"title":        canon.BookName(book, uiLang),
			"workId":       trID,
			"workTitle":    tr.DisplayName(uiLang),
			"libraryEntry": false,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) writeBrowseChapters(w http.ResponseWriter, r *http.Request, trID, book string, tr upstream.CatalogTranslation, uiLang string) {
	bookInfos, err := s.upstream.Books(r.Context(), trID)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	bookNode := buildBookOutlineNode(trID, book, chapterCountMap(bookInfos), uiLang)
	children, _ := bookNode["children"].([]map[string]any)
	nodes := make([]map[string]any, 0, len(children))
	for _, ch := range children {
		unitID, _ := ch["unitId"].(string)
		nodes = append(nodes, map[string]any{
			"id":               unitID,
			"kind":             "unit",
			"title":            ch["title"],
			"workId":           trID,
			"workTitle":        tr.DisplayName(uiLang),
			"canonicalUnitKey": ch["canonicalUnitKey"],
			"role":             "bodymatter",
			"libraryEntry":     false,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	cat, err := s.loadCatalogView(r)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	uiLang := requestLang(r)
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"nodes": []any{}})
		return
	}

	// Metadata-only search: match reading plans, translation names, abbreviations, IDs, or language codes.
	var nodes []map[string]any
	for _, p := range s.plans.Search(q) {
		nodes = append(nodes, planGroupBrowseNode(p))
	}
	langOrder := s.sortedLanguages(cat, uiLang)
	for _, langCode := range langOrder {
		ids := s.orderedTranslations(cat, langCode, false)
		for _, id := range ids {
			tr := cat.entries[id].Meta
			hay := strings.ToLower(strings.Join([]string{
				id, langCode, tr.Name.English, tr.Name.EnglishAbbrev, tr.Name.Local, tr.Name.LocalAbbrev,
			}, " "))
			if strings.Contains(hay, q) {
				nodes = append(nodes, translationBrowseNode(id, langCode, tr, uiLang))
			}
		}
	}
	if nodes == nil {
		nodes = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleOutline(w http.ResponseWriter, r *http.Request) {
	workRef := strings.TrimSpace(r.PathValue("workRef"))
	if !validateRef(workRef) {
		writeError(w, http.StatusBadRequest, "invalid_work_ref", "invalid translation identifier")
		return
	}
	if strings.HasPrefix(workRef, "plan/") {
		s.handlePlanOutline(w, r, workRef)
		return
	}
	if !upstream.TranslationIDRe.MatchString(workRef) {
		writeError(w, http.StatusNotFound, "not_found", "translation not found")
		return
	}
	entry, ok, err := s.upstream.LookupTranslation(r.Context(), workRef)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "translation not found")
		return
	}
	bookInfos, err := s.upstream.Books(r.Context(), workRef)
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	codes := make([]string, 0, len(bookInfos))
	for _, b := range bookInfos {
		codes = append(codes, b.Code)
	}
	counts := chapterCountMap(bookInfos)
	uiLang := requestLang(r)
	canonID := canon.Normalize(r.URL.Query().Get("bible.canon"))
	ord := canon.OrderBooks(canonID, codes)
	if len(ord.Ordered) == 0 && len(ord.Additional) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "translation has no books in selected canon")
		return
	}

	nodes := buildBookOutlineNodes(workRef, ord.Ordered, counts, uiLang)
	extra := buildBookOutlineNodes(workRef, ord.Additional, counts, uiLang)
	if len(extra) > 0 {
		title := getUIStrings(uiLang).additionalBooks
		nodes = append(nodes, map[string]any{
			"nodeId":   workRef + "/additional",
			"kind":     "group",
			"title":    title,
			"children": extra,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"workId":          workRef,
		"workTitle":       entry.Meta.DisplayName(uiLang),
		"language":        iso3To2(entry.Meta.Language),
		"canonicalWorkId": canonicalWorkID,
		"editionLabel":    entry.Meta.Abbrev(uiLang),
		"topBarNavDepth":  2,
		"nodes":           nodes,
	})
}

type uiStrings struct {
	preferredLang      string
	additionalBooks    string
	obsoleteGroupTitle string
	helpTitle          string
	helpUsageTitle     string
	helpUsageBody      string
	helpCopyrightTitle string
	helpCopyrightPre   string
	helpCopyrightAnd   string
	helpCopyrightPost  string
	helpFiveDayPre     string
	helpFiveDayPost    string
	helpRCLPre         string
	helpRCLPost        string
	groupTranslations  string
	groupPlans         string
}

var uiMessages = map[string]uiStrings{
	"en": {
		preferredLang:      "eng",
		additionalBooks:    "Additional Books",
		obsoleteGroupTitle: "Older & niche translations",
		helpTitle:          "Bible",
		helpUsageTitle:     "Usage",
		helpUsageBody:      "Browse openly licensed translations by language and select a canonical book ordering in Settings → Source. Section headings are displayed visually only by default; enable \"Key section headings in Morse\" to key them. Toggling it updates the active chapter immediately when online and applies to other cached chapters on next fetch (offline toggles keep cached chapters). For the Revised Common Lectionary, \"Include optional verses\" applies per thread (updates the active reading immediately online and keeps cached readings offline).",
		helpCopyrightTitle: "Copyright & Attribution",
		helpCopyrightPre:   "Scripture texts are served via ",
		helpCopyrightAnd:   " and ",
		helpCopyrightPost:  " under open or Creative Commons licenses (public, cc-by, cc-by-sa, cc-by-nc, cc-by-nc-sa, cc-by-nd, cc-by-nc-nd) as well as equivalent licenses whose restrictions are limited to attribution, non-commercial use, no derivatives, or share-alike (including GNU FDL 1.3 and similar terms). See each translation's detail line in Sources for its specific attribution.",
		helpFiveDayPre:     "The 2027 Five Day Bible Reading Schedule is provided courtesy of Lower Light Publications / ",
		helpFiveDayPost:    ".",
		helpRCLPre:         "Revised Common Lectionary selections are referenced from the ",
		helpRCLPost:        " for non-profit Church and educational use. No scripture texts or prayers are bundled from Vanderbilt.",
		groupTranslations:  "Translations by Language",
		groupPlans:         "Reading Plans",
	},
	"es": {
		preferredLang:      "spa",
		additionalBooks:    "Libros adicionales",
		obsoleteGroupTitle: "Traducciones antiguas o especializadas",
		helpTitle:          "Biblia",
		helpUsageTitle:     "Uso",
		helpUsageBody:      "Explora traducciones abiertas por idioma y elige el orden canónico en Configuración → Fuente. Los subtítulos se muestran solo visualmente de forma predeterminada; activa \"Transmitir subtítulos en Morse\" para transmitirlos. Al cambiar esta opción, el capítulo activo se actualiza de inmediato con conexión y los demás capítulos en caché se actualizan al volver a descargarlos (sin conexión se conserva la versión en caché). Para el Leccionario Común Revisado, \"Incluir versículos opcionales\" se aplica por hilo (actualiza la lectura activa de inmediato con conexión y conserva la caché sin conexión).",
		helpCopyrightTitle: "Derechos de autor y atribución",
		helpCopyrightPre:   "Los textos provienen de ",
		helpCopyrightAnd:   " y ",
		helpCopyrightPost:  " bajo licencias abiertas o Creative Commons (public, cc-by, cc-by-sa, cc-by-nc, cc-by-nc-sa, cc-by-nd, cc-by-nc-nd), así como licencias equivalentes cuyas restricciones se limitan a atribución, uso no comercial, sin obras derivadas o compartir igual (incluida GNU FDL 1.3 y términos similares). Consulta el detalle de cada traducción en Fuentes para ver su atribución.",
		helpFiveDayPre:     "El plan de lectura bíblica de cinco días 2027 se ofrece por cortesía de Lower Light Publications / ",
		helpFiveDayPost:    ".",
		helpRCLPre:         "Las selecciones del Leccionario Común Revisado provienen de la ",
		helpRCLPost:        " para uso sin fines de lucro en iglesias y educación. No se incluyen textos bíblicos ni oraciones de Vanderbilt.",
		groupTranslations:  "Traducciones por idioma",
		groupPlans:         "Planes de lectura",
	},
}

func getUIStrings(uiLang string) uiStrings {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(uiLang)), "-")
	if s, ok := uiMessages[base]; ok {
		return s
	}
	return uiMessages["en"]
}

func chapterCountMap(infos []upstream.BookInfo) map[string]int {
	counts := make(map[string]int, len(infos))
	for _, b := range infos {
		if b.ChapterCount > 0 {
			counts[b.Code] = b.ChapterCount
		}
	}
	return counts
}

func buildBookOutlineNodes(workRef string, books []string, counts map[string]int, uiLang string) []map[string]any {
	nodes := make([]map[string]any, 0, len(books))
	for _, book := range books {
		if !bookCodeRe.MatchString(book) {
			continue
		}
		nodes = append(nodes, buildBookOutlineNode(workRef, book, counts, uiLang))
	}
	return nodes
}

func buildBookOutlineNode(trID, book string, counts map[string]int, uiLang string) map[string]any {
	count := counts[book]
	if count <= 0 {
		count = 1
		if n, ok := canon.ChapterCount(book); ok {
			count = n
		}
	}
	chapters := make([]int, count)
	for i := range count {
		chapters[i] = i + 1
	}
	children := make([]map[string]any, 0, len(chapters))
	bookTitle := canon.BookName(book, uiLang)
	for _, ch := range chapters {
		unitID := fmt.Sprintf("%s/%s/%d", trID, book, ch)
		children = append(children, map[string]any{
			"nodeId":           unitID,
			"kind":             "unit",
			"title":            canon.ChapterTitle(book, ch, uiLang),
			"unitId":           unitID,
			"pluginRef":        unitID,
			"canonicalUnitKey": fmt.Sprintf("%s/%d", book, ch),
			"role":             "bodymatter",
		})
	}
	return map[string]any{
		"nodeId":   fmt.Sprintf("%s/%s", trID, book),
		"kind":     "group",
		"title":    bookTitle,
		"children": children,
	}
}

func (s *Server) handleContent(w http.ResponseWriter, r *http.Request) {
	unitID := strings.TrimSpace(r.PathValue("unitId"))
	if !validateRef(unitID) {
		writeError(w, http.StatusBadRequest, "invalid_unit_id", "invalid unit identifier")
		return
	}
	if strings.HasPrefix(unitID, "plan/") {
		s.handlePlanContent(w, r, unitID)
		return
	}
	parts := strings.Split(unitID, "/")
	if len(parts) != 3 {
		writeError(w, http.StatusBadRequest, "invalid_unit_id", "expected <translation>/<book>/<chapter>")
		return
	}
	trID, book, chStr := parts[0], strings.ToLower(parts[1]), parts[2]
	if !upstream.TranslationIDRe.MatchString(trID) || !bookCodeRe.MatchString(book) {
		writeError(w, http.StatusBadRequest, "invalid_unit_id", "invalid translation or book code")
		return
	}
	chNum, err := strconv.Atoi(chStr)
	if err != nil || chNum <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_unit_id", "invalid chapter number")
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

	uiLang := requestLang(r)
	docTitle := canon.ChapterTitle(book, chNum, uiLang)
	keySectionHeadings := r.URL.Query().Get(pluginID+".keySectionHeadings") == "true"
	doc, err := s.upstream.AssembleChapter(r.Context(), trID, upstream.ChapterRequest{
		PluginID: pluginID,
		UnitID:   unitID,
		Language: iso3To2(entry.Meta.Language),
		Title:    docTitle,
		Ref:      usx.PassageRef{Book: book, Chapter: chNum},
		Options:  usx.AssembleOptions{KeySectionHeadings: keySectionHeadings},
	})
	if errors.Is(err, usx.ErrChapterNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "chapter not found")
		return
	}
	if err != nil {
		writeUpstreamErr(w, err)
		return
	}
	writeJSONWithCT(w, http.StatusOK, "application/vnd.longmorse.doc+json", doc)
}

func (s *Server) handleHelp(w http.ResponseWriter, r *http.Request) {
	uiLang := requestLang(r)
	msg := getUIStrings(uiLang)
	doc := map[string]any{
		"schemaVersion": 1,
		"language":      uiLang,
		"title":         msg.helpTitle,
		"sections": []map[string]any{
			{
				"id":    "usage",
				"title": msg.helpUsageTitle,
				"blocks": []map[string]any{
					{"kind": "paragraph", "runs": []map[string]string{{"kind": "text", "text": msg.helpUsageBody}}},
				},
			},
			{
				"id":    "copyright",
				"title": msg.helpCopyrightTitle,
				"blocks": []map[string]any{
					{"kind": "paragraph", "runs": []map[string]string{
						{"kind": "text", "text": msg.helpCopyrightPre},
						{"kind": "link", "text": "bible.helloao.org", "href": "https://bible.helloao.org/docs/reference/"},
						{"kind": "text", "text": msg.helpCopyrightAnd},
						{"kind": "link", "text": "fetch.bible", "href": "https://fetch.bible/access/manual/"},
						{"kind": "text", "text": msg.helpCopyrightPost},
					}},
					{"kind": "paragraph", "runs": []map[string]string{
						{"kind": "text", "text": msg.helpFiveDayPre},
						{"kind": "link", "text": "Five Day Bible Reading Program", "href": "https://www.fivedaybiblereading.com/five-day-bible-reading-schedule/"},
						{"kind": "text", "text": msg.helpFiveDayPost},
					}},
					{"kind": "paragraph", "runs": []map[string]string{
						{"kind": "text", "text": msg.helpRCLPre},
						{"kind": "link", "text": "Vanderbilt Divinity Library Revised Common Lectionary", "href": "https://lectionary.library.vanderbilt.edu/"},
						{"kind": "text", "text": msg.helpRCLPost},
					}},
				},
			},
		},
	}
	writeJSONWithETag(w, r, "application/vnd.longmorse.help+json", doc)
}

func (s *Server) buildLanguageNodes(cat catalogView, uiLang string) []map[string]any {
	langOrder := s.sortedLanguages(cat, uiLang)
	nodes := make([]map[string]any, 0, len(langOrder))
	for _, langCode := range langOrder {
		ids := s.orderedTranslations(cat, langCode, false)
		if len(ids) == 0 {
			continue
		}
		label := langLabel(cat, langCode, uiLang)
		nodes = append(nodes, map[string]any{
			"id":           "lang:" + langCode,
			"kind":         "group",
			"title":        label,
			"workId":       "lang:" + langCode,
			"workTitle":    label,
			"libraryEntry": false,
		})
	}
	return nodes
}

func (s *Server) buildTranslationNodes(cat catalogView, langCode, uiLang string, includeObsolete bool) []map[string]any {
	ids := s.orderedTranslations(cat, langCode, includeObsolete)
	nodes := make([]map[string]any, 0, len(ids)+1)
	for _, id := range ids {
		nodes = append(nodes, translationBrowseNode(id, langCode, cat.entries[id].Meta, uiLang))
	}
	if !includeObsolete && len(s.orderedTranslations(cat, langCode, true)) > 0 {
		title := getUIStrings(uiLang).obsoleteGroupTitle
		nodes = append(nodes, map[string]any{
			"id":           "obsolete:" + langCode,
			"kind":         "group",
			"title":        title,
			"workId":       "obsolete:" + langCode,
			"workTitle":    title,
			"libraryEntry": false,
		})
	}
	return nodes
}

func translationBrowseNode(id, langCode string, tr upstream.CatalogTranslation, uiLang string) map[string]any {
	title := tr.DisplayName(uiLang)
	abbrev := tr.Abbrev(uiLang)
	if abbrev == "" {
		abbrev = strings.ToUpper(id)
	}
	detailParts := []string{}
	if tr.Year > 0 {
		detailParts = append(detailParts, strconv.Itoa(tr.Year))
	}
	if lics := tr.LicenseIDs(); len(lics) > 0 {
		detailParts = append(detailParts, strings.Join(lics, ", "))
	}
	if attr := strings.TrimSpace(tr.Copyright.Attribution); attr != "" {
		detailParts = append(detailParts, attr)
	}
	detail := strings.Join(detailParts, " · ")
	if len(detail) > 256 {
		detail = detail[:253] + "..."
	}
	return map[string]any{
		"id":              id,
		"kind":            "group",
		"title":           title,
		"workId":          id,
		"workTitle":       title,
		"language":        iso3To2(langCode),
		"libraryEntry":    true,
		"acquisition":     "on-demand",
		"workRef":         id,
		"canonicalWorkId": canonicalWorkID,
		"editionLabel":    abbrev,
		"editionDetail":   detail,
		"topBarNavDepth":  2,
	}
}

func (s *Server) orderedTranslations(cat catalogView, langCode string, obsoleteOnly bool) []string {
	var promotedList []string
	if s.promoted != nil {
		promotedList = s.promoted[langCode]
	}
	promotedRank := make(map[string]int, len(promotedList))
	for i, id := range promotedList {
		promotedRank[id] = i
	}
	var ids []string
	for id, entry := range cat.entries {
		if entry.Meta.Language != langCode {
			continue
		}
		isObs := config.IsObsolete(entry.Meta.Year, entry.Meta.Tags)
		if obsoleteOnly != isObs {
			continue
		}
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		return compareTranslations(a, b, promotedRank, cat.entries)
	})
	return ids
}

func compareTranslations(a, b string, promotedRank map[string]int, trs map[string]upstream.RegistryEntry) int {
	ra, oka := promotedRank[a]
	rb, okb := promotedRank[b]
	if oka != okb {
		if oka {
			return -1
		}
		return 1
	}
	if oka {
		return ra - rb
	}
	ta, tb := trs[a].Meta, trs[b].Meta
	recA := slices.Contains(ta.Tags, "recommended")
	recB := slices.Contains(tb.Tags, "recommended")
	if recA != recB {
		if recA {
			return -1
		}
		return 1
	}
	if ta.Year != tb.Year {
		return tb.Year - ta.Year
	}
	return strings.Compare(ta.Name.English, tb.Name.English)
}

func (s *Server) sortedLanguages(cat catalogView, uiLang string) []string {
	seen := make(map[string]bool)
	for _, entry := range cat.entries {
		if entry.Meta.Language != "" {
			seen[entry.Meta.Language] = true
		}
	}
	langs := make([]string, 0, len(seen))
	for l := range seen {
		langs = append(langs, l)
	}
	pref := getUIStrings(uiLang).preferredLang
	slices.SortFunc(langs, func(a, b string) int {
		if ra, rb := langRank(a, pref), langRank(b, pref); ra != rb {
			return ra - rb
		}
		return strings.Compare(langLabel(cat, a, uiLang), langLabel(cat, b, uiLang))
	})
	return langs
}

func langRank(code, pref string) int {
	switch code {
	case pref:
		return 0
	case "eng":
		return 1
	case "spa":
		return 2
	default:
		return 3
	}
}

func langLabel(cat catalogView, code, uiLang string) string {
	if l, ok := cat.langs[code]; ok {
		if uiLang != "en" && strings.TrimSpace(l.Local) != "" {
			return l.Local
		}
		if strings.TrimSpace(l.English) != "" {
			return l.English
		}
	}
	return code
}

func iso3To2(code string) string {
	switch code {
	case "eng":
		return "en"
	case "spa":
		return "es"
	default:
		return code
	}
}

func requestLang(r *http.Request) string {
	lang := strings.ToLower(strings.TrimSpace(r.Header.Get("X-LongMorse-Language")))
	if strings.HasPrefix(lang, "es") {
		return "es"
	}
	return "en"
}

func validatePathSegment(val string, allowEmpty bool) bool {
	if val == "" {
		return allowEmpty
	}
	if strings.Contains(val, "..") || strings.Contains(val, "\\") || strings.HasPrefix(val, "/") {
		return false
	}
	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validateRef(val string) bool {
	if !validatePathSegment(val, false) {
		return false
	}
	for _, seg := range strings.Split(val, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func writeUpstreamErr(w http.ResponseWriter, err error) {
	if errors.Is(err, upstream.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "requested resource not found")
		return
	}
	if errors.Is(err, usx.ErrMalformedXML) || errors.Is(err, upstream.ErrMalformedContent) {
		log.Printf("upstream malformed content: %v", err)
		writeError(w, http.StatusBadGateway, "upstream_invalid_content", "upstream content could not be parsed")
		return
	}
	var httpErr *upstream.HTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode >= 400 && httpErr.StatusCode < 500 && httpErr.StatusCode != http.StatusTooManyRequests {
		log.Printf("upstream client error: %v", err)
		writeError(w, http.StatusBadGateway, "upstream_error", "upstream Bible provider rejected the request")
		return
	}
	log.Printf("upstream unavailable: %v", err)
	writeError(w, http.StatusServiceUnavailable, "upstream_unavailable", "upstream Bible provider is temporarily unavailable")
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	writeJSONWithCT(w, status, "application/json; charset=utf-8", v)
}

func writeJSONWithCT(w http.ResponseWriter, status int, ct string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		log.Printf("json marshal error: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(status)
	_, _ = w.Write(raw) //nolint:errcheck // handled by http.Server
}

func writeJSONWithETag(w http.ResponseWriter, r *http.Request, ct string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		log.Printf("json marshal error: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(raw)
	etag := fmt.Sprintf(`"%x"`, sum[:16])
	w.Header().Set("ETag", etag)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw) //nolint:errcheck // handled by http.Server
}
