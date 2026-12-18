package stremio

import (
	"html/template"
)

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
