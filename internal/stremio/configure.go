package stremio

import (
	"html/template"
	"net/http"
	"strings"
)

var setupPage = template.Must(template.New("setup").Parse(`<!doctype html>
<html lang="da"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Name}} · Installation</title><style>
body{margin:0;background:#11131b;color:#eef0f8;font:16px/1.6 system-ui,sans-serif}main{max-width:760px;margin:5vh auto;padding:28px}h1{line-height:1.2}h2{font-size:1.15rem;margin-top:28px}p{color:#bdc4d8}.tag{color:#b4bcff;font-weight:600}section{background:#1b1e2a;border:1px solid #303548;border-radius:16px;padding:24px;margin:20px 0}input{box-sizing:border-box;width:100%;padding:12px;border:1px solid #464d69;border-radius:8px;background:#10121a;color:#fff;font:14px monospace}a{color:#c2c8ff}small{color:#a4acc2}
</style><main><div class="tag">{{.Profile}}-profil · v{{.Version}}</div><h1>{{.Name}}</h1>
<p>{{.Description}}</p><section><h2>Installér i AIOManager eller Nuvio</h2>
<p>Vælg {{.Profile}}-kontoen, åbn dens tilføjelsesinstallation, og indsæt denne adresse.</p>
<input aria-label="Adresse til tilføjelsen" readonly value="{{.ManifestURL}}"><p><a href="{{.StremioURL}}">Installér i Stremio</a> · <a href="{{.ManifestURL}}">Se adressen</a></p>
<small>Hold dette private link sammen med den rigtige profil.</small>
{{if .NoTeenURL}}<h2>Uden Unge</h2><p>For de mindste: samme addon uden afdelingen "Unge" (film og serier for 10–14 år). Installer denne adresse i stedet på profilen.</p>
<input aria-label="Manifest URL uden Unge" readonly value="{{.NoTeenURL}}">{{end}}</section>
{{if .HasCollections}}<section><h2>Samlinger</h2><p>Importér denne adresse i Nuvio under Samlinger. AIOManager viser de importerede samlinger efter synkronisering.</p>
<input aria-label="Adresse til samlinger" readonly value="{{.CollectionsURL}}"><p><a href="{{.DownloadURL}}">Hent samlingsfil</a></p></section>{{end}}
<p><a href="{{.SourcesURL}}">Kildeoversigt og udbyderstatus</a></p><p>{{.Footer}}</p></main></html>`))

func (a *addon) configure(w http.ResponseWriter, _ *http.Request) {
	profile, name, collection := "Hoved", "Media Manager", "Biblioteker"
	description := "Dine kataloger, biblioteksstreams og Usenet-udgivelser. Film- og serieoplysninger er inkluderet."
	footer := "Hver profil har sit eget private link og sin egen historik. Opdatér tilføjelsen i AIOManager efter en opdatering for at hente nye oplysninger."
	if a.cfg.KidsMode {
		profile, name, collection = "Børn", "Media Manager Børn", "Børn"
		description = "Film og serier fra de godkendte børnekataloger med egne oplysninger og egen afspilningshistorik."
		footer = "Brug denne tilføjelse på Børn-kontoen med dens egne tilføjelser. Hold Hoved og Børn ude af fælles spejling af tilføjelser."
	}
	manifestURL := a.baseURL() + "/manifest.json"
	noTeenURL := ""
	if a.cfg.KidsMode && a.hasTeen() {
		noTeenURL = a.baseURL() + "/" + noTeenSegment + "/manifest.json"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	_ = setupPage.Execute(w, struct {
		Profile, Name, Version, Description, ManifestURL                string
		StremioURL                                                      template.URL
		CollectionName, CollectionsURL, DownloadURL, Footer, SourcesURL string
		HasCollections                                                  bool
		NoTeenURL                                                       string
	}{profile, name, addonVersion, description, manifestURL,
		template.URL("stremio://" + strings.TrimPrefix(strings.TrimPrefix(manifestURL, "https://"), "http://")),
		collection, a.baseURL() + "/collections.json", a.baseURL() + "/nuvio-collections.json", footer, a.baseURL() + "/sources",
		a.cat() != nil, noTeenURL})
}
