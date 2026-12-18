# Media Manager · Fra brugerønske til verificeret ændring

Find en bestemt funktion eller test via [filguiden til Go](../architecture/go/README.md).

Denne guide følger en titel gennem systemet. Den viser, hvor en beslutning træffes, hvad der beviser den, og hvordan man ændrer den sikkert. Brug [områdekortet](../architecture/areas.md) til at finde en bestemt skærm og [ordlisten](../reference/glossary.md) ved ukendte begreber.

## 1. Find den rigtige version

Start med [projektets regler](../../AGENTS.md). Kør disse læsekommandoer i den mappe, hvor ændringen skal laves.

```sh
git rev-parse --show-toplevel
git status --short --branch
git log -1 --format='%h %cs %s'
```

Sammenlign med commit og skemaversion fra `GET /api/v1/system/info` via den [skrivebeskyttede adgang](../operations/ai-agents.md). Hvis versionerne er forskellige, skal en forklaring på driftsadfærd bygge på den kørende version. Brug den lokale gren til at beskrive det planlagte arbejde. Beskyt ufærdige lokale ændringer.

| Spørgsmål | Start her | Kontrollér bagefter |
| --- | --- | --- |
| Hvad skal systemet garantere? | [S01–S24](../invariants.md) | Den navngivne test og dens forudsætninger |
| Hvad kan denne version gøre? | Koden og [databasens migrationer](../architecture/database.md) | Den byggede versions commit |
| Hvad skete der med en titel? | Arbejde, Fejllog og API | Samme workflow, revision, udgivelse og tidspunkt |
| Hvorfor valgte vi det? | [Ændringslog](../../CHANGELOG.md), Git og tidligere beslutninger | Senere ændringer, der kan have ændret præmissen |

En tidligere samtale er et spor. Den giver aldrig tilladelse til at slette, hente igen eller ændre produktion.

## 2. Arkitektur og ansvar

```mermaid
flowchart TD
  Owner[Ejer] --> Edge[Cosmos]
  Edge --> UI[React og webserver]
  Edge --> API[Go HTTP API]
  Seerr[Seerr] --> Intake[Webhook og intake]
  Intake --> DB[(PostgreSQL)]
  API --> DB
  DB -->|outbox og lease| Worker[Baggrundsarbejde i Go]
  Worker -->|søgning| Index[Newznab]
  Worker -->|valgt NZB| Alt[AltMount]
  Alt -->|skrivebeskyttet output| Verify[Filkontrol og undertekster]
  Verify --> Links[Administrerede symlinks]
  Links --> Plex[Plex]
  Plex -->|præcis sti og identitet| Confirm[Bekræftelse]
  Confirm --> DB
  Worker -->|bekræftet tilgængelighed| Seerr
```

**Brugerflade.** Browseren kalder API'et gennem samme offentlige indgang som websiden. Cosmos håndterer ejeradgang. Ejerens token hører aldrig hjemme i JavaScript. Følg en skærm fra `web/src/pages/` gennem `web/src/api/client.ts` til [rutetabellen](../../internal/httpapi/api_catalog.go). Oversæt stabile fejlkoder i `web/src/i18n.ts`.

**Domæne.** Regler for titler, sprog, pakker og workflow ligger i selvstændige Go-pakker. En regel skal kunne testes uden database. Tjenesterne i `internal/acquisition` og `internal/publication` koordinerer arbejdet. Adaptere ejer kald til eksterne systemer. [Laggrænserne](../architecture/boundaries.md) håndhæves af `internal/architecture`.

**Tilstand.** PostgreSQL gemmer både den nye tilstand og den hændelse, der skal udløse næste handling, i samme transaktion. En worker låner en hændelse i et afgrænset tidsrum. Ved afbrydelse kan den blive behandlet igen. Kontrollér derfor revision og valgt udgivelse før en ekstern effekt, og sørg for at en gentagelse ikke opretter et ekstra job.

**Afspilning.** Stremio og Nuvio bruger [tilføjelsen](../../deploy/stremio/README.md). Følg `internal/stremio` og `cmd/media-manager/stremio*.go`. Den valgfrie `stream-relay` kan vente på tilføjelsen under genstart. En afspilning beviser ikke, at en titel er importeret og bekræftet i Plex.

**Baggrundsarbejde.** `BACKGROUND_TASKS=off` pauser bl.a. anskaffelse, Plex, lister og AltMount-kontrol. Den indbyggede backup, notifikationer og oprydning styres separat via `CORE_BACKGROUND_TASKS`. Begge grupper er normalt aktive. Se [køens prioritering](../architecture/overview.md#3-the-durable-outbox-the-heart-of-the-system).

## 3. Følg én titel gennem systemet

En serie kan have flere samtidige forløb. En hel sæson har fx omfanget `season:01`, mens et enkelt afsnit har `season:01:episode:02`. Sammenlign altid samme omfang. Et sæsonjob skal fortsat repræsentere hele den forventede sæson.

| Trin | Hvad skal være sandt? | Hvor findes beviset? |
| --- | --- | --- |
| Ønske | Identiteten og det ønskede omfang er entydige | Seerr eller manuel anmodning, mediets workflows |
| Søgning | Kilden er godkendt, og kaldet overholder pauser og budget | Søgehistorik og Newznab-adapter |
| Valg | Kandidaten er tilladt af reglerne før rangering | Kandidater, udelukkelser og valgt udgivelse |
| Hentning | Den valgte NZB kunne hentes og sendes til det rigtige job | Hentningens resultat og AltMount-jobbets identitet |
| Verifikation | Det faktiske output opfylder krav til medie, sprog og undertekster | Filinspektion og den aktive profil |
| Publicering | Linket peger på det verificerede output | Bibliotekets registrerede sti og mål |
| Bekræftelse | Plex har samme identitet på præcis den forventede sti | Plex-bekræftelsen før gammel version fjernes eller Seerr opdateres |

Læs [hele livscyklussen](../architecture/workflows.md) og [sikkerhedsreglerne](../architecture/acquisition-safety.md) ved ændringer af rækkefølgen. AltMount-output er skrivebeskyttet. En mislykket erstatning skal bevare en fungerende version og gøre fejlen synlig.

## 4. Fejlsøg en blokeret udgivelse

Begynd med spørgsmålet “Hvor langt nåede forsøget?” En gammel blokering, et afvist download og en fil uden de krævede undertekster kan se ens ud på skærmen.

1. Find det rigtige workflow via `GET /api/v1/media/{id}/workflows`. Notér omfang, revision og tidspunkt.
2. Sammenhold `GET /api/v1/workflows/{id}/searches` med `GET /api/v1/workflows/{id}/candidates`. Skeln mellem fundet, udelukket, valgt og faktisk forsøgt.
3. Kontrollér `GET /api/v1/blocklist` for kilde, udgivelsesidentitet, oprettelse og udløb. Et match på titlen alene er utilstrækkeligt.
4. Sammenlign med den version, der kørte på fejltidspunktet. Brug kun læseoperationer under undersøgelsen.

| Observation | Tolkning og næste kontrol |
| --- | --- |
| HTTP 403 under hentning af NZB | Start ved den berørte kilde og adgang til hentningen. Find bevis for en indsendelse, før fejlen tilskrives AltMount. |
| Ældre afvisning af RAR eller 7-Zip | Se [pakkereglen](../../internal/releases/package.go). Disse formater kan gå videre til AltMount, hvor beskadigede eller komprimerede arkiver stadig kan fejle. |
| Manglende danske undertekster | Kontrollér den gældende profil og filernes faktiske indhold. Udgivelsens navn er utilstrækkeligt. |
| Plex viser en anden sti | Undersøg link, bibliotek og identitet. Bevar den eksisterende version indtil den nye er bekræftet. |

Giv ejeren en konklusion, det stærkeste bevis og det eventuelle åbne spørgsmål. En ny søgning, ophævelse af en blokering eller genindsendelse er en separat handling.

## 5. Udvikling med et konkret eksempel

Antag at et almindeligt ZIP-arkiv fejlagtigt slipper gennem samme regel som et RAR-sæt. Reproducér først med en lille lokal test i [package_test.go](../../internal/releases/package_test.go). Kontrollér både den fejlede variant og nabotilfældene. Et RAR-sæt med en lille prøvevideo skal stadig behandles som et arkiv. En ukendt filtype må ikke blive til et sikkert fund uden bevis.

```sh
go test -count=1 ./internal/releases -run '^TestClassifyPackageFiles$'
go test -count=1 ./internal/architecture
scripts/dev/test-area.sh search
```

Områdetesten kan starte en midlertidig PostgreSQL i Docker. Hvis `MEDIA_MANAGER_TEST_DATABASE_URL` er sat, skal den pege på en dedikeret testdatabase. Brug aldrig produktionsdatabasen. Gå fra den lille funktion til den samlede arbejdsgang, og udvid kun de lag, som ændringen kræver.

| Ændring | Mindste relevante kontrol |
| --- | --- |
| Baggrundsarbejde | Kontrollér ansvarlig worker i [background.go](../../cmd/media-manager/background.go), gentagelser, afbrudt arbejde og gammel revision. Kør områdetesten for `core`. |
| Ny API-rute | Angiv adgang og effekt i rutetabellen. Test afvist adgang og positivt svar. Opdatér OpenAPI efter [udviklingsguiden](development.md). |
| Database | Læs [databasereferencen](../architecture/database.md). Test både ny installation og opgradering på isolerede data. |
| Dansk brugerflade | Test normal visning, tom liste, fejl, lang tekst og smal mobil. Brug de simulerede API-svar i browsertestene. |

## 6. Aflevering og drift

Før aflevering køres de relevante fulde kontroller i [AGENTS.md](../../AGENTS.md) og [CI-guiden](../operations/ci.md). Ved dokumentationsændringer køres også følgende fra roden.

```sh
node scripts/check-docs.mjs
git diff --check
git status --short
```

Gennemgå alle ændrede og nye filer. Hold legitimationsoplysninger, private serverstier, rå logudtræk og kundedata ude af Git. Et grønt lokalt resultat er adskilt fra CI og udrulning. Kontrollér den faktiske commit efter en godkendt udrulning. Se [driftshåndbogen](../operations/runbook.md) og [tilbagerulning](../operations/rollback-da.md).

**Overdragelse til næste chat.** Gem problemet, beslutningen og dens begrundelse, den kontrollerede version, testresultatet og det åbne næste skridt. Angiv udtrykkeligt om ændringen kun findes lokalt, er flettet eller er verificeret i drift. Hvis en senere måling ændrer konklusionen, så registrér den nye observation med dato og kilde.
