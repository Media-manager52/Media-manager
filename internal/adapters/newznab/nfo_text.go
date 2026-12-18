package newznab

import (
	"encoding/xml"
	"html"
	"strings"
	"unicode"
)

// nfoText turns a provider NFO response into plain lines. Providers return a
// raw text NFO, an RSS item whose description holds it, or (DrunkenSlug's
// t=info) HTML with <br /> line breaks and entities.
func nfoText(body []byte) (string, bool) {
	if len(body) > 1<<20 {
		return "", false
	}
	text := string(body)
	trimmed := strings.TrimSpace(text)
	if lower := strings.ToLower(trimmed); strings.HasPrefix(lower, "<?xml") || strings.HasPrefix(lower, "<rss") || strings.HasPrefix(lower, "<error") {
		if _, provider := providerErrorDocument(body); provider {
			return "", false
		}
		var rss struct {
			Channel struct {
				Items []struct {
					Description string `xml:"description"`
				} `xml:"item"`
			} `xml:"channel"`
		}
		if xml.Unmarshal(body, &rss) != nil || len(rss.Channel.Items) != 1 {
			return "", false
		}
		text = rss.Channel.Items[0].Description
	}
	if nfoBreak.MatchString(text) || strings.Contains(text, "&nbsp;") || strings.Contains(text, "&amp;") || strings.Contains(text, "&#") ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(text)), "<pre") {
		// HTML NFO: <br> lines, or a <pre> block with numeric entities (omgwtfnzbs).
		text = nfoBreak.ReplaceAllString(text, "\n")
		text = nfoTag.ReplaceAllString(text, "")
		text = html.UnescapeString(text)
	}
	text = nfoBBCode.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return text, true
}

// nfoLine strips release-group framing (box drawing, block characters and
// other symbols) from both ends of a line.
func nfoLine(line string) string {
	return strings.TrimFunc(line, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '(' && r != ')'
	})
}

// nfoLanguageList reads one stated list such as "DANISH, FINNISH (forced)" or
// "English (US), da (sdh)". complete is false when anything that is neither a
// recognized language nor a known qualifier remains.
func nfoLanguageList(value string) (languages []string, none, complete bool) {
	value = strings.TrimSpace(value)
	if loc := nfoColumnBreak.FindStringIndex(value); loc != nil {
		// "SUBTITLES: English      RUNTIME: 1h" — the list ends at the column gap.
		value = value[:loc[0]]
	}
	value = nfoParenthetical.ReplaceAllString(value, " ")
	value = strings.Trim(strings.TrimSpace(value), ".:;")
	if nfoNone[strings.ToLower(value)] {
		return nil, true, true
	}
	complete = true
	seen := map[string]bool{}
	for _, word := range nfoLanguageWord.FindAllString(value, -1) {
		word = strings.ToLower(word)
		if word == "" || nfoQualifiers[word] {
			continue
		}
		language, ok := nfoLanguageNames[word]
		if !ok {
			complete = false
			continue
		}
		if !seen[language] {
			seen[language] = true
			languages = append(languages, language)
		}
	}
	for _, r := range value {
		if r >= '0' && r <= '9' {
			// "2 subs", "UTF-8": not a plain language list.
			complete = false
			break
		}
	}
	return languages, false, complete && len(languages) > 0
}
