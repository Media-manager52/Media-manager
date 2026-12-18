package stremio

import (
	"strings"
)

var danishGenreNames = map[string]string{
	"action":             "Action",
	"action & adventure": "Action og eventyr",
	"adventure":          "Eventyr",
	"animation":          "Animation",
	"biography":          "Biografi",
	"comedy":             "Komedie",
	"crime":              "Krimi",
	"documentary":        "Dokumentar",
	"drama":              "Drama",
	"family":             "Familie",
	"fantasy":            "Fantasy",
	"film-noir":          "Film noir",
	"game-show":          "Quizshow",
	"history":            "Historie",
	"horror":             "Gyser",
	"kids":               "Børn",
	"music":              "Musik",
	"musical":            "Musical",
	"mystery":            "Mysterium",
	"news":               "Nyheder",
	"reality":            "Reality",
	"reality-tv":         "Reality",
	"romance":            "Romantik",
	"sci-fi":             "Science Fiction",
	"sci-fi & fantasy":   "Sci-Fi og fantasy",
	"science fiction":    "Science Fiction",
	"short":              "Kortfilm",
	"soap":               "Sæbeopera",
	"sport":              "Sport",
	"talk":               "Talkshow",
	"talk-show":          "Talkshow",
	"thriller":           "Thriller",
	"tv movie":           "TV-Film",
	"war":                "Krig",
	"war & politics":     "Krig og politik",
	"western":            "Western",
}

func translateDanishGenres(raw any) []string {
	var source []string
	switch list := raw.(type) {
	case []string:
		source = list
	case []any:
		source = make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				source = append(source, s)
			}
		}
	default:
		return nil
	}
	if len(source) == 0 {
		return nil
	}
	translated := make([]string, 0, len(source))
	for _, genre := range source {
		trimmed := strings.TrimSpace(genre)
		if trimmed == "" {
			continue
		}
		if da, ok := danishGenreNames[strings.ToLower(trimmed)]; ok {
			translated = append(translated, da)
		} else {
			translated = append(translated, trimmed)
		}
	}
	return translated
}
