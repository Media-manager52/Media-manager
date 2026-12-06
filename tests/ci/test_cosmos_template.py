"""Static checks for the public Cosmos install template.

The Cosmos market wizard requires lowercase Compose volume keys such as
``source``; the Docker API decodes those keys case-insensitively and accepts the
extra ``bindOptions``/``readOnly`` fields. These checks guard the wizard-facing
shape and the properties that matter before a disposable install is attempted.
"""
import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
TEMPLATE = ROOT / "deploy" / "cosmos" / "MediaManager" / "cosmos-compose.json"
DESCRIPTION = ROOT / "deploy" / "cosmos" / "MediaManager" / "description.json"


CONDITIONAL = re.compile(r"\{if (not )?Context\.(\w+)\}(.*?)\{/if\}", re.S)


def render(**context):
    """Applies Cosmos' {if Context.x}...{/if} blocks (not nested) for a form
    answer and parses the result; other placeholders stay as written."""
    text = TEMPLATE.read_text(encoding="utf-8")

    context = {"mediaUid": "1000", "stremioAddon": True, **context}

    def apply(match):
        value = bool(context[match.group(2)])
        if match.group(1):
            value = not value
        return match.group(3) if value else ""

    rendered = CONDITIONAL.sub(apply, text)
    # Cosmos reads UID/GID as numbers, so they are written unquoted.
    rendered = re.sub(r'(": )\{Context\.media(Uid|Gid)\}', r"\g<1>1000", rendered)
    assert "{if" not in rendered and "{/if}" not in rendered, "nested or unclosed {if} block"
    return json.loads(rendered)


class CosmosTemplateTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.template = render(bundleAltmount=True, bundlePlex=False)
        cls.own_altmount = render(bundleAltmount=False, bundlePlex=False)
        cls.with_plex = render(bundleAltmount=True, bundlePlex=True)
        cls.description = json.loads(DESCRIPTION.read_text(encoding="utf-8"))
        cls.api = cls.template["services"]["{ServiceName}"]
        cls.routes = cls.api["routes"]

    def test_altmount_parent_is_read_only_with_rslave_propagation(self):
        altmount = next(volume for volume in self.api["volumes"] if volume["target"] == "/mnt")
        self.assertEqual(altmount["type"], "bind")
        self.assertEqual(altmount["source"], "{Context.altmountPath}")
        self.assertIs(altmount["readOnly"], True)
        self.assertEqual(altmount["bindOptions"]["propagation"], "rslave")

    def test_wizard_compatible_volume_shape_and_one_writable_library_set(self):
        volumes = self.api["volumes"]
        self.assertEqual(len(volumes), 8)
        # The upstream market wizard calls volume.source.startsWith(...), so
        # PascalCase Source silently crashes the supported install path.
        allowed = {"type", "source", "target", "readOnly", "bindOptions"}
        for volume in volumes:
            self.assertEqual(set(volume), set(volume) & allowed, volume)
            self.assertIsInstance(volume["source"], str)
            self.assertTrue(volume["source"])
            self.assertIn(volume["target"], {"/mnt", "/libraries/movies", "/libraries/tv", "/srv/media", "/var/lib/media-manager/backups", "/var/lib/media-manager/state", "/var/lib/media-manager/stremio", "/var/lib/media-manager/cache"})
        library_targets = {"/libraries/movies", "/libraries/tv"}
        for volume in volumes:
            if volume["target"] in library_targets:
                self.assertNotEqual(volume.get("readOnly"), True, f"{volume['target']} must remain writable for publication")
        for volume in volumes:
            if volume["target"] != "/mnt":
                self.assertNotIn("bindOptions", volume, f"unexpected propagation on {volume['target']}")

    def test_only_the_four_generated_passwords_are_used(self):
        # The Cosmos wizard generates exactly four passwords (Passwords.0-3);
        # a higher index renders as an empty string and silently leaves a
        # secret unset.
        text = TEMPLATE.read_text(encoding="utf-8")
        indexes = {int(index) for index in re.findall(r"\{Passwords\.(\d+)\}", text)}
        self.assertTrue(indexes)
        self.assertLessEqual(max(indexes), 3, sorted(indexes))

    def test_secret_encryption_key_is_generated_in_a_private_api_volume(self):
        environment = self.api["environment"]
        self.assertNotIn("SECRET_ENCRYPTION_KEY", [entry.split("=", 1)[0] for entry in environment])
        self.assertIn("SECRET_ENCRYPTION_KEY_FILE=/var/lib/media-manager/state/secret-encryption.key", environment)
        state = next(volume for volume in self.api["volumes"] if volume["target"] == "/var/lib/media-manager/state")
        self.assertEqual(state, {"source": "{ServiceName}-api-state", "target": "/var/lib/media-manager/state", "type": "volume"})
        self.assertIn("{ServiceName}-api-state", self.template["volumes"])
        for name, service in self.template["services"].items():
            if name != "{ServiceName}":
                self.assertFalse(any(volume.get("source") == "{ServiceName}-api-state" for volume in service.get("volumes", [])), name)
        dockerfile = (ROOT / "Dockerfile").read_text(encoding="utf-8")
        self.assertIn("install -d -m 1777 /var/lib/media-manager/state", dockerfile)

    def test_app_runs_released_images_and_backs_up_before_upgrading(self):
        # Cosmos updates the app by itself: it must follow releases, not
        # every commit, and copy the database before a schema upgrade.
        self.assertEqual(self.api["image"], "ghcr.io/media-manager52/media-manager-api:stable")
        environment = self.api["environment"]
        self.assertIn("AUTO_MIGRATE=true", environment)
        self.assertIn("BACKUP_BEFORE_MIGRATE=true", environment)
        self.assertIn("MEDIA_MANAGER_INTERNAL_URL=http://{ServiceName}:8080", environment)
        for name in ("index.json", "MediaManager/description.json"):
            text = (ROOT / "deploy" / "cosmos" / name).read_text(encoding="utf-8")
            self.assertNotIn("media-manager-api:main", text, name)
        cache = next(volume for volume in self.api["volumes"] if volume["target"] == "/var/lib/media-manager/cache")
        self.assertEqual(cache, {"source": "{ServiceName}-cache", "target": "/var/lib/media-manager/cache", "type": "volume"})
        self.assertIn("{ServiceName}-cache", self.template["volumes"])

    def test_backup_key_is_generated_in_the_same_private_volume(self):
        environment = self.api["environment"]
        self.assertNotIn("BACKUP_ENCRYPTION_KEY", [entry.split("=", 1)[0] for entry in environment])
        self.assertIn("BACKUP_ENCRYPTION_KEY_FILE=/var/lib/media-manager/state/backup-encryption.key", environment)

    def test_form_asks_only_for_what_the_website_cannot_set(self):
        # Plex, indexer, AltMount and TMDB secrets are entered, sealed and
        # tested on the website (title search works through Plex without
        # TMDB); the backup and owner keys are generated. Only one folder, the
        # Plex choice and the advanced AltMount, ids and network choices remain.
        names = [field["name"] for field in self.template["cosmos-installer"]["form"]]
        for removed in ("plexToken", "newznabKey", "altmountSecret", "backupKey", "ownerToken", "moviesPath", "tvPath", "backupPath", "mediaLibraryPath", "tmdbToken"):
            self.assertNotIn(removed, names)
        questions = [field["name"] for field in self.template["cosmos-installer"]["form"] if field["type"] != "info"]
        self.assertEqual(questions[:4], ["bundlePlex", "plexClaim", "stremioAddon", "dataPath"])
        text = TEMPLATE.read_text(encoding="utf-8")
        for name in re.findall(r"\{Context\.(\w+)\}", text):
            self.assertIn(name, names, f"{{Context.{name}}} has no form field")

    def test_one_route_serves_the_website_and_the_api(self):
        # One service answers both, so the install asks for one address and
        # the website and API can never end up on different hosts.
        without = render(bundleAltmount=True, bundlePlex=False, stremioAddon=False)["services"]["{ServiceName}"]["routes"]
        self.assertEqual(len(without), 1)
        route = self.routes[0]
        self.assertEqual(route["name"], "{ServiceName}")
        self.assertEqual(route["target"], "http://{ServiceName}:8080")
        self.assertNotIn("usePathPrefix", route)
        self.assertIs(route["useHost"], True)
        self.assertIs(route["AuthEnabled"], True)
        self.assertIs(route["AdminOnly"], True)
        self.assertEqual(route["host"], "{Hostnames.{ServiceName}.{ServiceName}.host}")
        token = next(entry.split("=", 1)[1] for entry in self.api["environment"] if entry.startswith("OWNER_TOKEN="))
        self.assertEqual(route["ExtraHeaders"]["Authorization"], "Bearer " + token)
        self.assertEqual(token, "{Passwords.1}{Passwords.2}")
        self.assertIn("WEB_ROOT=/usr/share/media-manager/web", self.api["environment"])
        dockerfile = (ROOT / "Dockerfile").read_text(encoding="utf-8")
        self.assertIn("COPY --from=ui-build /web/dist /usr/share/media-manager/web", dockerfile)
        for name, service in self.with_plex["services"].items():
            if name != "{ServiceName}":
                self.assertNotIn("routes", service, name)

    def test_stremio_addon_gets_its_own_public_route_and_a_generated_token(self):
        # Stremio and Nuvio cannot log in to Cosmos: the addon route has no
        # Cosmos auth and no injected owner token; the addon's own secret
        # token (created by Media Manager in its volume) guards every path.
        form = {field["name"]: field for field in self.template["cosmos-installer"]["form"]}
        self.assertIs(form["stremioAddon"]["initialValue"], True)
        self.assertEqual(len(self.routes), 2)
        addon = self.routes[1]
        self.assertEqual(addon["name"], "{ServiceName}-stremio")
        self.assertEqual(addon["target"], "http://{ServiceName}:7000")
        self.assertIs(addon["AuthEnabled"], False)
        self.assertNotIn("ExtraHeaders", addon)
        self.assertEqual(addon["Timeout"], 0)
        environment = self.api["environment"]
        self.assertIn("STREMIO_ENABLED=true", environment)
        # Cosmos names the route's default host hostPrefix + service name,
        # and its template language cannot look up hyphenated names in
        # Hostnames, so the address is built the same way; the addon writes
        # the host like Cosmos does (lower case).
        self.assertEqual(addon["hostPrefix"], "stremio-")
        self.assertEqual(addon["host"], "stremio-{ServiceName}.{RootHostname}")
        self.assertIn("STREMIO_PUBLIC_BASE_URL=https://stremio-{ServiceName}.{RootHostname}", environment)
        self.assertFalse([entry for entry in environment if entry.startswith("STREMIO_ADDON_TOKEN")])
        volume = next(volume for volume in self.api["volumes"] if volume["target"] == "/var/lib/media-manager/stremio")
        self.assertEqual(volume, {"source": "{ServiceName}-stremio", "target": "/var/lib/media-manager/stremio", "type": "volume"})
        dockerfile = (ROOT / "Dockerfile").read_text(encoding="utf-8")
        self.assertIn("/var/lib/media-manager/stremio", dockerfile)
        off = render(bundleAltmount=True, bundlePlex=False, stremioAddon=False)
        self.assertFalse([entry for entry in off["services"]["{ServiceName}"]["environment"] if entry.startswith("STREMIO_")])

    def test_altmount_is_installed_by_default_on_the_private_network(self):
        form = {field["name"]: field for field in self.template["cosmos-installer"]["form"]}
        self.assertEqual(form["bundleAltmount"]["type"], "checkbox")
        self.assertIs(form["bundleAltmount"]["initialValue"], True)
        altmount = self.template["services"]["{ServiceName}-altmount"]
        self.assertEqual(altmount["image"], "ghcr.io/media-manager52/altmount:mm-stable")
        self.assertIn("ALTMOUNT_PRESET=media-manager", altmount["environment"])
        self.assertEqual(list(altmount["networks"]), ["{ServiceName}"])
        self.assertEqual(altmount["devices"], ["/dev/fuse:/dev/fuse:rwm"])
        self.assertEqual(altmount["cap_add"], ["SYS_ADMIN"])
        # AltMount mounts its drive inside the folder Media Manager reads at
        # /mnt; rshared lets the mount reach the host and the API container.
        mount = next(volume for volume in altmount["volumes"] if volume["target"] == "/mnt")
        self.assertEqual(mount["source"], "{Context.altmountPath}")
        self.assertEqual(mount["bindOptions"]["propagation"], "rshared")
        self.assertNotIn("readOnly", mount)
        config = next(volume for volume in altmount["volumes"] if volume["target"] == "/config")
        self.assertEqual(config, {"source": "{ServiceName}-altmount-config", "target": "/config", "type": "volume"})
        self.assertIn("{ServiceName}-altmount-config", self.template["volumes"])
        self.assertIn("BUNDLED_ALTMOUNT_URL=http://{ServiceName}-altmount:8080", self.api["environment"])

    def test_own_altmount_leaves_the_bundled_one_out(self):
        services = self.own_altmount["services"]
        self.assertEqual(set(services), {"{ServiceName}", "{ServiceName}-postgres"})
        self.assertNotIn("{ServiceName}-altmount-config", self.own_altmount["volumes"])
        api = services["{ServiceName}"]
        self.assertFalse([entry for entry in api["environment"] if entry.startswith("BUNDLED_ALTMOUNT_URL=")])
        self.assertEqual(api["volumes"], self.api["volumes"])

    def test_folders_cosmos_creates_belong_to_the_media_user(self):
        # Cosmos creates a missing bind folder as root (mode 750) unless the
        # service names a user. AltMount and Plex run as root before they
        # drop privileges, so they name the media user: whichever service
        # Cosmos creates first, the API can then write the library folders.
        text = TEMPLATE.read_text(encoding="utf-8")
        # The first render happens before the form has values, so the
        # always-present service only names the user once there is one.
        self.assertIn('{if Context.mediaUid}"UID": {Context.mediaUid},', text)
        self.assertEqual(text.count('"UID": {Context.mediaUid},'), 3)
        self.assertEqual(text.count('"GID": {Context.mediaGid},'), 3)
        for service in (self.with_plex["services"]["{ServiceName}-plex"], self.with_plex["services"]["{ServiceName}-altmount"], self.with_plex["services"]["{ServiceName}"]):
            self.assertEqual((service["UID"], service["GID"]), (1000, 1000))
        self.assertEqual(self.api["user"], "{Context.mediaUid}:{Context.mediaGid}")

    def test_plex_is_left_out_by_default(self):
        form = {field["name"]: field for field in self.template["cosmos-installer"]["form"]}
        self.assertIs(form["bundlePlex"]["initialValue"], False)
        self.assertNotIn("{ServiceName}-plex", self.template["services"])
        self.assertNotIn("{ServiceName}-plex-config", self.template["volumes"])

    def test_installed_plex_sees_altmount_and_the_libraries_at_media_managers_paths(self):
        plex = self.with_plex["services"]["{ServiceName}-plex"]
        self.assertIn("PLEX_CLAIM={Context.plexClaim}", plex["environment"])
        self.assertIn("PUID={Context.mediaUid}", plex["environment"])
        self.assertEqual(list(plex["networks"]), ["{ServiceName}"])
        volumes = {volume["target"]: volume for volume in plex["volumes"]}
        # The same paths as the API, so the recommended setup proves them and
        # can create Plex's libraries itself.
        api = {volume["target"]: volume for volume in self.with_plex["services"]["{ServiceName}"]["volumes"]}
        for target in ("/mnt", "/libraries/movies", "/libraries/tv", "/srv/media"):
            self.assertEqual(volumes[target]["source"], api[target]["source"], target)
            self.assertIs(volumes[target]["readOnly"], True, target)
        # rslave: Plex keeps AltMount's drive when AltMount restarts.
        self.assertEqual(volumes["/mnt"]["bindOptions"]["propagation"], "rslave")
        self.assertEqual(volumes["/config"], {"source": "{ServiceName}-plex-config", "target": "/config", "type": "volume"})
        self.assertIn("{ServiceName}-plex-config", self.with_plex["volumes"])

    def test_healthcheck_units_are_integer_seconds(self):
        api = self.api["healthcheck"]
        postgres = self.template["services"]["{ServiceName}-postgres"]["healthcheck"]
        altmount = self.template["services"]["{ServiceName}-altmount"]["healthcheck"]
        for healthcheck in (api, postgres, altmount):
            for key in ("interval", "timeout"):
                self.assertIsInstance(healthcheck[key], int, (key, healthcheck))
        self.assertIsInstance(api["start_period"], int)

    def test_template_declares_only_the_published_architecture(self):
        self.assertEqual(self.description["supported_architectures"], ["amd64"])


if __name__ == "__main__":
    unittest.main()
