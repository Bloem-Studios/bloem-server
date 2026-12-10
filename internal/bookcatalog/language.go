package bookcatalog

import "strings"

// ViewerLanguage returns the primary language subtag of an Accept-Language
// header's first entry, lower-cased: "de" for "de-DE,de;q=0.9,en;q=0.8". It
// returns "" for a missing header, a wildcard or anything that is not a
// language tag.
func ViewerLanguage(acceptLanguage string) string {
	first, _, _ := strings.Cut(acceptLanguage, ",")
	tag, _, _ := strings.Cut(first, ";")
	primary, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
	primary = strings.ToLower(strings.TrimSpace(primary))
	if len(primary) < 2 || len(primary) > 3 {
		return ""
	}
	for _, c := range primary {
		if c < 'a' || c > 'z' {
			return ""
		}
	}
	return primary
}

// openLibraryLanguages maps primary language subtags to the MARC codes Open
// Library keys its languages by (/languages/eng). Languages without an entry
// fall back to English.
var openLibraryLanguages = map[string]string{
	"ar": "ara", "bg": "bul", "ca": "cat", "cs": "cze", "cy": "wel", "da": "dan",
	"de": "ger", "el": "gre", "en": "eng", "es": "spa", "et": "est", "eu": "baq",
	"fa": "per", "fi": "fin", "fr": "fre", "ga": "gle", "gl": "glg", "he": "heb",
	"hi": "hin", "hr": "hrv", "hu": "hun", "hy": "arm", "id": "ind", "is": "ice",
	"it": "ita", "ja": "jpn", "ka": "geo", "ko": "kor", "lt": "lit", "lv": "lav",
	"ms": "may", "nb": "nor", "nl": "dut", "nn": "nor", "no": "nor", "pl": "pol",
	"pt": "por", "ro": "rum", "ru": "rus", "sk": "slo", "sl": "slv", "sq": "alb",
	"sr": "srp", "sv": "swe", "th": "tha", "tr": "tur", "uk": "ukr", "ur": "urd",
	"vi": "vie", "zh": "chi",
}

// openLibraryLanguage returns the Open Library code for a primary language
// subtag, or "" when it has none.
func openLibraryLanguage(primary string) string {
	return openLibraryLanguages[strings.ToLower(primary)]
}
