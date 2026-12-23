package stremio

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	foreignSpeechTag   = regexp.MustCompile(`(?i)(?:^|[. _-])(?:french|german|italian|spanish|dutch|norwegian|swedish|finnish|polish|russian|deutsch|truefrench)(?:[. _-]|$)`)
	streamingSourceTag = regexp.MustCompile(`(?i)(?:^|[. _-])(NF|AMZN|DSNP|HMAX|ATVP|Viaplay|TV2PLAY|DRTV|MAX)(?:[. _-]|$)`)
	multiSpeechTag     = regexp.MustCompile(`(?i)(?:^|[. _-])(?:multi|dual|nordic)(?:[. _-]|$)`)
)

// namesForeignSpeech reads the tags of a name only: "The French Dispatch" is
// a title.
func namesForeignSpeech(title string) bool {
	return foreignSpeechTag.MatchString(strings.Join(languageTokens(title), "."))
}

type streamForecast struct {
	Audio      int    `json:"audio"`
	Readable   int    `json:"readable"`
	Compatible int    `json:"compatible"`
	Matches    int    `json:"matches"`
	Reason     string `json:"reason"`
}

type speechFeatures struct {
	keys       []string
	prior      int
	reason     string
	explorable bool
	untagged   bool
}

func knownAudioClaim(values []string) bool {
	for _, v := range values {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "", "und", "zxx", "mul", "unknown", "ukendt":
			continue
		default:
			return true
		}
	}
	return false
}

func streamFeatures(row StreamSample, item catalogSnapshotItem) speechFeatures {
	r := usenetRelease{Title: row.Title}
	resolution := qualityFromFacts(r)
	source := strconv.Itoa(titleSourceRank(row.Title))
	group := exploreReleaseGroup(row.Title)
	original := strings.ToLower(item.Language)
	var hint string
	f := speechFeatures{}
	// Starting weights are conservative ordering rules. A forecast only
	// affects priority and can never confirm a track or suppress a viewer.
	switch {
	case hasDanish(row.Claim):
		hint, f.prior, f.reason = "claim", 86, "Indexeren melder dansk lyd"
	case danishDubTag.MatchString(row.Title):
		hint, f.prior, f.reason = "dub", 82, "Navnet angiver dansk tale"
	case nordicEnglishTag.MatchString(row.Title):
		hint, f.prior, f.reason = "nordic-eng", 68, "Nordisk og engelsk lyd er mulig"
	case danishNameTag.MatchString(row.Title):
		hint, f.prior, f.reason = "danish", 50, "Dansk navnetag"
	case original == "da":
		hint, f.prior, f.reason = "original", 56, "Dansk originalsprog"
	case namesForeignSpeech(row.Title):
		hint, f.prior, f.reason = "foreign", 7, "Navnet peger på et andet sprog"
	case multiSpeechTag.MatchString(row.Title):
		hint, f.prior, f.reason = "multi", 29, "Mulighed for flere lydspor"
	default:
		hint, f.prior, f.reason, f.untagged = "plain", 24, "Ingen oplysninger om dansk tale", true
	}
	if knownAudioClaim(row.Claim) && !hasDanish(row.Claim) {
		hint += "-other"
		f.prior = max(4, f.prior*2/3)
		f.reason += " · kun andre sprog oplyst"
	}
	if namesForeignSpeech(row.Title) && !hasDanish(row.Claim) && !danishDubTag.MatchString(row.Title) && hint != "foreign" {
		f.prior = max(4, f.prior/2)
		f.reason += " · fremmedsproget navnetag"
	}
	f.keys = []string{"hint/" + hint, "format/" + source + "/" + resolution + "/" + hint}
	if group != "" {
		f.keys = append(f.keys, "group/"+group, "edition/"+group+"/"+source+"/"+resolution)
	}
	if row.Indexer != "" {
		f.keys = append(f.keys, "indexer/"+row.Indexer+"/"+hint)
	}
	if original != "" {
		f.keys = append(f.keys, "original/"+original+"/"+hint)
	}
	if len(item.Genres) > 0 {
		f.keys = append(f.keys, "genre/"+strings.ToLower(item.Genres[0])+"/"+hint)
	}
	if row.Year >= 1880 {
		f.keys = append(f.keys, "decade/"+strconv.Itoa(row.Year/10)+"/"+hint)
	}
	if service := streamingSourceTag.FindStringSubmatch(row.Title); len(service) > 1 {
		f.keys = append(f.keys, "service/"+strings.ToLower(service[1])+"/"+hint)
	}
	if row.ID != "" && row.Season > 0 {
		f.keys = append(f.keys, "series/"+row.ID+"/"+group, fmt.Sprintf("season/%s/%d/%s", row.ID, row.Season, group))
	}
	_, eligible := exploreRank(r, nil)
	f.explorable = eligible && original != "da" && premeasureTier(r, false) == 0 && !hasDanish(row.Claim)
	return f
}

func (m *streamModel) predict(f speechFeatures) streamForecast {
	p := streamForecast{Audio: f.prior, Readable: 95, Compatible: 97, Reason: f.reason}
	if m == nil {
		return p
	}
	var weighted, total, read, tv int
	for _, key := range f.keys {
		rate := m.rates[key]
		// Cap the weight of large buckets so broad groups cannot drown out
		// the specific season, format or provider.
		if rate.N > 0 {
			weight := min(rate.N, 20)
			weighted += weight * rate.estimate(f.prior, 10)
			total += weight
			p.Matches = max(p.Matches, rate.N)
		}
		read += m.rates["read/"+key].estimate(95, 15)
		tv += m.rates["tv/"+key].estimate(97, 15)
	}
	if total > 0 {
		p.Audio = (weighted + total/2) / total
	}
	p.Readable, p.Compatible = read/len(f.keys), tv/len(f.keys)
	return p
}

func (u *usenetService) forecast(t target, r usenetRelease, year int, original bool) streamForecast {
	var item catalogSnapshotItem
	if u.a != nil {
		item, _ = u.a.currentSnapshot().Lookup(t.IMDb)
	}
	if original {
		item.Language = "da"
	}
	if year == 0 {
		year, _ = strconv.Atoi(item.ReleaseInfo)
	}
	row := StreamSample{Title: r.Title, Indexer: r.Indexer, ID: t.IMDb, Season: t.Season, Year: year}
	if !isMeasured(r) {
		for _, key := range []string{"audio_languages", "language"} {
			for _, fact := range r.Facts {
				if fact.Name == key && fact.State == "observed" && knownAudioClaim(fact.Values) {
					row.Claim = fact.Values
					break
				}
			}
			if len(row.Claim) > 0 {
				break
			}
		}
	}
	p := u.learning.model.Load().predict(streamFeatures(row, item))
	if r.Cached {
		p.Reason += " · NZB i cache"
	}
	return p
}

// Keep source and resolution as tie breakers for similar estimates.
func (p streamForecast) priority(kids bool) int {
	q := p.Readable * p.Compatible
	if kids {
		q = q * p.Audio / 100
	}
	return q / 500
}
