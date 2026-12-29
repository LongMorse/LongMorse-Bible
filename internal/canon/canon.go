// Package canon defines canonical book ordering tables for Protestant, Catholic,
// Eastern/Greek Orthodox, Slavonic/Russian Orthodox, and Ethiopian Orthodox
// Tewahedo traditions using lowercase 3-letter USX/USFM book codes.
package canon

import (
	"fmt"
	"slices"
	"strings"
)

// Canon IDs exposed in the plugin's settingsSchema.
const (
	Protestant        = "protestant"
	Catholic          = "catholic"
	OrthodoxEastern   = "orthodox-eastern"
	OrthodoxSlavonic  = "orthodox-slavonic"
	OrthodoxEthiopian = "orthodox-ethiopian"
)

// Default is the default canon used when no ?bible.canon parameter is supplied.
const Default = Protestant

// Valid reports whether id names a supported canon.
func Valid(id string) bool {
	_, ok := tables[id]
	return ok
}

// Normalize returns id if valid, else Default.
func Normalize(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if Valid(id) {
		return id
	}
	return Default
}

// ntBooks is the shared 27-book New Testament order.
var ntBooks = []string{
	"mat", "mrk", "luk", "jhn", "act",
	"rom", "1co", "2co", "gal", "eph", "php", "col",
	"1th", "2th", "1ti", "2ti", "tit", "phm",
	"heb", "jas", "1pe", "2pe", "1jn", "2jn", "3jn", "jud", "rev",
}

var protestantOT = []string{
	"gen", "exo", "lev", "num", "deu", "jos", "jdg", "rut",
	"1sa", "2sa", "1ki", "2ki", "1ch", "2ch", "ezr", "neh", "est",
	"job", "psa", "pro", "ecc", "sng",
	"isa", "jer", "lam", "ezk", "dan",
	"hos", "jol", "amo", "oba", "jon", "mic", "nam", "hab", "zep", "hag", "zec", "mal",
}

var catholicOT = []string{
	"gen", "exo", "lev", "num", "deu", "jos", "jdg", "rut",
	"1sa", "2sa", "1ki", "2ki", "1ch", "2ch", "ezr", "neh",
	"tob", "jdt", "est", "1ma", "2ma",
	"job", "psa", "pro", "ecc", "sng", "wis", "sir",
	"isa", "jer", "lam", "bar", "ezk", "dan",
	"hos", "jol", "amo", "oba", "jon", "mic", "nam", "hab", "zep", "hag", "zec", "mal",
}

var orthodoxEasternOT = []string{
	"gen", "exo", "lev", "num", "deu", "jos", "jdg", "rut",
	"1sa", "2sa", "1ki", "2ki", "1ch", "2ch",
	"1es", "ezr", "neh", "tob", "jdt", "est", "esg",
	"1ma", "2ma", "3ma", "4ma",
	"psa", "ps2", "job", "pro", "ecc", "sng", "wis", "sir", "man",
	"hos", "amo", "mic", "jol", "oba", "jon", "nam", "hab", "zep", "hag", "zec", "mal",
	"isa", "jer", "bar", "lam", "lje", "ezk", "dan", "dag", "sus", "bel", "s3y",
}

var orthodoxSlavonicOT = []string{
	"gen", "exo", "lev", "num", "deu", "jos", "jdg", "rut",
	"1sa", "2sa", "1ki", "2ki", "1ch", "2ch",
	"1es", "ezr", "neh", "tob", "jdt", "est", "esg",
	"job", "psa", "ps2", "pro", "ecc", "sng", "wis", "sir",
	"isa", "jer", "lam", "lje", "bar", "ezk", "dan", "dag",
	"hos", "jol", "amo", "oba", "jon", "mic", "nam", "hab", "zep", "hag", "zec", "mal",
	"1ma", "2ma", "3ma", "2es", "man",
}

var orthodoxEthiopianOT = []string{
	"gen", "exo", "lev", "num", "deu", "jos", "jdg", "rut",
	"1sa", "2sa", "1ki", "2ki", "1ch", "2ch", "jub", "eno",
	"ezr", "neh", "1es", "2es", "tob", "jdt", "est", "esg",
	"1ma", "2ma", "3ma", "4ma", "mq1", "mq2", "mq3",
	"psa", "ps2", "pro", "ecc", "sng", "wis", "sir", "job", "man",
	"isa", "jer", "lam", "bar", "lje", "ezk", "dan", "dag", "sus", "bel", "s3y",
	"hos", "amo", "mic", "jol", "oba", "jon", "nam", "hab", "zep", "hag", "zec", "mal",
}

var tables = map[string][]string{
	Protestant:        concatBooks(protestantOT, ntBooks),
	Catholic:          concatBooks(catholicOT, ntBooks),
	OrthodoxEastern:   concatBooks(orthodoxEasternOT, ntBooks),
	OrthodoxSlavonic:  concatBooks(orthodoxSlavonicOT, ntBooks),
	OrthodoxEthiopian: concatBooks(orthodoxEthiopianOT, ntBooks),
}

func concatBooks(a, b []string) []string {
	out := make([]string, 0, len(a)+len(b))
	out = append(out, a...)
	out = append(out, b...)
	return out
}

// OrderResult holds ordered canonical books plus any extra codes absent from the selected canon.
type OrderResult struct {
	Ordered    []string
	Additional []string
}

// OrderBooks intersects available 3-letter USX/USFM codes with the selected canon table.
// Extra valid codes not in the selected table are returned sorted in Additional.
func OrderBooks(canonID string, available []string) OrderResult {
	canonID = Normalize(canonID)
	availSet := make(map[string]bool, len(available))
	for _, b := range available {
		code := strings.ToLower(strings.TrimSpace(b))
		if len(code) == 3 {
			availSet[code] = true
		}
	}
	seen := make(map[string]bool, len(availSet))
	var res OrderResult
	for _, code := range tables[canonID] {
		if availSet[code] {
			res.Ordered = append(res.Ordered, code)
			seen[code] = true
		}
	}
	for code := range availSet {
		if !seen[code] {
			res.Additional = append(res.Additional, code)
		}
	}
	slices.Sort(res.Additional)
	return res
}

var bookNames = map[string]map[string]string{
	"en": {
		"gen": "Genesis", "exo": "Exodus", "lev": "Leviticus", "num": "Numbers", "deu": "Deuteronomy",
		"jos": "Joshua", "jdg": "Judges", "rut": "Ruth", "1sa": "1 Samuel", "2sa": "2 Samuel",
		"1ki": "1 Kings", "2ki": "2 Kings", "1ch": "1 Chronicles", "2ch": "2 Chronicles",
		"ezr": "Ezra", "neh": "Nehemiah", "est": "Esther", "esg": "Esther (Greek)",
		"job": "Job", "psa": "Psalms", "ps2": "Psalm 151", "pro": "Proverbs", "ecc": "Ecclesiastes",
		"sng": "Song of Songs", "isa": "Isaiah", "jer": "Jeremiah", "lam": "Lamentations",
		"ezk": "Ezekiel", "dan": "Daniel", "dag": "Daniel (Greek)", "hos": "Hosea", "jol": "Joel",
		"amo": "Amos", "oba": "Obadiah", "jon": "Jonah", "mic": "Micah", "nam": "Nahum",
		"hab": "Habakkuk", "zep": "Zephaniah", "hag": "Haggai", "zec": "Zechariah", "mal": "Malachi",
		"tob": "Tobit", "jdt": "Judith", "wis": "Wisdom", "sir": "Sirach", "bar": "Baruch",
		"lje": "Letter of Jeremiah", "1ma": "1 Maccabees", "2ma": "2 Maccabees",
		"3ma": "3 Maccabees", "4ma": "4 Maccabees", "1es": "1 Esdras", "2es": "2 Esdras",
		"man": "Prayer of Manasseh", "sus": "Susanna", "bel": "Bel and the Dragon",
		"s3y": "Song of the Three Young Men", "jub": "Jubilees", "eno": "1 Enoch",
		"mq1": "1 Meqabyan", "mq2": "2 Meqabyan", "mq3": "3 Meqabyan",
		"mat": "Matthew", "mrk": "Mark", "luk": "Luke", "jhn": "John", "act": "Acts",
		"rom": "Romans", "1co": "1 Corinthians", "2co": "2 Corinthians", "gal": "Galatians",
		"eph": "Ephesians", "php": "Philippians", "col": "Colossians", "1th": "1 Thessalonians",
		"2th": "2 Thessalonians", "1ti": "1 Timothy", "2ti": "2 Timothy", "tit": "Titus",
		"phm": "Philemon", "heb": "Hebrews", "jas": "James", "1pe": "1 Peter", "2pe": "2 Peter",
		"1jn": "1 John", "2jn": "2 John", "3jn": "3 John", "jud": "Jude", "rev": "Revelation",
	},
	"es": {
		"gen": "Génesis", "exo": "Éxodo", "lev": "Levítico", "num": "Números", "deu": "Deuteronomio",
		"jos": "Josué", "jdg": "Jueces", "rut": "Rut", "1sa": "1 Samuel", "2sa": "2 Samuel",
		"1ki": "1 Reyes", "2ki": "2 Reyes", "1ch": "1 Crónicas", "2ch": "2 Crónicas",
		"ezr": "Esdras", "neh": "Nehemías", "est": "Ester", "job": "Job", "psa": "Salmos",
		"pro": "Proverbios", "ecc": "Eclesiastés", "sng": "Cantares", "isa": "Isaías",
		"jer": "Jeremías", "lam": "Lamentaciones", "ezk": "Ezequiel", "dan": "Daniel",
		"hos": "Oseas", "jol": "Joel", "amo": "Amós", "oba": "Abdías", "jon": "Jonás",
		"mic": "Miqueas", "nam": "Nahúm", "hab": "Habacuc", "zep": "Sofonías", "hag": "Hageo",
		"zec": "Zacarías", "mal": "Malaquías", "tob": "Tobías", "jdt": "Judit",
		"wis": "Sabiduría", "sir": "Eclesiástico", "bar": "Baruc", "1ma": "1 Macabeos",
		"2ma": "2 Macabeos", "mat": "Mateo", "mrk": "Marcos", "luk": "Lucas", "jhn": "Juan",
		"act": "Hechos", "rom": "Romanos", "1co": "1 Corintios", "2co": "2 Corintios",
		"gal": "Gálatas", "eph": "Efesios", "php": "Filipenses", "col": "Colosenses",
		"1th": "1 Tesalonicenses", "2th": "2 Tesalonicenses", "1ti": "1 Timoteo",
		"2ti": "2 Timoteo", "tit": "Tito", "phm": "Filemón", "heb": "Hebreos",
		"jas": "Santiago", "1pe": "1 Pedro", "2pe": "2 Pedro", "1jn": "1 Juan",
		"2jn": "2 Juan", "3jn": "3 Juan", "jud": "Judas", "rev": "Apocalipsis",
	},
}

// BookName returns a localized display name for a 3-letter USX/USFM book code.
func BookName(code, lang string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	baseLang, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(lang)), "-")
	if names, ok := bookNames[baseLang]; ok {
		if name, ok := names[code]; ok {
			return name
		}
	}
	if name, ok := bookNames["en"][code]; ok {
		return name
	}
	return strings.ToUpper(code)
}

var singularChapterNames = map[string]map[string]string{
	"en": {"psa": "Psalm"},
	"es": {"psa": "Salmo"},
}

// ChapterTitle returns a localized display/announcement title for a single chapter,
// using singular form for Psalms ("Psalm 3" / "Salmo 3") while keeping BookName plural.
func ChapterTitle(code string, chapter int, lang string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	baseLang, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(lang)), "-")
	if names, ok := singularChapterNames[baseLang]; ok {
		if name, ok := names[code]; ok {
			return fmt.Sprintf("%s %d", name, chapter)
		}
	}
	if name, ok := singularChapterNames["en"][code]; ok && baseLang != "es" {
		return fmt.Sprintf("%s %d", name, chapter)
	}
	return fmt.Sprintf("%s %d", BookName(code, lang), chapter)
}

var standardChapters = map[string]int{
	"gen": 50, "exo": 40, "lev": 27, "num": 36, "deu": 34,
	"jos": 24, "jdg": 21, "rut": 4, "1sa": 31, "2sa": 24,
	"1ki": 22, "2ki": 25, "1ch": 29, "2ch": 36, "ezr": 10, "neh": 13, "est": 10, "esg": 16,
	"job": 42, "psa": 150, "ps2": 1, "pro": 31, "ecc": 12, "sng": 8,
	"isa": 66, "jer": 52, "lam": 5, "ezk": 48, "dan": 12, "dag": 14,
	"hos": 14, "jol": 3, "amo": 9, "oba": 1, "jon": 4, "mic": 7, "nam": 3, "hab": 3, "zep": 3, "hag": 2, "zec": 14, "mal": 4,
	"tob": 14, "jdt": 16, "wis": 19, "sir": 51, "bar": 6, "lje": 1,
	"1ma": 16, "2ma": 15, "3ma": 7, "4ma": 18, "1es": 9, "2es": 16,
	"man": 1, "sus": 1, "bel": 1, "s3y": 1,
	"jub": 50, "eno": 108, "mq1": 36, "mq2": 21, "mq3": 10,
	"mat": 28, "mrk": 16, "luk": 24, "jhn": 21, "act": 28,
	"rom": 16, "1co": 16, "2co": 13, "gal": 6, "eph": 6, "php": 4, "col": 4,
	"1th": 5, "2th": 3, "1ti": 6, "2ti": 4, "tit": 3, "phm": 1,
	"heb": 13, "jas": 5, "1pe": 5, "2pe": 3, "1jn": 5, "2jn": 1, "3jn": 1, "jud": 1, "rev": 22,
}

// ChapterCount returns the standard chapter count for a 3-letter USX/USFM book code.
func ChapterCount(code string) (int, bool) {
	n, ok := standardChapters[strings.ToLower(strings.TrimSpace(code))]
	return n, ok
}
