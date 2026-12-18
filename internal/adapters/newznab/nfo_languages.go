package newznab

import (
	"strings"
)

// ParseNFOLanguages reads subtitle and audio language evidence from an NFO.
func ParseNFOLanguages(body []byte) NFOLanguages {
	text, ok := nfoText(body)
	if !ok {
		return NFOLanguages{}
	}
	result := NFOLanguages{}
	subtitles, audio, mentions := map[string]bool{}, map[string]bool{}, map[string]bool{}
	add := func(set map[string]bool, list *[]string, language string) {
		if !set[language] {
			set[language] = true
			*list = append(*list, language)
		}
	}
	type section struct {
		kind     string
		language string
		known    bool
	}
	var sections []section
	current := -1
	sceneKnown, sceneUnknown := false, false
	lines := strings.Split(text, "\n")
	for index := 0; index < len(lines); index++ {
		line := nfoLine(strings.TrimSpace(lines[index]))
		if line == "" {
			continue
		}
		if match := nfoHeading.FindStringSubmatch(line); match != nil {
			kind := strings.ToLower(match[1])
			sections = append(sections, section{kind: kind})
			current = len(sections) - 1
			continue
		}
		if key, value, hasValue := strings.Cut(line, ":"); current >= 0 && hasValue && strings.EqualFold(strings.TrimSpace(key), "language") {
			// MediaInfo: the section's own language.
			s := &sections[current]
			languages, _, complete := nfoLanguageList(value)
			if complete && len(languages) == 1 {
				s.language, s.known = languages[0], true
			}
			continue
		}
		if match := nfoSceneSubtitle.FindStringSubmatch(line); match != nil {
			value := match[2]
			if nfoEnumerated.MatchString(value) {
				// "Subs : 1: English" continued by "       2: Danish" lines:
				// every numbered entry belongs to the same list.
				entries := []string{nfoEnumerated.ReplaceAllString(value, "")}
				for index+1 < len(lines) {
					next := nfoLine(strings.TrimSpace(lines[index+1]))
					if !nfoEnumerated.MatchString(next) {
						break
					}
					entries = append(entries, nfoEnumerated.ReplaceAllString(next, ""))
					index++
				}
				value = strings.Join(entries, ", ")
			}
			languages, none, complete := nfoLanguageList(value)
			switch {
			case none:
				sceneKnown = true
			case complete:
				sceneKnown = true
				for _, language := range languages {
					add(subtitles, &result.Subtitles, language)
				}
			default:
				sceneUnknown = true
				for _, language := range languages {
					// A partly recognized line still proves the languages it names.
					add(subtitles, &result.Subtitles, language)
				}
			}
			continue
		}
		if match := nfoSceneAudio.FindStringSubmatch(line); match != nil && current < 0 {
			languages, _, _ := nfoLanguageList(match[2])
			for _, language := range languages {
				add(mentions, &result.AudioMentions, language)
			}
		}
	}
	textSections, textKnown := 0, true
	audioSections, audioKnown := 0, true
	for _, s := range sections {
		switch s.kind {
		case "text":
			textSections++
			if s.known {
				add(subtitles, &result.Subtitles, s.language)
			} else {
				textKnown = false
			}
		case "audio":
			audioSections++
			if s.known {
				add(audio, &result.Audio, s.language)
			} else {
				audioKnown = false
			}
		}
	}
	// MediaInfo without any Text section describes only the video file:
	// external subtitle files may still exist, so it proves nothing.
	mediaInfoKnown := textSections > 0 && textKnown
	mediaInfoUnknown := textSections > 0 && !textKnown
	result.SubtitlesKnown = (mediaInfoKnown || sceneKnown) && !mediaInfoUnknown && !sceneUnknown
	result.AudioKnown = audioSections > 0 && audioKnown
	return result
}
