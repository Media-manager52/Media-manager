# Media Manager — Cosmos Cloud market listing

This repository is the canonical source for **Media Manager** and hosts the Cosmos
Cloud marketplace listing, install template and icon. The application source is
not a separate private tree.

## Install from the custom source

In Cosmos Cloud open **Market → Sources**, add a source named **Media Manager** with
the address below and press **Save**. (Cosmos 0.24 asks for your password before it
changes settings: if **Save** does nothing, press **Admin** at the top of the page,
type your Cosmos password and try again.)

```text
https://raw.githubusercontent.com/Media-manager52/Media-manager/main/deploy/cosmos/index.json
```

Then open **Market → Media Manager → Install** and press **Next** and **Create**:
the defaults work. The form has one choice (**Also install Plex**, off), one
folder for movies, TV shows and backups (created for you, with the subfolders
`movies`, `tv`, `backups`, `media` and `usenet`).
Everything under **Advanced** (your own AltMount instead of the included one,
AltMount's folder, user and group ID, and the Docker network shared with Plex and
Seerr, which is created when it does not exist) can stay as it is. Plex,
news-server and indexer logins and a free TMDB token are entered on the website
afterwards.

**Stremio and Nuvio addon** (on by default) adds a second address,
`stremio-<app name>.<your domain>`, without Cosmos login: Stremio and Nuvio cannot log in, so
the addon's own secret token, created by Media Manager, guards it. The website shows the install
link under **Indstillinger → Stremio og Nuvio**. See [the addon guide](../stremio/README.md).

The install creates three services: Media Manager (website and API in one), its
PostgreSQL database and AltMount. Cosmos asks for one address (the website),
behind your Cosmos login; that route injects the generated owner token
server-side, so the browser never sees it. When it finishes, Cosmos shows the
steps to get started, and the **Kom i gang** page on the website lists them.

If you want the built-in Cosmos market instead of a custom source, the same app is
submitted to `azukaar/cosmos-servapps-official`: [PR #336](https://github.com/azukaar/cosmos-servapps-official/pull/336).
Once accepted it appears without adding a source.

## Requirements

- Cosmos Cloud 0.23.4 or newer.
- Plex, or let the install add it (see [No Plex yet?](#no-plex-yet)).
- A Usenet news-server account (AltMount itself is installed with Media Manager;
  see [AltMount](#altmount)).
- At least one Newznab-compatible indexer.
- A free TMDB API read access token, added on the website. The film and
  series rows in Nuvio and Stremio are built from TMDB and stay empty without it. With Plex alone it is
  optional: title search then uses Plex's metadata service through your Plex
  sign-in.
- A Docker network shared with Plex and Seerr (default `media-stack`).
- Host folders for movies, TV, AltMount's files and encrypted backups.
- `/dev/fuse` on the host (standard on Linux), for AltMount's drive.

## Images

The API and UI images come from the canonical application project
(`https://github.com/Media-manager52/Media-manager`) via GHCR:

```text
ghcr.io/media-manager52/media-manager-api:stable
```

`stable` moves only when a release is published, so the app (which Cosmos
updates automatically) runs released code, never every commit on `main`. Before
an update changes the database schema, the API writes a restore-verified copy
of the database to the backups folder
(`before-upgrade-schema-<old>-<time>.mmbackup`, the newest of each of the last three schemas kept;
`BACKUP_BEFORE_MIGRATE=true`) and refuses to upgrade if that copy fails. The
NZB cache lives in its own volume (`<name>-cache`), so updates do not empty it.

Plex (when installed with the app) stays on `lscr.io/linuxserver/plex:latest`
on purpose: Plex ships security fixes often, and a pinned Plex would fall
behind.

They are built for `linux/amd64`. If a pull fails, the GHCR packages may still be
private; make them public once at:

- https://github.com/users/Media-manager52/packages/container/media-manager-api/settings
- https://github.com/users/Media-manager52/packages/container/media-manager-ui/settings

The project's publish workflow sets both packages public after a successful main
publish.

## After install

1. Open the installed Media Manager app from Cosmos (Cosmos OpenID handles the login).
2. Under **Indstillinger → Forbindelser** choose **Log ind med Plex** and allow
   Media Manager on Plex, then **Tilføj TMDB** with a free TMDB token: the rows
   in Nuvio and Stremio are built at once, and are empty without it. AltMount is
   already connected.
3. Under **Indstillinger → Usenet-servere** add your news-server login (address,
   user name, password) and choose **Test login**.
4. Add and commission a **Newznab** indexer under **Kilder**.
5. On **Kom i gang** choose **Brug anbefalet opsætning**. It sets up the library
   folders and the "Dansk tekst eller tale" profile after showing you the proposal.
   Then add a title.
6. To watch in Nuvio or Stremio, give each person an address under
   **Indstillinger → Stremio og Nuvio**. If you do not use Plex, switch the Plex
   library off under **Indstillinger → Moduler**; **Kom i gang** then leaves out
   the Plex steps.
7. Optional: configure Seerr, off-site backups and more metadata providers.

The install form no longer asks for the Plex token, an indexer key or the AltMount
secret: these are entered on the website, stored encrypted and tested there. The
`PLEX_TOKEN`, `NEWZNAB_PRIMARY_API_KEY`, `ALTMOUNT_SECRET` and
`BACKUP_ENCRYPTION_KEY` environment variables still work if you set them on the API
service yourself; for the backup key, see [The two keys](#the-two-keys) first.

## AltMount

AltMount streams Usenet downloads as files instead of downloading them first. By
default the install adds it as the service `<name>-altmount`, built from
[Media-manager52/altmount](https://github.com/Media-manager52/altmount)
(`ghcr.io/media-manager52/altmount:mm-stable`, MIT licensed, upstream
[javi11/altmount](https://github.com/javi11/altmount) plus Media Manager's fixes).

- It runs only on Media Manager's private network, without a login, and gets no
  Cosmos route. Media Manager adds it as its default AltMount connection on the
  first start (`BUNDLED_ALTMOUNT_URL`); if an AltMount connection already exists,
  nothing is changed.
- Its settings are written once, on its first start (`ALTMOUNT_PRESET=media-manager`),
  in the volume `<name>-altmount-config`. News servers are added from Media Manager
  under **Indstillinger → Usenet-servere**; their passwords stay in AltMount.
- It mounts its read-only drive at `altmount` inside the folder you chose for
  AltMount's files; Media Manager sees that folder at `/mnt`. The drive needs
  `/dev/fuse`, `SYS_ADMIN` and an unconfined AppArmor profile, like any FUSE
  container.
- **Plex must see the same files, and Media Manager can arrange that.** Plex needs
  the folder you chose for AltMount's files (with bind propagation `rslave`) and
  Media Manager's library folders. On **Kom i gang** (and on System → Status when
  Plex has lost the drive), **Lad Media Manager rette Plex** does it through
  Cosmos: create a Cosmos API token (Settings → API → New Token, not Read Only;
  7 days is enough), paste it, look at the list of changes and press **Ret
  Plex**. The token is used for that one request and never stored. Media
  Manager finds Plex's container (by the Plex connection's address, or asks
  which one when several look like Plex) and has Cosmos recreate it with:

  - the folder holding AltMount's drive at `/mnt`, read-only, `rslave` (or only
    `rslave` on a folder Plex already has that holds it);
  - Media Manager's library folders at `/libraries/movies` and `/libraries/tv`,
    read-only, when **Brug anbefalet opsætning** cannot use Plex's folders
    (below `/media-manager` when Plex uses those paths for something else);
  - every other folder, volume, setting and limit of Plex unchanged. Cosmos puts
    the old Plex back if the new one cannot be created.

  The library folders are then added to your first ordinary Plex movie and TV
  library, or a Danish library (Film, Serier) is created. After that, **Brug
  anbefalet opsætning** sets up the rest. A folder Cosmos' update form cannot
  keep (an SELinux `z`/`Z` option) leaves Plex untouched with an explanation.

  To do it by hand instead, add this to Plex's compose or Cosmos JSON (Cosmos'
  container screens cannot set propagation):

  ```json
  { "type": "bind", "source": "<folder for AltMount's files>", "target": "/mnt",
    "readOnly": true, "bindOptions": { "propagation": "rslave" } }
  ```

  The propagation matters: with Docker's default (`rprivate`) Plex keeps the old,
  dead drive after every AltMount restart or update ("Socket not connected")
  until Plex itself is restarted. Putting AltMount's drive inside a folder Plex
  already has does not avoid this. Media Manager checks it every few minutes:
  **Plex ser AltMount** turns red on the overview and System → Status when Plex
  lists none of AltMount's files.

### No Plex yet?

Turn on **Also install Plex** in the install form (off by default; leave it off
when you already have a Plex server). The install then adds the service
`<name>-plex` (`lscr.io/linuxserver/plex`, port 32400) that sees AltMount's
files at `/mnt` with `rslave` and Media Manager's library folders at the same
paths as Media Manager, read-only. Paste a claim code from
[plex.tv/claim](https://plex.tv/claim) (valid for 4 minutes) so the new server
joins your Plex account; without it, claim the server from your own network.

Then **Log ind med Plex** and choose the new server, and **Brug anbefalet
opsætning** creates its libraries itself: a Plex without a movie or TV library
that already sees Media Manager's folder gets the library (Film, Serier;
Danish) with that folder, and the default library root for it. Nothing in Plex
needs to be edited by hand.

Already running your own AltMount? Turn off **Install AltMount with Media
Manager**, choose the host folder that contains its FUSE mount, put Media Manager on
a network AltMount is on, and add it under **Indstillinger → Forbindelser**.

### Switching your own AltMount to Media Manager's build

Media Manager works with the normal AltMount (0.4.0). System → AltMount shows which
one runs (**Udgave**). For a normal AltMount no newer than the release Media
Manager's build is based on, **Skift til Media Managers AltMount** swaps only the
image through Cosmos (same Cosmos API token as **Ret Plex**, never stored):

- Cosmos recreates AltMount's container from
  `ghcr.io/media-manager52/altmount:mm-stable` with every folder, volume (also a
  `/metadata` volume the image created itself, kept by name), setting, network
  and limit unchanged. Nothing in `/config` is rewritten: both builds use the
  same database.
- On its first start, before AltMount runs, Media Manager's build copies the
  database and `config.yaml` to `/config/before-media-manager-<time>/`.
- When the new AltMount does not answer as Media Manager's build within two
  minutes, the old image is put back. A newer AltMount, or one that reports no
  version, is not switched. Going back later only means choosing the old image
  in Cosmos.

The owner token is generated by the installer and kept in the Media Manager service
environment (`OWNER_TOKEN`). It is injected only by the Cosmos route; do not expose
the service's port 8080.

## The secret encryption key

Keys you enter on the website (Plex token, AltMount secret, indexer API keys,
OldBoys credentials) are stored encrypted in the database. The Cosmos installer
generates only four passwords, and all four are in use, so the template does not
set the key itself: Media Manager creates a random key on its first start in the
`<app name>-api-state` volume (`SECRET_ENCRYPTION_KEY_FILE`). Keep that volume when
you update or move the app. If it is lost while keys are saved, Media Manager does
not silently create a new one (that could never open the saved keys): the
Connections page says secret storage is off and the API log names the key file.

**Installed before this change?** The old template referenced a fifth password
that Cosmos does not generate, so `SECRET_ENCRYPTION_KEY` is empty and the
Connections page shows a yellow "mangler en krypteringsnøgle" warning. Fix it in
Cosmos: **ServApps → `<app name>-api` (or `<app name>` on installs from December 2026) → Environment**, set `SECRET_ENCRYPTION_KEY`
to the output of `openssl rand -hex 32`, save, and keep the value somewhere safe.

## The two keys

Backups are encrypted with a key that Media Manager creates on its first start, in
the same volume (`backup-encryption.key`, `BACKUP_ENCRYPTION_KEY_FILE`). The
**System → Backup** page shows where it is. **Save a copy somewhere safe**: without
it a backup cannot be restored on another server. To read it, run
`cat /var/lib/media-manager/state/backup-encryption.key` in the API container's
terminal in Cosmos. If the file is lost after backups were made, Media Manager does
not create a new key (it could not open those backups): backups stay off and the
API log names the file.

`secret-encryption.key` in the same folder opens the saved logins and people's
personal addresses. **Save a copy of it too.** After a restore without it, saved
logins must be entered again and each person needs a new address.

The file wins over a `BACKUP_ENCRYPTION_KEY` set later, because the earlier backups
need it; the API log warns when the two differ. To use a key of your own from the
start, set `BACKUP_ENCRYPTION_KEY` and leave `BACKUP_ENCRYPTION_KEY_FILE` empty.

## Reinstalling

Cosmos keeps an existing volume when you install an app with the same name again,
but it generates new passwords. The old database then refuses the new database
password and the API never becomes healthy. For a clean start, remove the
`<app name>-postgres-data` and `<app name>-api-state` volumes (Storage → Volumes)
before installing again, or install under a new app name. To keep your data, set
the API's `PGPASSWORD` back to the value from the previous installation.

## Licensing

Media Manager is licensed under the **GNU Affero General Public License, version 3
only** (`AGPL-3.0-only`). The full license text is in the canonical repository at
`https://github.com/Media-manager52/Media-manager/blob/main/LICENSE`; the
corresponding source is `https://github.com/Media-manager52/Media-manager`.
Third-party components remain under their own licenses and notices. The Cosmos
listing, install template, and published images do not grant rights beyond
AGPL-3.0-only.
