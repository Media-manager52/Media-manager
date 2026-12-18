package stremio

import (
	"crypto/sha256"
	"encoding/base64"
	"html/template"
)

// portalSegment is a person's own page: <base>/<personal token>/min-side.
// The personal token already is the person's key to watch, so the page needs
// no other login. It shows how to install the address, lets the person set
// their own TV preferences, and lists what they watched. It never shows other
// people, the shared tokens, or anything the owner manages.
const portalSegment = "min-side"

// portalHistoryDays is how far back "Det har du set" reaches.
const portalHistoryDays = 30

var portalProfileNames = map[string]string{"main": "Voksen", "teen": "Unge", "kids": "Børn"}

// portalScript copies a personal address when the person taps Kopiér, with a
// selection-based fallback for browsers without the clipboard API.
const portalScript = `document.addEventListener("click",function(event){var button=event.target&&event.target.closest?event.target.closest("button[data-copy]"):null;if(!button)return;var text=button.getAttribute("data-copy")||"";function done(){var label=button.getAttribute("data-label")||button.textContent;button.setAttribute("data-label",label);button.textContent="Kopieret";clearTimeout(button._copyTimer);button._copyTimer=setTimeout(function(){button.textContent=label},2000)}function fallback(){var field=document.createElement("textarea");field.value=text;field.setAttribute("readonly","");field.style.position="fixed";field.style.opacity="0";document.body.appendChild(field);field.select();var ok=false;try{ok=document.execCommand("copy")}catch(error){}field.remove();if(ok)done()}if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(text).then(done,fallback)}else{fallback()}});`

var portalScriptHash = func() string {
	sum := sha256.Sum256([]byte(portalScript))
	return base64.StdEncoding.EncodeToString(sum[:])
}()

var portalDevices = []struct{ Code, Label string }{
	{Device4K, "4K-tv"}, {DeviceHD, "HD-tv"}, {DeviceMobile, "Mobil"}, {"", "Automatisk"},
}

var portalDolbyVision = []struct{ Code, Label string }{
	{DolbyVisionYes, "Ja"}, {DolbyVisionNo, "Nej"}, {DolbyVisionUnknown, "Ved ikke"},
}

var portalLanguages = []struct{ Code, Label string }{
	{LanguageDanishAudio, "Dansk tale"}, {LanguageDanishSubtitles, "Dansk tekst"}, {LanguageAny, "Ingen krav"},
}

type portalWatch struct {
	ID, Title, Detail, When string
	Done                    bool
}

type portalContinue struct {
	Title, Detail, Progress string
}

type portalStream struct {
	ID, Title, Device, Playing string
}

type portalTitle struct {
	IMDb, Title, Detail, Poster string
	Saved                       bool
}

type portalCase struct {
	Title, Category, When, Reply string
	Resolved                     bool
}

type portalWeekTitle struct {
	Title, Count string
}

type portalWeek struct {
	Watched string
	Titles  []portalWeekTitle
}

type portalHistoryItem struct {
	ID, Title, Detail, Poster, Progress, When string
}

type portalHistory struct {
	Items []portalHistoryItem
	More  []portalHistoryItem
	Error string
}

type portalView struct {
	Name, Profile, ManifestURL, PortalURL, CollectionsURL string
	StremioURL                                            template.URL
	QR                                                    template.HTML
	Device, DolbyVision, Language                         string
	DeviceHint, DolbyVisionHint, LanguageHint             string
	Saved, Error                                          string
	Devices                                               []struct{ Code, Label string }
	DolbyVisionChoices                                    []struct{ Code, Label string }
	Languages                                             []struct{ Code, Label string }
	MaxStreams                                            int
	Ends                                                  string
	Watches                                               []portalWatch
	Continue                                              []portalContinue
	Streams                                               []portalStream
	StreamUsage                                           string
	HistoryDays                                           int
	CanReport                                             bool
	Categories                                            []struct{ Code, Label string }
	Cases                                                 []portalCase
	CanList                                               bool
	Query                                                 string
	Results                                               []portalTitle
	List                                                  []portalTitle
	Week                                                  *portalWeek
	History                                               *portalHistory
}

func (portalView) Script() template.JS { return template.JS(portalScript) }
