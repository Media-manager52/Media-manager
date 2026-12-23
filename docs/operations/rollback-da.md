# Tilbage til forrige version og gendan database

Hver gang en ny version af Media Manager bliver lagt ind på serveren, tager
serveren selv en kopi af databasen og af den version, der kørte før. Denne guide
forklarer, hvad kopierne indeholder, og hvordan du går tilbage til den forrige
version eller gendanner databasen.

Det gælder, når udrulningsværktøjet opdaterer. Med Cosmos og med Docker Compose
tager Media Manager selv en kontrolleret kopi af databasen, når en ny version
ændrer den: filen `before-upgrade-schema-<gammel>-<tid>.mmbackup` i mappen med
backups (`data/backups` med Compose). Den tager ikke en kopi af programmet eller
af `.env`-filerne, og med Compose gælder det fra v0.1.0-beta.97.

Kopierne ligger kun på serveren og kan kun læses af administratorer. Derfor
starter kommandoerne her med `sudo`, og du skal være logget på serveren.

## Hvor ligger kopierne?

Kopierne ligger i mappen:

```text
/home/vps/media-manager-backups/
```

Hver udrulning laver sin egen undermappe, der hedder
`local-<dato>-<tid>-<kort versionskode>`, for eksempel
`local-2026-12-15-155655-f47194b1d0ac`. Dato og klokkeslæt er i UTC. Mappen er
navngivet efter det tidspunkt, hvor kopien blev taget, altså **før** den nye
version blev startet.

Serveren gemmer de ti nyeste udrulningskopier og sletter ældre. Andre mapper i
`media-manager-backups` – for eksempel manuelle kopier eller AltMount-kopier –
bliver ikke slettet. En kopi på samme server er ikke nok i en brand eller ved
diskfejl: læg også gerne en kopi et andet sted.

Find den ønskede kopi med:

```sh
sudo ls -lt /home/vps/media-manager-backups/ | grep local-
```

## Hvad ligger der i en kopimappe?

- **`media-manager.dump`** – hele databasen, præcis som den var før udrulningen.
  Den indeholder alle data og indstillinger, som ligger i databasen (katalog,
  personer, sager, historik og lignende). Den indeholder ikke mediefiler,
  `.env`-filer, nøgler eller uploadede billeder.
- **`previous-images.tar`** – programbillederne (API og web-UI) af den version,
  der kørte før. Dem bruger du til at starte den forrige version igen uden at
  bygge noget.
- **`previous.json`** – en lille tekstfil med den forrige versions
  kildekode-id (`checkout`) og id'erne på de to gamle programbilleder
  (`images`).
- **`.env` og `.env.integrations`** – kopier af indstillinger og hemmeligheder
  fra før udrulningen (adgangskoder, nøgler og forbindelser). Dem skal du bruge
  sammen med databasen, ellers kan den ikke tale med fx Plex, AltMount og
  indexere.
- **`previous-compose-override.json`** – findes kun, hvis den forrige version
  også blev startet med en fastlagt version. Filen fortæller, hvilke
  programbilleder der skal bruges.
- **`tested-images.tar`** – programbillederne af den nye version, som blev
  rullet ud. Den bruges ikke, når du går tilbage.
- **`deployment.json`** – findes kun, hvis udrulningen gik godt. Den er en
  kvittering for, hvad der blev rullet ud.

## Gå tilbage til den forrige version

Vælg den kopimappe, der blev lavet lige før den udrulning, du vil tilbage fra.
I eksemplerne nedenfor kalder vi den for `BACKUP`. Sæt den først:

```sh
cd /home/vps/media-manager
BACKUP=/home/vps/media-manager-backups/local-2026-12-15-155655-f47194b1d0ac
```

Erstat stien med din egen kopimappe.

### 1. Se hvad den forrige version var

```sh
sudo cat "$BACKUP/previous.json"
```

Noter værdien efter `"checkout"` – det er den forrige versions kildekode-id.

### 2. Stop den nuværende version

```sh
sudo docker compose stop api ui
```

### 3. Skal databasen også tilbage?

Hvis den nye version har ændret databasens opbygning, kan den gamle version
ikke starte mod den nye database. Så skal du først gendanne databasen som
beskrevet under [Gendan databasen](#gendan-databasen) nedenfor.

Hvis du er i tvivl, så gendan databasen. Det giver en sikker, samlet tilstand,
men du mister de ændringer, der er kommet i databasen efter udrulningen.

### 4. Læg de gamle programbilleder ind igen

```sh
sudo docker load -i "$BACKUP/previous-images.tar"
```

### 5. Peg på den gamle version

Hvis `previous-compose-override.json` findes i kopimappen, så kopier den ind:

```sh
sudo cp "$BACKUP/previous-compose-override.json" \
  /home/vps/media-manager/.sites-runtime/github-deploy-images.json
```

Hvis filen ikke findes, kan du lave den ud fra `previous.json`:

```sh
sudo python3 - "$BACKUP" <<'PY'
import json, pathlib, sys
backup = pathlib.Path(sys.argv[1])
prev = json.loads((backup / "previous.json").read_text())
out = {"services": {s: {"image": img, "pull_policy": "never"}
                    for s, img in zip(["api", "ui"], prev["images"])}}
target = pathlib.Path("/home/vps/media-manager/.sites-runtime/github-deploy-images.json")
target.write_text(json.dumps(out))
target.chmod(0o600)
PY
```

### 6. Læg de gamle indstillinger tilbage

Kopier `.env` og `.env.integrations` tilbage fra kopimappen, så de passer til
den gamle version:

```sh
sudo cp "$BACKUP/.env" .env
sudo cp "$BACKUP/.env.integrations" .env.integrations
sudo chmod 600 .env .env.integrations
```

Bemærk: Det overskriver ændringer i indstillingerne, der er lavet efter
udrulningen. Har du ændret noget vigtigt siden, så skriv det ned først.

### 7. Flyt kildekoden tilbage

Brug kildekode-id'et fra trin 1:

```sh
sudo git -C /home/vps/media-manager reset --hard <kildekode-id>
```

### 8. Start den gamle version

```sh
sudo docker compose -f compose.yaml -f .sites-runtime/github-deploy-images.json \
  up -d --no-build --no-deps --wait --wait-timeout 180 api ui
```

### 9. Kontroller, at den kører

```sh
curl -fsS http://127.0.0.1:28081/health/ready
sudo grep '^OWNER_TOKEN=' .env | cut -d= -f2-
```

Brug nøglen fra den sidste linje som `NØGLE` i denne kontrol:

```sh
curl -fsS -H "Authorization: Bearer NØGLE" \
  http://127.0.0.1:28081/api/v1/system/info
```

Tjek, at svaret viser det gamle kildekode-id, og åbn derefter web-UI'et for at
se, at dine data er der.

Hvis den nye version stadig ligger klar i den lokale udrulningskø, kan den
automatiske udrulning senere lægge den ind igen. Vil du blive på den gamle
version, så sørg for, at den nye version ikke bliver udrullet igen.

## Gendan databasen

Dette erstatter alt indhold i databasen med indholdet fra kopien. Alt, hvad der
er ændret i databasen efter kopien blev taget, går tabt.

Tag først en ekstra kopi af den nuværende database, så du kan fortryde igen:

```sh
sudo docker compose exec -T postgres sh -c \
  'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' \
  > /tmp/media-manager-foer-gendan.dump
```

Kopiér derefter dumpet ind i database-containeren og gendan det i en tom
database med samme navn:

```sh
sudo docker compose stop api ui
sudo docker compose cp "$BACKUP/media-manager.dump" postgres:/tmp/media-manager.dump
sudo docker compose exec -T postgres sh -c \
  'dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
sudo docker compose exec -T postgres sh -c \
  'pg_restore -U "$POSTGRES_USER" --exit-on-error --no-owner --no-privileges --dbname "$POSTGRES_DB" /tmp/media-manager.dump && rm /tmp/media-manager.dump'
```

Start derefter den version, der hører til dumpet – normalt den forrige version
som beskrevet i trin 4 til 9 ovenfor – og kontroller, at `/health/ready` svarer
OK, og at dine data er synlige i web-UI'et.
