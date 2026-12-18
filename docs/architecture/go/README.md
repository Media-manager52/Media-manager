# Find den rigtige Go-fil

Søg på et emne i tabellen og åbn pakken. Hver fil har en kort beskrivelse, et direkte link til koden og et eksempel på et navn, du kan søge efter i editoren. Test ligger nederst på hver side. En tankestreg betyder, at filen kun indeholder pakkedokumentation.

## Tre typiske ændringer

| Opgave | Start i | Følg op i | Første kontrol |
| --- | --- | --- | --- |
| Hvornår vises en stream som aktiv? | [Reglen for aktivitet og bitrate](stremio-internal-playback.md) | [Samling af sessioner](../../../internal/stremio/playback_live.go) | `scripts/dev/check-area.sh playback` |
| Hvordan matcher et navn en film? | [Titelregler](catalog.md) | [Medieopslag](postgres-mediastore.md) og [HTTP-svar](../../../internal/httpapi/media_title_match.go) | `scripts/dev/check-area.sh library` |
| Hvornår kan et job tages af en ny worker? | [Reservation af job](postgres-outboxstore.md) | [Udførelse](platform.md) og [integrationstest](postgres.md) | `scripts/dev/check-area.sh core` |

## Sådan holder vi ændringer lokale

Media Manager er én applikation med afgrænsede pakker. En fil samler en beslutning eller operation med de private hjælpefunktioner, der forklarer den. En pakke har sin egen grænse for afhængigheder. To filer i samme Go-pakke kan stadig tilgå hinandens interne funktioner og bliver kompileret sammen.

1. Find den eksisterende beslutning og den test, der beskriver den. Justér reglen dér. Eksempelvis ejer [playback](stremio-internal-playback.md) synlighed og bitrate, mens [Stremio](stremio.md) ejer låse, sessioner og overførsel.
2. Hold HTTP-format i [API-laget](httpapi.md), eksterne protokoller i deres respektive adaptere og koordinering i tjenesten. Giv det kaldende led en lille grænseflade, når det kun behøver få operationer. Saml afhængigheder ved [opstart](cmd-media-manager.md).
3. Ved nye SQL-kald skal du først finde ejeren i [databasekortet](../database.md). Selvstændige områder har hver sin pakke under `internal/postgres`. De deler puljen via [stores.go](../../../internal/postgres/stores.go). De må kun importere [dbcore](postgres-dbcore.md) fra dette lag. Bevar forløb, som skal lykkes eller rulles tilbage samlet, i samme transaktion. Se [lagring af et søgeresultat](../../../internal/postgres/search_persist.go).
4. Indfør en ny pakke når et ansvar har egne regler, en klar indgang og kan testes uafhængigt. Hold relateret kode samlet. [Arkitekturtesten](architecture.md) sætter et loft på 500 linjer for produktionsfiler. Brug [områderne](../areas.md) til lokale tjek og [udviklerguiden](../../onboarding/udvikling-da.md) til den fulde kontrol. Integrationstest kræver en isoleret testdatabase.

## Vedligeholdelse

Ret beskrivelsen sammen med koden. Ved en ny fil tilføjer du en tabelrække som de øvrige på pakkens side. Sidste kolonne skal indeholde en funktion, metode, type, variabel eller konstant defineret i filen. Ved en ny pakke tilføjer du en side og et link nedenfor. Udelad `internal/` i sidenavnet og erstat skråstreger med bindestreger. Flyt eller fjern rækken når en fil flytter eller forsvinder. Opdatér også [områdekortet](../../../scripts/dev/areas.conf) for nye filer direkte under `internal/postgres`.

Kør fra projektroden. Første kommando tjekker alle filhenvisninger og symboler. Anden kommando gemmer en lokal søgbar udgave med navn og linjenummer for alle navngivne deklarationer på pakkeniveau og metoder. Den eksporterede fil er et øjebliksbillede. Genopbyg den efter ændringer.

```sh
go test ./internal/architecture -run '^TestGoGuide$' -count=1
MM_GO_GUIDE_HTML="$PWD/../Media-Manager-Go.html" go test ./internal/architecture -run '^TestGoGuide$' -count=1
```

Kontrollen kan opdage en manglende fil eller indgang. Ved gennemgang skal en udvikler stadig vurdere, om teksten beskriver det aktuelle ansvar. Læs [lagreglerne](../boundaries.md) og [garantierne](../../invariants.md) før ændringer på tværs af pakker.

## Pakker

| Pakke | Ansvar |
| --- | --- |
| [cmd/media-manager](cmd-media-manager.md) | Start, konfiguration og kobling mellem tjenester |
| [internal/acquisition](acquisition.md) | Søgning, valg, hentning og afstemning |
| [internal/adapters/altmount](adapters-altmount.md) | AltMounts import, montering og streams |
| [internal/adapters/cosmos](adapters-cosmos.md) | Cosmos-containere og monteringer |
| [internal/adapters/mdblist](adapters-mdblist.md) | Lister fra MDBList |
| [internal/adapters/metadataproviders](adapters-metadataproviders.md) | Eksterne kilder til metadata |
| [internal/adapters/newznab](adapters-newznab.md) | Newznab-søgning, NFO og NZB |
| [internal/adapters/oldboys](adapters-oldboys.md) | OldBoys-kataloget |
| [internal/adapters/plex](adapters-plex.md) | Plex Media Server og biblioteker |
| [internal/adapters/plextv](adapters-plextv.md) | Plex-kontotjenesten |
| [internal/adapters/seerr](adapters-seerr.md) | Seerr-ønsker og webhooks |
| [internal/adoption](adoption.md) | Kortlægning af eksisterende filer |
| [internal/adoptionexec](adoptionexec.md) | Planer, udførelse og tilbagerulning af lokal import |
| [internal/altmountswitch](altmountswitch.md) | Skift af AltMount |
| [internal/architecture](architecture.md) | Kontrol af kodegrænser og dokumentation |
| [internal/backups](backups.md) | Sikkerhedskopiering og eksternt lager |
| [internal/catalog](catalog.md) | Medieidentitet, metadata og titelmatch |
| [internal/commissioning](commissioning.md) | Klargøring af indeksudbydere |
| [internal/httpapi](httpapi.md) | HTTP-ruter, adgangskrav og API-svar |
| [internal/importlists](importlists.md) | Fortolkning af importlister |
| [internal/indexers](indexers.md) | Udbydernes søgemuligheder, køer og kvoter |
| [internal/intake](intake.md) | Modtagelse af ønsker fra lister og Seerr |
| [internal/integrationsecrets](integrationsecrets.md) | Beskyttelse af integrationsnøgler |
| [internal/languages](languages.md) | Sprogkoder |
| [internal/library](library.md) | Filnavne, stier og filhandlinger |
| [internal/mcpserver](mcpserver.md) | Agentværktøjer via ejerens API |
| [internal/mediainfo](mediainfo.md) | Undersøgelse af mediefiler og spor |
| [internal/metadata](metadata.md) | Samling af metadata fra flere kilder |
| [internal/notices](notices.md) | Driftsbeskeder og advarsler |
| [internal/notifications](notifications.md) | Levering af notifikationer |
| [internal/oldboyscredentials](oldboyscredentials.md) | Adgang til OldBoys |
| [internal/ops](ops.md) | Værtsmålinger og logbuffer |
| [internal/ownerdigest](ownerdigest.md) | Ejerens overblik |
| [internal/packs](packs.md) | Episoder og sæsoner i pakkeudgivelser |
| [internal/platform](platform.md) | Afvikling af baggrundsjob |
| [internal/plexaccess](plexaccess.md) | Plex-adgang til værtsmapper |
| [internal/plexlogin](plexlogin.md) | Login via Plex |
| [internal/postgres](postgres.md) | Fælles lager, transaktioner på tværs af områder og læsevisninger |
| [internal/postgres/accountstore](postgres-accountstore.md) | Seerkonti og tokens |
| [internal/postgres/auditstore](postgres-auditstore.md) | Revisionsspor for ændringer i integrationer |
| [internal/postgres/backupstore](postgres-backupstore.md) | Backuphistorik og planlagte kopier |
| [internal/postgres/commissioningstore](postgres-commissioningstore.md) | Klargøring, legitimationsoplysninger og kvoter |
| [internal/postgres/dbcore](postgres-dbcore.md) | Fælles databasetyper og fejl |
| [internal/postgres/errorlogstore](postgres-errorlogstore.md) | Fejllog |
| [internal/postgres/groupstore](postgres-groupstore.md) | Historik for danske udgivergrupper |
| [internal/postgres/importliststore](postgres-importliststore.md) | Importlister og synkronisering |
| [internal/postgres/measurementstore](postgres-measurementstore.md) | Målinger af streams |
| [internal/postgres/mediastore](postgres-mediastore.md) | Medieopslag, søgning og relationer |
| [internal/postgres/migrations](postgres-migrations.md) | Skemaversioner og migrationer |
| [internal/postgres/noticestore](postgres-noticestore.md) | Grundlag for ejerbeskeder |
| [internal/postgres/notificationstore](postgres-notificationstore.md) | Notifikationsmål og hændelser |
| [internal/postgres/outboxstore](postgres-outboxstore.md) | Hændelseskø, reservationer og oprydning |
| [internal/postgres/runtimestore](postgres-runtimestore.md) | Indstillinger under drift |
| [internal/postgres/servarrstore](postgres-servarrstore.md) | Læsning i Servarr-format |
| [internal/postgres/streamingstore](postgres-streamingstore.md) | Afspilning, statistik og seerfunktioner |
| [internal/prowlarrbackup](prowlarrbackup.md) | Læsning af Prowlarr-backup |
| [internal/publication](publication.md) | Publicering i bibliotek og Plex |
| [internal/quicksetup](quicksetup.md) | Anbefalet opsætning |
| [internal/recycle](recycle.md) | Papirkurv og gendannelse |
| [internal/relay](relay.md) | Videresendelse af streamingtrafik |
| [internal/releases](releases.md) | Regler for klassifikation og rangering af udgivelser |
| [internal/servarr](servarr.md) | Kompatibilitet med Servarr |
| [internal/settings](settings.md) | Baggrundskøernes indstillinger |
| [internal/stremio](stremio.md) | Tilføjelse, katalog, streams, portal og seere |
| [internal/stremio/internal/playback](stremio-internal-playback.md) | Rene regler for aktivitet og bitrate |
| [internal/subtitles](subtitles.md) | Sprogkrav og kontrol af undertekster |
| [internal/webui](webui.md) | Levering af den byggede webapp |
| [internal/workflows](workflows.md) | Tilstande og afgrænsning af arbejdsgange |
