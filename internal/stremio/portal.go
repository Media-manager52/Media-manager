package stremio

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"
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

var portalPage = template.Must(template.New("portal").Parse(`<!doctype html>
<html lang="da"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer"><meta name="robots" content="noindex">
<title>{{.Name}} · Min side</title><style>
:root{color-scheme:dark}*{box-sizing:border-box}
body{margin:0;background:#0b1410 radial-gradient(ellipse at top,#123524 0,#0b1410 60%) no-repeat;color:#e7f2ec;font:16px/1.55 system-ui,-apple-system,"Segoe UI",sans-serif;min-height:100vh}
main{max-width:720px;margin:0 auto;padding:28px 18px 60px}
h1{font-size:1.9rem;line-height:1.2;margin:.2em 0}h2{font-size:1.15rem;margin:0 0 .6em}
.tag{display:inline-block;padding:2px 10px;border-radius:99px;background:#1d4a33;color:#9fe3bd;font-size:.85rem;font-weight:600}
section{background:#111f18;border:1px solid #1f3a2b;border-radius:16px;padding:20px;margin:18px 0;box-shadow:0 0 40px #3fbf7f12}
p{color:#b8cfc2;margin:.4em 0}ol{padding-left:1.2em;color:#b8cfc2}li{margin:.3em 0}
input[readonly]{width:100%;padding:11px;border:1px solid #2c5a42;border-radius:10px;background:#08100c;color:#e7f2ec;font:13px ui-monospace,monospace;min-height:40px}
.addr-block{margin-top:14px}.addr-label{font-weight:600;color:#e7f2ec;margin:0 0 6px}.addr-row{display:flex;gap:10px;align-items:stretch}.addr{flex:1;min-width:0;margin:0;padding:12px 14px;border:1px solid #2c5a42;border-radius:10px;background:#08100c;color:#e7f2ec;font:600 1.05rem/1.4 ui-monospace,monospace;overflow-wrap:anywhere;word-break:break-all;user-select:all;-webkit-user-select:all;min-height:48px;display:flex;align-items:center;cursor:text}.btn.copy{margin-top:0;flex:none;min-height:48px;padding:10px 14px}
.qr{display:flex;gap:18px;align-items:center;flex-wrap:wrap;margin-top:14px}.qr svg{width:170px;height:170px;background:#fff;border-radius:12px;padding:8px;flex:none}
a{color:#8fe0b4}.btn{display:inline-block;margin-top:10px;padding:10px 16px;border-radius:10px;background:#3fbf7f;color:#04140b;font-weight:700;text-decoration:none;border:0;font-size:1rem;cursor:pointer;min-height:40px}
label{display:block;margin:10px 0 4px;font-weight:600}textarea{width:100%;padding:10px;border-radius:10px;border:1px solid #2c5a42;background:#08100c;color:#e7f2ec;font:inherit}select{width:100%;padding:10px;border-radius:10px;border:1px solid #2c5a42;background:#08100c;color:#e7f2ec;font-size:1rem}
.ok{background:#16402b;border:1px solid #2f8a5c;color:#c9f5dd;padding:10px 14px;border-radius:10px}.bad{background:#4a1d1d;border:1px solid #8a2f2f;color:#f5c9c9;padding:10px 14px;border-radius:10px}
ul.w{list-style:none;padding:0;margin:0}ul.w li{display:flex;justify-content:space-between;gap:12px;padding:9px 0;border-top:1px solid #1f3a2b}ul.w li:first-child{border-top:0}
.hist li{justify-content:flex-start;align-items:flex-start;gap:12px}
.hist .poster{width:44px;height:66px;object-fit:cover;border-radius:6px;flex:none;background:#08100c}
.hist .body{flex:1;min-width:0;overflow-wrap:anywhere}
.hist details{margin-top:4px}
.hist .more{margin-top:6px}
.muted{color:#86a394;font-size:.9rem}summary{min-height:40px;padding:9px 0}
</style><main>
<span class="tag">{{.Profile}}</span>
<h1>Hej {{.Name}}</h1>
<p>Det her er din egen side. Adressen er personlig, så del den ikke med andre.</p>
{{if .Ends}}<p class="ok">Du har et gæstepas. Det virker til {{.Ends}}.</p>{{end}}
{{if .Saved}}<p class="ok" role="status">{{.Saved}}</p>{{end}}{{if .Error}}<p class="bad" role="alert">{{.Error}}</p>{{end}}

{{with .Week}}<section aria-labelledby="week"><h2 id="week">Din uge</h2>
<p>Du har set <strong>{{.Watched}}</strong> denne uge.</p>
{{if .Titles}}<p class="muted">Det har du set mest:</p><ul class="w">{{range .Titles}}<li><strong>{{.Title}}</strong><span class="muted">{{.Count}}</span></li>{{end}}</ul>{{else}}<p class="muted">Du har ikke set nogen titler endnu denne uge.</p>{{end}}
</section>{{end}}

<section aria-labelledby="streams"><h2 id="streams">Du ser lige nu</h2>
{{if .StreamUsage}}<p class="muted">{{.StreamUsage}}</p>{{end}}
{{if .Streams}}<ul class="w" aria-label="Dine aktive streams">{{range .Streams}}<li><div style="flex:1"><strong>{{.Title}}</strong> <span class="muted">{{.Device}}</span><div class="muted">{{.Playing}}</div></div>
<details style="flex:none"><summary class="btn" style="margin-top:0;padding:6px 12px;list-style:none">Stop</summary><form method="post" style="margin-top:8px;text-align:right"><p class="muted" style="margin:0 0 6px">Er du sikker på, at du vil stoppe {{.Title}}?</p><input type="hidden" name="action" value="stream_stop"><input type="hidden" name="session" value="{{.ID}}"><button class="btn" style="margin-top:0;padding:6px 12px" type="submit">Ja, stop</button></form></details>
</li>{{end}}</ul>{{else}}<p class="muted">Ingen er i gang.</p>{{end}}
</section>

{{if .ManifestURL}}<section aria-labelledby="install"><h2 id="install">Sådan kommer du i gang</h2>
<ol><li><strong>Åbn Nuvio</strong></li><li><strong>Tilføj addon-adressen</strong></li><li><strong>Vælg din profil</strong></li></ol>
<div class="addr-block"><p class="addr-label">Din addon-adresse (Nuvio/Stremio)</p><div class="addr-row"><p class="addr">{{.ManifestURL}}</p><button class="btn copy" type="button" data-copy="{{.ManifestURL}}">Kopiér</button></div></div>
{{if .PortalURL}}<div class="addr-block"><p class="addr-label">Din Min side-adresse</p><div class="addr-row"><p class="addr">{{.PortalURL}}</p><button class="btn copy" type="button" data-copy="{{.PortalURL}}">Kopiér</button></div></div>{{end}}
<div class="qr">{{.QR}}<div style="flex:1;min-width:220px"><a class="btn" href="{{.StremioURL}}">Åbn i Stremio</a></div></div>
{{if .CollectionsURL}}<p class="muted" style="margin-top:14px">Samlinger til Nuvio (Indstillinger → Samlinger): <input aria-label="Adresse til samlinger" readonly value="{{.CollectionsURL}}"></p>{{end}}
</section>{{end}}

<section aria-labelledby="settings"><h2 id="settings">Dit tv og din film</h2>
<p>Så vælger vi de filer, der spiller bedst hos dig. Det gælder alle enheder, der bruger din adresse.</p>
<form method="post">
<label for="device">Hvilken slags skærm</label>
<select id="device" name="device">{{range .Devices}}<option value="{{.Code}}"{{if eq .Code $.Device}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<p class="muted">{{.DeviceHint}}</p>
<label for="dv">Dolby Vision</label>
<select id="dv" name="dolby_vision">{{range .DolbyVisionChoices}}<option value="{{.Code}}"{{if eq .Code $.DolbyVision}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<p class="muted">{{.DolbyVisionHint}}</p>
<label for="language">Sprog</label>
<select id="language" name="language">{{range .Languages}}<option value="{{.Code}}"{{if eq .Code $.Language}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<p class="muted">{{.LanguageHint}}</p>
<button class="btn" type="submit">Gem</button>
</form>
{{if .MaxStreams}}<p class="muted" style="margin-top:12px">Du kan se {{.MaxStreams}} ting ad gangen.</p>{{end}}
</section>

{{if .CanList}}<section aria-labelledby="mylist"><h2 id="mylist">Min liste</h2>
<p>Gem film og serier, du vil se. De står øverst i Nuvio under "Min liste".</p>
<form method="get" style="display:flex;gap:8px;margin:10px 0"><label for="q" class="muted" style="position:absolute;left:-9999px">Søg</label><input id="q" name="q" value="{{.Query}}" placeholder="Søg efter en titel" style="flex:1;padding:10px;border-radius:10px;border:1px solid #2c5a42;background:#08100c;color:#e7f2ec;font-size:1rem"><button class="btn" style="margin-top:0" type="submit">Søg</button></form>
{{if .Query}}{{if .Results}}<ul class="w">{{range .Results}}<li><span>{{if .Poster}}<img src="{{.Poster}}" alt="" width="36" height="54" style="border-radius:6px;vertical-align:middle;margin-right:8px">{{end}}<strong>{{.Title}}</strong> <span class="muted">{{.Detail}}</span></span>{{if .Saved}}<span class="muted">På listen</span>{{else}}<form method="post"><input type="hidden" name="action" value="watch_add"><input type="hidden" name="imdb" value="{{.IMDb}}"><input type="hidden" name="q" value="{{$.Query}}"><button class="btn" style="margin-top:0;padding:6px 12px" type="submit" aria-label="Tilføj {{.Title}} til Min liste">Tilføj</button></form>{{end}}</li>{{end}}</ul>{{else}}<p>Ingen titler fundet. Prøv et andet ord.</p>{{end}}{{end}}
{{if .List}}<ul class="w" aria-label="Min liste">{{range .List}}<li><span>{{if .Poster}}<img src="{{.Poster}}" alt="" width="36" height="54" style="border-radius:6px;vertical-align:middle;margin-right:8px">{{end}}<strong>{{.Title}}</strong> <span class="muted">{{.Detail}}</span></span><form method="post"><input type="hidden" name="action" value="watch_remove"><input type="hidden" name="imdb" value="{{.IMDb}}"><button class="btn" style="margin-top:0;padding:6px 12px;background:#2c5a42;color:#e7f2ec" type="submit" aria-label="Fjern {{.Title}} fra Min liste">Fjern</button></form></li>{{end}}</ul>{{else}}<p class="muted">Listen er tom.</p>{{end}}
</section>{{end}}

{{with .History}}<section aria-labelledby="historik"><h2 id="historik">Historik</h2>
{{if .Error}}<p class="bad" role="alert">{{.Error}}</p>
{{else if .Items}}<ul class="w hist" aria-label="Dine seneste afspilninger">{{range .Items}}<li>{{if .Poster}}<img class="poster" src="{{.Poster}}" alt="" width="44" height="66" loading="lazy">{{end}}<div class="body"><strong>{{.Title}}</strong>{{if .Detail}} <span class="muted">{{.Detail}}</span>{{end}}
<div class="muted">Så langt kom du: {{.Progress}} · {{.When}}</div>
{{if $.CanReport}}<details><summary class="muted" style="cursor:pointer">Rapportér problem</summary><form method="post" style="margin-top:6px"><input type="hidden" name="action" value="report"><input type="hidden" name="session" value="{{.ID}}">
<label for="hc-{{.ID}}">Hvad var galt?</label><select id="hc-{{.ID}}" name="category">{{range $.Categories}}<option value="{{.Code}}">{{.Label}}</option>{{end}}</select>
<label for="hm-{{.ID}}">Vil du fortælle mere? (valgfrit)</label><textarea id="hm-{{.ID}}" name="message" maxlength="500" rows="2"></textarea>
<button class="btn" type="submit">Send</button></form></details>{{end}}</div></li>{{end}}</ul>
{{if .More}}<details class="more"><summary class="muted" style="cursor:pointer">Vis flere</summary><ul class="w hist">{{range .More}}<li>{{if .Poster}}<img class="poster" src="{{.Poster}}" alt="" width="44" height="66" loading="lazy">{{end}}<div class="body"><strong>{{.Title}}</strong>{{if .Detail}} <span class="muted">{{.Detail}}</span>{{end}}
<div class="muted">Så langt kom du: {{.Progress}} · {{.When}}</div>
{{if $.CanReport}}<details><summary class="muted" style="cursor:pointer">Rapportér problem</summary><form method="post" style="margin-top:6px"><input type="hidden" name="action" value="report"><input type="hidden" name="session" value="{{.ID}}">
<label for="hc-{{.ID}}">Hvad var galt?</label><select id="hc-{{.ID}}" name="category">{{range $.Categories}}<option value="{{.Code}}">{{.Label}}</option>{{end}}</select>
<label for="hm-{{.ID}}">Vil du fortælle mere? (valgfrit)</label><textarea id="hm-{{.ID}}" name="message" maxlength="500" rows="2"></textarea>
<button class="btn" type="submit">Send</button></form></details>{{end}}</div></li>{{end}}</ul></details>{{end}}
{{else}}<p class="muted">Du har ikke set noget de sidste {{$.HistoryDays}} dage.</p>{{end}}
</section>{{end}}

<section aria-labelledby="watched"><h2 id="watched">Det har du set</h2>
{{if .Watches}}<ul class="w">{{range .Watches}}<li><div style="flex:1"><div style="display:flex;justify-content:space-between;gap:12px"><span><strong>{{.Title}}</strong>{{if .Detail}} <span class="muted">{{.Detail}}</span>{{end}}</span><span class="muted">{{if .Done}}Set{{else}}Påbegyndt{{end}} · {{.When}}</span></div>
{{if $.CanReport}}<details><summary class="muted" style="cursor:pointer">Rapportér et problem</summary><form method="post" style="margin-top:6px"><input type="hidden" name="action" value="report"><input type="hidden" name="session" value="{{.ID}}">
<label for="c-{{.ID}}">Hvad var galt?</label><select id="c-{{.ID}}" name="category">{{range $.Categories}}<option value="{{.Code}}">{{.Label}}</option>{{end}}</select>
<label for="m-{{.ID}}">Vil du fortælle mere? (valgfrit)</label><textarea id="m-{{.ID}}" name="message" maxlength="500" rows="2"></textarea>
<button class="btn" type="submit">Send</button></form></details>{{end}}</div></li>{{end}}</ul>
{{else}}<p>Du har ikke set noget de sidste {{.HistoryDays}} dage.</p>{{end}}
</section>

{{if .Continue}}<section aria-labelledby="continue"><h2 id="continue">Fortsæt hvor du slap</h2>
<ul class="w">{{range .Continue}}<li><div style="flex:1"><strong>{{.Title}}</strong>{{if .Detail}} <span class="muted">{{.Detail}}</span>{{end}}<div class="muted">{{.Progress}}</div></div></li>{{end}}</ul>
</section>{{end}}
{{if .Cases}}<section aria-labelledby="cases"><h2 id="cases">Dine sager</h2><ul class="w">{{range .Cases}}<li><div style="flex:1"><div style="display:flex;justify-content:space-between;gap:12px"><span><strong>{{.Title}}</strong> <span class="muted">{{.Category}}</span></span><span class="muted">{{if .Resolved}}Løst{{else}}Vi kigger på det{{end}} · {{.When}}</span></div>{{if .Reply}}<p>{{.Reply}}</p>{{end}}</div></li>{{end}}</ul></section>{{end}}
</main><script>{{.Script}}</script></html>`))

// portalNow is the clock behind Min side; tests pin it to stay date-independent.
var portalNow = time.Now

// deviceHint explains in plain Danish what the saved screen choice changes.
func deviceHint(device string) string {
	switch device {
	case Device4K:
		return "Vi vælger 4K-versioner først."
	case DeviceHD:
		return "Vi vælger 1080p-versioner der starter hurtigere."
	case DeviceMobile:
		return "Vi vælger mindre HD-versioner der starter hurtigere."
	default:
		return "Vi følger profilens normale rækkefølge."
	}
}

// dolbyVisionHint explains what the saved Dolby Vision choice changes.
func dolbyVisionHint(choice string) string {
	switch choice {
	case DolbyVisionYes:
		return "Dolby Vision-filer vises som alle andre."
	case DolbyVisionNo:
		return "Filer, der kun virker på Dolby Vision-tv, skjules, når der er andre valg."
	default:
		return "Filer, der kun virker på Dolby Vision-tv, får en advarsel."
	}
}

// servePortal answers <base>/<personal token>/min-side for one person.
func servePortal(w http.ResponseWriter, r *http.Request, viewers *viewerStore, tracker *playbackTracker, viewer Viewer, profile *addon, token string) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		// The page posts to itself; refuse posts from any other site.
		if !samePortalOrigin(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	saved, failed := "", ""
	if r.Method == http.MethodPost && profile != nil && !profile.minSide.allow(token) {
		failed = "Du har sendt mange ændringer. Prøv igen om lidt."
	} else if r.Method == http.MethodPost && r.PostFormValue("action") == "report" {
		var status int
		saved, failed, status = portalReport(r, viewers, tracker, viewer, profile)
		if status != 0 {
			http.Error(w, failed, status)
			return
		}
	} else if r.Method == http.MethodPost && r.PostFormValue("action") == "stream_stop" {
		id := strings.TrimSpace(r.PostFormValue("session"))
		found := false
		if tracker != nil && id != "" {
			found, _ = tracker.terminateOwn(viewer, id)
		}
		if !found {
			http.Error(w, "Den afspilning kunne ikke findes.", http.StatusNotFound)
			return
		}
		saved = "Streamen er stoppet."
	} else if r.Method == http.MethodPost && strings.HasPrefix(r.PostFormValue("action"), "watch_") {
		var status int
		saved, failed, status = portalWatchlistChange(r, profile, viewer)
		if status != 0 {
			http.Error(w, failed, status)
			return
		}
	} else if r.Method == http.MethodPost {
		var device, dolbyVision, language *string
		if r.PostForm.Has("device") {
			value := r.PostFormValue("device")
			device = &value
		}
		if r.PostForm.Has("dolby_vision") {
			value := r.PostFormValue("dolby_vision")
			dolbyVision = &value
		}
		if r.PostForm.Has("language") {
			value := r.PostFormValue("language")
			language = &value
		}
		valid := true
		if device != nil && !ValidDevice(*device) {
			valid = false
		}
		if dolbyVision != nil && !ValidDolbyVision(*dolbyVision) {
			valid = false
		}
		if language != nil && !ValidLanguage(*language) {
			valid = false
		}
		if !valid {
			failed = "Det valg findes ikke. Prøv igen."
		} else if updated, err := viewers.update(viewer.Name, nil, dolbyVision, device, nil, nil, nil, language); err != nil {
			failed = "Det kunne ikke gemmes lige nu. Prøv igen om lidt."
		} else {
			viewer, saved = updated, "Gemt. Det gælder fra næste gang, du vælger noget at se."
		}
	}
	base := strings.TrimRight(profile.cfg.PublicBaseURL, "/") + "/" + token
	manifest := base + "/manifest.json"
	view := portalView{
		Name: viewer.Name, Profile: portalProfileNames[viewer.Profile], ManifestURL: manifest, PortalURL: base + "/" + portalSegment,
		StremioURL: template.URL("stremio://" + strings.TrimPrefix(strings.TrimPrefix(manifest, "https://"), "http://")),
		QR:         qrSVG(manifest), Device: viewer.Device, DolbyVision: viewer.DolbyVision, Language: viewer.Language,
		DeviceHint: deviceHint(viewer.Device), DolbyVisionHint: dolbyVisionHint(viewer.DolbyVision), LanguageHint: languageHint(viewer.Language),
		Saved: saved, Error: failed, Devices: portalDevices, DolbyVisionChoices: portalDolbyVision, Languages: portalLanguages, MaxStreams: viewer.MaxConcurrentStreams,
		HistoryDays: portalHistoryDays,
	}
	if viewer.ExpiresAt != nil {
		at := viewer.ExpiresAt.In(copenhagen)
		view.Ends = fmt.Sprintf("%d. %s kl. %02d:%02d", at.Day(), danishMonths[at.Month()-1], at.Hour(), at.Minute())
	}
	if profile.cat() != nil {
		view.CollectionsURL = base + "/collections.json"
	}
	now := portalNow()
	activeStreams := 0
	if tracker != nil {
		view.Week = portalWeekSummary(tracker, viewer, now)
		view.Watches = portalWatches(tracker, viewer, now)
		view.Continue = portalContinueItems(tracker, viewer, now)
		view.History = portalHistoryView(tracker, viewer, now)
		view.Streams = portalStreams(tracker, viewer, now)
		activeStreams = len(view.Streams)
	} else {
		view.History = &portalHistory{Error: "Kunne ikke hente din historik lige nu. Prøv igen om lidt."}
	}
	if viewer.MaxConcurrentStreams > 0 {
		view.StreamUsage = fmt.Sprintf("%d af %d i brug", activeStreams, viewer.MaxConcurrentStreams)
	}
	if profile.watchlist != nil {
		view.CanList = true
		view.Query = strings.TrimSpace(r.FormValue("q"))
		view.List, view.Results = portalWatchlist(r.Context(), profile, viewer, view.Query)
	}
	if viewers.support != nil {
		view.CanReport, view.Categories = true, supportCategories
		view.Cases = portalCases(r.Context(), viewers.support, viewer)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+portalScriptHash+"'; style-src 'unsafe-inline'; img-src 'self' https:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	_ = portalPage.Execute(w, view)
}

// samePortalOrigin accepts a form post only when the browser says it came
// from this page's own host.
func samePortalOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || origin == "null" {
		if ref, err := url.Parse(r.Header.Get("Referer")); err == nil && ref.Host != "" {
			return strings.EqualFold(ref.Host, r.Host)
		}
		// Browsers send Origin on POST; anything without it is no browser form.
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	parsed, err := url.Parse(origin)
	return err == nil && strings.EqualFold(parsed.Host, r.Host)
}

const (
	portalHistoryShown = 5
	portalHistoryMax   = 10
)

// portalHistoryView builds the person's most recent plays, split into the
// first five rows and the rest behind "Vis flere".
func portalHistoryView(tracker *playbackTracker, viewer Viewer, now time.Time) *portalHistory {
	items := portalHistoryItems(tracker, viewer, now)
	history := &portalHistory{Items: items}
	if len(items) > portalHistoryShown {
		history.Items = items[:portalHistoryShown]
		history.More = items[portalHistoryShown:]
	}
	return history
}

// portalHistoryItems lists the person's latest plays, newest first, up to
// ten, with how far they got and the date in plain Danish.
func portalHistoryItems(tracker *playbackTracker, viewer Viewer, now time.Time) []portalHistoryItem {
	if tracker == nil {
		return nil
	}
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	since := now.Add(-portalHistoryDays * 24 * time.Hour)
	items := make([]portalHistoryItem, 0, portalHistoryMax)
	for _, s := range sessions {
		if s.Title == "" || s.LastActivity.Before(since) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		poster := s.Poster
		if poster == "" && s.IMDb != "" {
			poster = "https://images.metahub.space/poster/medium/" + s.IMDb + "/img"
		}
		progress := playbackProgressText(s)
		if progress == "" {
			progress = "0 % set"
		}
		items = append(items, portalHistoryItem{
			ID: portalSessionID(s), Title: s.Title, Detail: playbackDetail(s),
			Poster: poster, Progress: progress, When: danishDay(s.LastActivity, now),
		})
		if len(items) == portalHistoryMax {
			break
		}
	}
	return items
}

// portalStreams lists the person's own active streams with a title fallback,
// a device hint and how long each has been playing.
func portalStreams(tracker *playbackTracker, viewer Viewer, now time.Time) []portalStream {
	if tracker == nil {
		return nil
	}
	live, _ := tracker.snapshotFor(true)
	var streams []portalStream
	for _, s := range live {
		if s.Kind == playbackKindMessage || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = "Ukendt titel"
		}
		device := s.Device
		if device == "" {
			device = "Ukendt enhed"
		}
		started := s.StartedAt
		if started.IsZero() {
			started = s.LastActivity
		}
		elapsed := max(now.Sub(started), time.Duration(0))
		streams = append(streams, portalStream{
			ID: s.ID, Title: title, Device: device,
			Playing: "I gang i " + danishDuration(int64(elapsed.Seconds())),
		})
	}
	return streams
}

// portalWatches lists the person's own playback of the last days, newest
// first, one line per title or episode.
func portalWatches(tracker *playbackTracker, viewer Viewer, now time.Time) []portalWatch {
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	since := now.Add(-portalHistoryDays * 24 * time.Hour)
	seen := map[string]bool{}
	var watches []portalWatch
	for _, s := range sessions {
		if s.Title == "" || s.LastActivity.Before(since) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d|%d", s.IMDb, s.Title, s.Season, s.Episode)
		if seen[key] {
			continue
		}
		seen[key] = true
		watch := portalWatch{ID: portalSessionID(s), Title: s.Title, When: danishDay(s.LastActivity, now)}
		watch.Detail = playbackDetail(s)
		watch.Done = playbackFinished(s)
		watches = append(watches, watch)
		if len(watches) == 40 {
			break
		}
	}
	return watches
}

// portalWeekSummary is the person's own watch time and three most watched
// titles in the current week, which starts Monday morning Danish time.
func portalWeekSummary(tracker *playbackTracker, viewer Viewer, now time.Time) *portalWeek {
	start := weekStart(now)
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	var watched float64
	type titleCount struct {
		Title string
		Plays int
	}
	counts := map[string]*titleCount{}
	for _, s := range sessions {
		at := s.StartedAt
		if at.IsZero() {
			at = s.LastActivity
		}
		if at.Before(start) || at.After(now) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		if s.State == "failed" || s.FailureCode != "" {
			continue
		}
		watched += playbackWatchedSeconds(s.DurationSeconds, s.PositionBytes, s.SizeBytes)
		title := strings.TrimSpace(s.Title)
		if title == "" {
			continue
		}
		key := strings.ToLower(title) + "\x00" + s.Kind
		entry, ok := counts[key]
		if !ok {
			entry = &titleCount{Title: title}
			counts[key] = entry
		}
		entry.Plays++
	}
	titles := make([]*titleCount, 0, len(counts))
	for _, entry := range counts {
		titles = append(titles, entry)
	}
	sort.Slice(titles, func(i, j int) bool {
		if titles[i].Plays != titles[j].Plays {
			return titles[i].Plays > titles[j].Plays
		}
		return strings.ToLower(titles[i].Title) < strings.ToLower(titles[j].Title)
	})
	if len(titles) > 3 {
		titles = titles[:3]
	}
	week := &portalWeek{Watched: danishWeekDuration(watched)}
	for _, entry := range titles {
		count := fmt.Sprintf("%d gange", entry.Plays)
		if entry.Plays == 1 {
			count = "1 gang"
		}
		week.Titles = append(week.Titles, portalWeekTitle{Title: entry.Title, Count: count})
	}
	return week
}

// weekStart is Monday 00:00 in the Danish calendar week that contains now.
func weekStart(now time.Time) time.Time {
	at := now.In(copenhagen)
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, copenhagen)
	offset := (int(at.Weekday()) + 6) % 7
	return day.AddDate(0, 0, -offset)
}

// playbackWatchedSeconds estimates watch time from how far through the file
// the player got, the same way the owner overview does.
func playbackWatchedSeconds(durationSeconds float64, positionBytes, sizeBytes int64) float64 {
	if durationSeconds <= 0 || positionBytes <= 0 {
		return 0
	}
	if sizeBytes <= 0 {
		return durationSeconds
	}
	if positionBytes > sizeBytes {
		positionBytes = sizeBytes
	}
	return durationSeconds * float64(positionBytes) / float64(sizeBytes)
}

func danishWeekDuration(seconds float64) string {
	if seconds <= 0 {
		return "0 min"
	}
	return danishDuration(int64(math.Round(seconds)))
}

func playbackFinished(s PlaybackSession) bool {
	return s.SizeBytes > 0 && s.PositionBytes*10 >= s.SizeBytes*9
}

func playbackDetail(s PlaybackSession) string {
	if s.Season > 0 || s.Episode > 0 {
		return fmt.Sprintf("sæson %d, afsnit %d", s.Season, s.Episode)
	}
	if s.Year > 0 {
		return fmt.Sprintf("(%d)", s.Year)
	}
	return ""
}

// portalContinueItems lists titles the person started in the last days but
// did not finish, newest first, with how far they got.
func portalContinueItems(tracker *playbackTracker, viewer Viewer, now time.Time) []portalContinue {
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	since := now.Add(-portalHistoryDays * 24 * time.Hour)
	seen := map[string]bool{}
	var items []portalContinue
	for _, s := range sessions {
		if s.Title == "" || s.LastActivity.Before(since) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d|%d", s.IMDb, s.Title, s.Season, s.Episode)
		if seen[key] {
			continue
		}
		seen[key] = true
		if playbackFinished(s) || s.PositionBytes <= 0 {
			continue
		}
		progress := playbackProgressText(s)
		if progress == "" {
			continue
		}
		items = append(items, portalContinue{Title: s.Title, Detail: playbackDetail(s), Progress: progress})
		if len(items) == 10 {
			break
		}
	}
	return items
}

func playbackProgressText(s PlaybackSession) string {
	if s.SizeBytes <= 0 || s.PositionBytes <= 0 {
		return ""
	}
	if s.DurationSeconds > 0 {
		total := int64(s.DurationSeconds)
		if total < 60 {
			return "under 1 min"
		}
		watched := total * s.PositionBytes / s.SizeBytes
		if watched < 60 {
			return "lige startet af " + danishDuration(total)
		}
		return danishDuration(watched) + " af " + danishDuration(total)
	}
	percent := s.PositionBytes * 100 / s.SizeBytes
	if percent > 100 {
		percent = 100
	}
	return fmt.Sprintf("%d %% set", percent)
}

func danishDuration(seconds int64) string {
	if seconds < 60 {
		return "under 1 min"
	}
	minutes := seconds / 60
	hours := minutes / 60
	rem := minutes % 60
	if hours == 0 {
		return fmt.Sprintf("%d min", minutes)
	}
	if rem == 0 {
		return fmt.Sprintf("%d t", hours)
	}
	return fmt.Sprintf("%d t %d min", hours, rem)
}

var danishMonths = []string{"jan.", "feb.", "mar.", "apr.", "maj", "jun.", "jul.", "aug.", "sep.", "okt.", "nov.", "dec."}

func danishDay(at, now time.Time) string {
	at, now = at.In(copenhagen), now.In(copenhagen)
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	switch day(at) {
	case day(now):
		return "i dag"
	case day(now.AddDate(0, 0, -1)):
		return "i går"
	}
	_, month, date := at.Date()
	return fmt.Sprintf("%d. %s", date, danishMonths[month-1])
}

// qrSVG draws text as a QR code without scripts or images from elsewhere.
func qrSVG(text string) template.HTML {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	var path strings.Builder
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	// Only digits and path letters are written into the markup.
	return template.HTML(fmt.Sprintf(`<svg role="img" aria-label="QR-kode med din adresse" viewBox="-2 -2 %d %d" xmlns="http://www.w3.org/2000/svg" shape-rendering="crispEdges"><path fill="#000" d="%s"/></svg>`, code.Size+4, code.Size+4, path.String()))
}

// portalSessionID names one of the person's own playbacks in a report form.
func portalSessionID(s PlaybackSession) string {
	if s.RecordID != "" {
		return s.RecordID
	}
	return s.ID
}

// portalReport files a report about one of the person's own playbacks. The
// details come from the server's record; the form only says which one.
func portalReport(r *http.Request, viewers *viewerStore, tracker *playbackTracker, viewer Viewer, profile *addon) (saved, failed string, status int) {
	if viewers.support == nil || tracker == nil {
		return "", "Det kan ikke lade sig gøre lige nu.", 0
	}
	category, message, id := r.PostFormValue("category"), strings.TrimSpace(r.PostFormValue("message")), r.PostFormValue("session")
	if supportCategoryLabel(category) == "" || len([]rune(message)) > 500 || id == "" {
		return "", "Vælg hvad der var galt, og prøv igen.", 0
	}
	live, history := tracker.snapshot()
	for _, s := range append(live, history...) {
		if portalSessionID(s) != id || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		report := SupportReport{
			ViewerID: viewer.ID, Viewer: viewer.Name, Profile: addonProfile(viewer.Profile), SessionID: id,
			Title: s.Title, IMDb: s.IMDb, Kind: s.Kind, Season: s.Season, Episode: s.Episode,
			Category: category, Message: message, Telemetry: sessionTelemetry(s),
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		ticketID, err := viewers.support.Report(ctx, report)
		switch {
		case errors.Is(err, ErrSupportLimit):
			return "", "Du har sendt mange beskeder i dag. Prøv igen i morgen.", 0
		case err != nil:
			return "", "Beskeden kunne ikke sendes lige nu. Prøv igen om lidt.", 0
		}
		if viewers.healSupport != nil {
			// Measuring a release can take a minute; the person gets their
			// confirmation now and the automatic result on Min side.
			working := report
			go viewers.healSupport(context.Background(), working, ticketID, profile)
		}
		return "Tak! Vi har fået din besked om " + s.Title + ".", "", 0
	}
	return "", "Den afspilning kunne ikke findes.", http.StatusNotFound
}

func portalCases(ctx context.Context, support SupportBackend, viewer Viewer) []portalCase {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	statuses, err := support.ForViewer(ctx, viewer.ID, viewer.Name, addonProfile(viewer.Profile))
	if err != nil {
		return nil
	}
	now := time.Now()
	cases := make([]portalCase, 0, len(statuses))
	for _, status := range statuses {
		title := status.Title
		if status.Season > 0 || status.Episode > 0 {
			title += fmt.Sprintf(" S%dE%d", status.Season, status.Episode)
		}
		cases = append(cases, portalCase{Title: title, Category: supportCategoryLabel(status.Category), When: danishDay(status.CreatedAt, now), Reply: status.Reply, Resolved: status.Status == "resolved"})
	}
	return cases
}

func titleDetail(kind, year string) string {
	label := "film"
	if kind == "series" {
		label = "serie"
	}
	if year != "" {
		return label + " · " + year
	}
	return label
}

// portalWatchlist returns the person's list and, for a search, matching
// titles from their own profile's catalogs.
func portalWatchlist(ctx context.Context, profile *addon, viewer Viewer, query string) (list, results []portalTitle) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	items, _ := profile.watchlist.List(ctx, viewer.ID)
	hidden := profile.teenOnlyTitles(viewer)
	saved := map[string]bool{}
	for _, item := range items {
		if hidden[item.IMDb] || !profile.kidsAllowed(target{IMDb: item.IMDb, Kind: item.Kind}) {
			continue
		}
		saved[item.IMDb] = true
		year := ""
		if item.Year > 0 {
			year = fmt.Sprint(item.Year)
		}
		list = append(list, portalTitle{IMDb: item.IMDb, Title: item.Title, Detail: titleDetail(item.Kind, year), Poster: item.Poster, Saved: true})
	}
	if query != "" {
		for _, item := range profile.searchProfileTitles(query, profile.teenOnlyTitles(viewer), 12) {
			results = append(results, portalTitle{IMDb: item.ID, Title: item.Name, Detail: titleDetail(item.Type, item.ReleaseInfo), Poster: item.Poster, Saved: saved[item.ID]})
		}
	}
	return list, results
}

// portalWatchlistChange adds or removes a title. Only titles in the person's
// own profile's catalogs can be added, and a title that is not on the
// person's own list is not found (404), so another person's list is never
// touched and its absence is reported plainly.
func portalWatchlistChange(r *http.Request, profile *addon, viewer Viewer) (saved, failed string, status int) {
	if profile.watchlist == nil || viewer.ID == "" {
		return "", "Det kan ikke lade sig gøre lige nu.", 0
	}
	imdb := r.PostFormValue("imdb")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.PostFormValue("action") == "watch_remove" {
		items, err := profile.watchlist.List(ctx, viewer.ID)
		if err != nil {
			return "", "Det kunne ikke gemmes lige nu. Prøv igen om lidt.", 0
		}
		onList := false
		for _, item := range items {
			if item.IMDb == imdb {
				onList = true
				break
			}
		}
		if !onList {
			return "", "Titlen står ikke på din liste.", http.StatusNotFound
		}
		if err := profile.watchlist.Remove(ctx, viewer.ID, imdb); err != nil {
			return "", "Det kunne ikke gemmes lige nu. Prøv igen om lidt.", 0
		}
		return "Fjernet fra Min liste.", "", 0
	}
	item, ok := profile.snapshotTitle(imdb)
	if !ok || profile.teenOnlyTitles(viewer)[imdb] || !profile.kidsAllowed(target{Kind: item.Type, IMDb: item.ID}) {
		return "", "Den titel kan ikke gemmes her.", 0
	}
	year, _ := strconv.Atoi(strings.TrimSpace(item.ReleaseInfo))
	switch err := profile.watchlist.Add(ctx, viewer.ID, WatchItem{IMDb: item.ID, Kind: item.Type, Title: item.Name, Poster: item.Poster, Year: year}); {
	case errors.Is(err, ErrWatchlistFull):
		return "", "Listen er fuld. Fjern noget først.", 0
	case err != nil:
		return "", "Det kunne ikke gemmes lige nu. Prøv igen om lidt.", 0
	}
	return item.Name + " er gemt på Min liste.", "", 0
}
