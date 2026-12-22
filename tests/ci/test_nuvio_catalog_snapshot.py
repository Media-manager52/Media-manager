import json
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]
GENERATOR = ROOT / "deploy/stremio/scripts/gen_catalog_snapshot.py"
CONFIG = ROOT / "deploy/stremio/config/catalogs.json"


def title(id_, language, genre, *, kind="movie", rating=7):
    return {"id": id_, "type": kind, "name": id_, "language": language,
            "genres": [genre], "imdbRating": rating}


class NuvioCatalogSnapshotTests(unittest.TestCase):
    def test_generated_title_keeps_tmdb_and_imdb_identity_together(self):
        generator = load_generator()
        generator.tmdb_token = lambda: "test"
        generator.mdblist_key = lambda: "test"
        generator.discover = lambda *_: [{"id": 123}]
        generator.tmdb_details = lambda kind, number: {
            "id": number, "external_ids": {"imdb_id": "tt1234567"},
            "title": "Kysten", "release_date": "2021-06-03",
        }
        generator.enrich_mdblist = lambda *_: None
        with tempfile.TemporaryDirectory() as directory:
            config = Path(directory) / "config.json"
            result = Path(directory) / "snapshot.json"
            config.write_text(json.dumps({"libraries": [
                {"id": "films", "type": "movie", "rows": [{"id": "popular"}]}
            ]}))
            with patch.object(sys, "argv", ["generator", "--config", str(config), "--out", str(result)]):
                self.assertEqual(generator.main(), 0)
            card = json.loads(result.read_text())["catalogs"]["popular"][0]
            self.assertEqual((card["id"], card["tmdb_id"]), ("tt1234567", 123))

    def test_generated_snapshot_keeps_age_for_the_catalog_linter(self):
        generator = load_generator()
        generator.tmdb_token = lambda: "test"
        generator.mdblist_key = lambda: "test"
        generator.discover = lambda *_: [{"id": 123}]
        generator.tmdb_details = lambda kind, number: {
            "id": number, "external_ids": {"imdb_id": "tt1234567"},
            "title": "Kysten", "release_date": "2021-06-03",
            "release_dates": {"results": [{"iso_3166_1": "DK", "release_dates": [
                {"certification": "7", "type": 4, "release_date": "2021-06-03T00:00:00.000Z"},
            ]}]},
        }
        generator.enrich_mdblist = lambda *_: None
        with tempfile.TemporaryDirectory() as directory:
            config = Path(directory) / "config.json"
            result = Path(directory) / "snapshot.json"
            config.write_text(json.dumps({"libraries": [
                {"id": "films", "type": "movie", "rows": [{"id": "popular"}]}
            ]}))
            with patch.object(sys, "argv", ["generator", "--config", str(config), "--out", str(result)]):
                self.assertEqual(generator.main(), 0)
            card = json.loads(result.read_text())["catalogs"]["popular"][0]
            self.assertEqual(card["age"], 7)

    def test_expands_genre_rows_from_an_existing_snapshot(self):
        seed = title("seed", "en", "Action", rating=5)
        extra = title("extra", "en", "Action", rating=9)
        danish = title("danish", "da", "Action")
        wrong_language = title("wrong-language", "fr", "Action")
        no_language = title("no-language", "", "Action")
        wrong_genre = title("wrong-genre", "en", "Romance")
        series = title("series", "en", "Action & Adventure", kind="series")
        source = {"source": "test", "catalogs": {
            "english-movies-action": [seed],
            "other": [extra, extra, danish, wrong_language, no_language, wrong_genre, series],
        }}
        with tempfile.TemporaryDirectory() as directory:
            previous = Path(directory) / "previous.json"
            result = Path(directory) / "result.json"
            previous.write_text(json.dumps(source))
            subprocess.run([sys.executable, "-I", str(GENERATOR), "--config", str(CONFIG),
                            "--from-existing", str(previous), "--out", str(result)], check=True)
            catalogs = json.loads(result.read_text())["catalogs"]
            self.assertEqual(json.loads(previous.read_text()), source)

        self.assertEqual(catalogs["english-movies-action"], [seed, extra])
        self.assertEqual(catalogs["english-series-action-og-eventyr"], [series])
        self.assertIn(danish, catalogs["other"])
        self.assertNotIn(wrong_language, catalogs["other"])
        self.assertNotIn(no_language, catalogs["other"])


class NuvioCatalogLanguageTests(unittest.TestCase):
    def run_generator(self, catalogs):
        with tempfile.TemporaryDirectory() as directory:
            previous = Path(directory) / "previous.json"
            result = Path(directory) / "result.json"
            previous.write_text(json.dumps({"source": "test", "catalogs": catalogs}))
            subprocess.run([sys.executable, "-I", str(GENERATOR), "--config", str(CONFIG),
                            "--from-existing", str(previous), "--out", str(result)],
                           check=True, capture_output=True)
            return json.loads(result.read_text())["catalogs"]

    def test_nordic_and_silent_titles_stay_and_exempt_rows_keep_every_language(self):
        swedish = title("swedish", "sv", "Drama")
        silent = title("silent", "xx", "Drama")
        japanese = title("japanese", "ja", "Animation")
        arabic_danish = title("arabic-danish", "ar", "Documentary")
        catalogs = self.run_generator({
            "studier-nordisk-film": [swedish, japanese],
            "studier-ghibli": [japanese],
            "danish-movies-dokumentar": [arabic_danish],
            "classic-danish-movies-film-fr-1950": [silent],
        })
        self.assertEqual(catalogs["studier-nordisk-film"], [swedish])
        self.assertEqual(catalogs["studier-ghibli"], [japanese])
        self.assertEqual(catalogs["danish-movies-dokumentar"], [arabic_danish])
        self.assertEqual(catalogs["classic-danish-movies-film-fr-1950"], [silent])
        # "Alle A–Å" rows are rebuilt from their (filtered) siblings.
        self.assertIn(japanese, catalogs["studier-alle"])
        self.assertIn(arabic_danish, catalogs["danish-movies-alle"])


    def test_a_row_without_an_id_gets_the_one_the_addon_uses(self):
        config = load_generator().fill_row_ids({"libraries": [{"id": "film", "rows": [
            {"name": "Uden id"}, {"name": " Søde & sjove! ", "id": " "}, {"name": "Fast", "id": " film-fast "}]}]})
        self.assertEqual([row["id"] for row in config["libraries"][0]["rows"]],
                         ["film-uden-id", "film-s-de-sjove", "film-fast"])


def load_generator():
    import importlib.util
    spec = importlib.util.spec_from_file_location("gen_catalog_snapshot", GENERATOR)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def film(gen, id_, *, release="2026-09-24", dk=None, offers=None, votes=100, popularity=1.0):
    """A movie as item_from_details() makes it: dk = {TMDB release type: [days]}."""
    details = {
        "id": 1, "release_date": release,
        "release_dates": {"results": [{"iso_3166_1": "DK", "release_dates": [
            {"type": int(kind), "release_date": day + "T00:00:00.000Z"}
            for kind, days in (dk or {}).items() for day in days]}]},
        "watch/providers": {"results": {"DK": {kind: [{"provider_id": 76}] for kind in offers or []}}
                            if offers is not None else {"SE": {"flatrate": [{"provider_id": 8}]}}},
    }
    return {"id": id_, "name": id_, "popularity": popularity, "imdb_votes": votes, "votes": 0,
            "home": gen.home_facts(details)}


class NuvioAvailabilityTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.gen = load_generator()

    def test_what_counts_as_watchable_at_home_today(self):
        gen, today = self.gen, "2026-12-09"
        now = lambda item: gen.country_now(item["home"], "DK", today)["available"]
        self.assertTrue(now(film(gen, "streaming", dk={"3": ["2026-09-24"]}, offers=["flatrate"])))
        self.assertTrue(now(film(gen, "rent", dk={"3": ["2026-12-01"]}, offers=["rent"])))
        # Dobbeltfejl: cinema in September, bought in the shops now.
        self.assertTrue(now(film(gen, "buy", dk={"3": ["2026-09-24"]}, offers=["buy"])))
        # Pre-orders: a digital date still ahead, or a cinema premiere last week.
        self.assertFalse(now(film(gen, "preorder", dk={"3": ["2026-09-24"], "4": ["2026-12-14"]}, offers=["buy"])))
        self.assertFalse(now(film(gen, "fresh", dk={"3": ["2026-12-01"]}, offers=["buy"])))
        self.assertTrue(now(film(gen, "dated", dk={"3": ["2026-09-01"], "4": ["2026-11-20"]}, offers=[])))
        self.assertFalse(now(film(gen, "cinema", dk={"3": ["2026-11-20"]}, offers=[])))

    def test_the_night_a_film_reaches_homes_is_remembered_and_kept(self):
        gen = self.gen
        with tempfile.TemporaryDirectory() as directory:
            path = str(Path(directory) / "availability.json")
            waiting = film(gen, "tt1", dk={"3": ["2026-11-01"]}, offers=[])
            night1 = gen.Availability(path, "2026-12-08")
            night1.observe([waiting])
            night1.write(path, prune=True)
            self.assertIsNone(json.loads(Path(path).read_text())["titles"]["tt1"]["countries"]["DK"])

            out = film(gen, "tt1", dk={"3": ["2026-11-01"]}, offers=["rent"])
            night2 = gen.Availability(path, "2026-12-09")
            night2.observe([out])
            night2.write(path, prune=True)
            self.assertEqual(json.loads(Path(path).read_text())["titles"]["tt1"]["countries"]["DK"],
                             {"since": "2026-12-09", "seed": False})

            # Leaving the shop later does not make it unavailable again.
            gone = film(gen, "tt1", dk={"3": ["2026-11-01"]}, offers=[])
            night3 = gen.Availability(path, "2026-12-20")
            night3.observe([gone])
            self.assertEqual(night3.country(gone, "DK"), (True, "2026-12-09", ""))

    def test_order_newest_at_home_first_then_not_yet_available(self):
        gen, today = self.gen, "2026-12-09"
        state = gen.Availability("", today)
        just_out = film(gen, "just-out", dk={"3": ["2026-09-24"]}, offers=["buy"])
        months_ago = film(gen, "months-ago", dk={"3": ["2026-03-01"], "4": ["2026-06-01"]}, offers=["flatrate"],
                          votes=50000)
        cinema_only = film(gen, "cinema-only", dk={"3": ["2026-11-20"], "4": ["2026-12-22"]}, offers=[])
        sooner = film(gen, "sooner", dk={"3": ["2026-11-20"], "4": ["2026-12-14"]}, offers=[])
        old = film(gen, "old", release="2020-02-01", dk={"3": ["2020-02-01"]}, offers=[])
        items = [old, cinema_only, months_ago, sooner, just_out]
        state.observe(items)
        items.sort(key=lambda item: state.key(item, ["DK"]))
        self.assertEqual([item["id"] for item in items],
                         ["just-out", "months-ago", "old", "sooner", "cinema-only"])

    def test_a_seed_guess_does_not_creep_forward(self):
        gen = self.gen
        with tempfile.TemporaryDirectory() as directory:
            path = str(Path(directory) / "availability.json")
            item = film(gen, "tt2", release="2026-11-15", dk={"3": ["2026-11-15"]}, offers=["flatrate"])
            first = gen.Availability(path, "2026-12-09")
            first.observe([item])
            first.write(path, prune=True)
            # Cinema + 70 days lies after the first night it was seen: capped there.
            later = gen.Availability(path, "2026-12-30")
            later.observe([item])
            self.assertEqual(later.country(item, "DK"), (True, "2026-12-09", ""))

    def test_a_provider_outage_leaves_the_state_alone(self):
        gen = self.gen
        with tempfile.TemporaryDirectory() as directory:
            path = str(Path(directory) / "availability.json")
            items = [film(gen, f"tt{n}", dk={"3": ["2026-11-01"]}) for n in range(40)]
            for item in items:
                item["home"]["providers_known"] = False
            state = gen.Availability(path, "2026-12-09")
            state.observe(items)
            state.write(path, prune=True)
            self.assertFalse(Path(path).exists())

    def test_stale_entries_are_pruned_only_on_full_runs(self):
        gen = self.gen
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "availability.json"
            path.write_text(json.dumps({"titles": {"tt9": {"first": "2025-01-01", "seen": "2025-01-01",
                                                           "countries": {"DK": None}}}}))
            fresh = film(gen, "tt1", dk={"3": ["2026-11-01"]}, offers=[])
            partial = gen.Availability(str(path), "2026-12-09")
            partial.observe([fresh])
            partial.write(str(path), prune=False)
            self.assertIn("tt9", json.loads(path.read_text())["titles"])
            full = gen.Availability(str(path), "2026-12-09")
            full.observe([fresh])
            full.write(str(path), prune=True)
            self.assertEqual(set(json.loads(path.read_text())["titles"]), {"tt1"})

    def test_preorders_before_the_danish_premiere_do_not_count(self):
        gen, today = self.gen, "2026-12-09"
        now = lambda item: gen.country_now(item["home"], "DK", today)["available"]
        # Out in the US, Danish cinemas next week, pre-order in the shop.
        self.assertFalse(now(film(gen, "dk-soon", release="2026-11-20", dk={"3": ["2026-12-18"]}, offers=["buy"])))
        # Not released anywhere yet.
        self.assertFalse(now(film(gen, "unreleased", release="2027-01-10", offers=["buy"])))

    def test_old_films_stay_old_after_a_rerun(self):
        gen, today = self.gen, "2026-12-09"
        state = gen.Availability("", today)
        rerun = film(gen, "rerun", release="2016-03-01", dk={"3": ["2016-03-01", "2026-11-01"], "6": ["2026-12-01"]},
                     offers=["flatrate"], votes=90000)
        new = film(gen, "new", dk={"3": ["2026-09-24"]}, offers=["buy"], votes=10)
        self.assertFalse(gen.is_recent(rerun["home"], today))
        items = [rerun, new]
        state.observe(items)
        items.sort(key=lambda item: state.key(item, ["DK"]))
        self.assertEqual([item["id"] for item in items], ["new", "rerun"])
        self.assertNotIn("rerun", state.state)

    def test_odd_tmdb_dates_and_a_broken_state_file_do_not_stop_the_build(self):
        gen = self.gen
        self.assertEqual(gen.iso_day("2025-02-29"), "")
        self.assertEqual(gen.iso_day("2020"), "")
        self.assertEqual(gen.iso_day(None), "")
        self.assertEqual(gen.add_days("9999-12-01", 70), "9999-12-31")
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "availability.json"
            path.write_text('{"titles": {"tt1": ')
            state = gen.Availability(str(path), "2026-12-09")
            self.assertEqual(state.state, {})
            undated = film(gen, "undated", release="")
            undated["home"]["release_date"] = ""
            state.observe([undated])
            self.assertEqual(state.key(undated, ["DK"])[0], 0)

    def test_a_row_can_count_the_american_home_release_too(self):
        gen, today = self.gen, "2026-12-09"
        item = film(gen, "us-first", release="2026-10-01", dk={"3": ["2026-10-01"]}, offers=[])
        item["home"]["offers"]["US"] = ["rent"]
        state = gen.Availability("", today)
        state.observe([item])
        self.assertEqual(state.key(item, ["DK"])[0], 1)
        self.assertEqual(state.key(item, ["DK", "US"])[0], 0)


class NuvioCatalogDedupAndQualityTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.gen = load_generator()

    def test_most_voted_uses_vote_count_before_popularity(self):
        gen = self.gen
        self.assertEqual(gen.sort_param("most_voted", "movie"), "vote_count.desc")
        self.assertEqual(gen.sort_param("most_voted", "tv"), "vote_count.desc")
        hyped = {"name": "New Hype", "popularity": 900.0, "imdb_votes": 500, "votes": 100}
        classic = {"name": "Classic", "popularity": 40.0, "imdb_votes": 1_500_000, "votes": 20_000}
        items = [hyped, classic]
        items.sort(key=lambda item: gen.sort_key(item, "most_voted"))
        self.assertEqual([item["name"] for item in items], ["Classic", "New Hype"])

    def test_english_series_excludes_talk_news_and_soap_and_splits_new_from_popular(self):
        gen = self.gen
        cfg = json.loads(CONFIG.read_text())
        series_lib = next(lib for lib in cfg["libraries"] if lib["id"] == "english-series")
        movies_lib = next(lib for lib in cfg["libraries"] if lib["id"] == "english-movies")
        kids_lib = next(lib for lib in cfg["libraries"] if lib["id"] == "kids-movies")

        drama = {"name": "Severance", "language": "en", "countries": ["US"], "genres": ["Drama", "Sci-Fi & Fantasy"], "year": 2022}
        talk = {"name": "The Tonight Show", "language": "en", "countries": ["US"], "genres": ["Comedy", "Talk"], "year": 2014}
        news = {"name": "The Daily Show", "language": "en", "countries": ["US"], "genres": ["Comedy", "News"], "year": 1996}
        soap = {"name": "Coronation Street", "language": "en", "countries": ["GB"], "genres": ["Drama", "Soap"], "year": 1960}

        self.assertTrue(gen.matches_filter(series_lib["match"], drama))
        self.assertFalse(gen.matches_filter(series_lib["match"], talk))
        self.assertFalse(gen.matches_filter(series_lib["match"], news))
        self.assertFalse(gen.matches_filter(series_lib["match"], soap))

        params = gen.base_params(series_lib, series_lib["rows"][0])
        gen.add_filters(params, series_lib["match"], "tv")
        self.assertIn("10767", params.get("without_genres", ""))
        self.assertIn("10763", params.get("without_genres", ""))
        self.assertIn("10766", params.get("without_genres", ""))

        for lib, new_id, pop_id in (
            (movies_lib, "english-movies-new", "english-movies-mest-populre"),
            (series_lib, "english-series-new", "english-series-mest-populre"),
        ):
            new_row = next(r for r in lib["rows"] if r["id"] == new_id)
            pop_row = next(r for r in lib["rows"] if r["id"] == pop_id)
            self.assertGreaterEqual(new_row.get("match", {}).get("year_min", 0), 2024)
            self.assertEqual(pop_row.get("sort"), "most_voted")

        kids_new = next(r for r in kids_lib["rows"] if r["id"] == "kids-movies-new")
        self.assertGreaterEqual(kids_new.get("match", {}).get("year_min", 0), 2022)

        kids_cfg = json.loads((ROOT / "deploy/stremio/config/catalogs-kids.json").read_text())
        for lib_id, row_id in (("kids-film", "kids-film-common-sense"), ("kids-serier", "kids-serier-common-sense")):
            lib = next(l for l in kids_cfg["libraries"] if l["id"] == lib_id)
            row = next(r for r in lib["rows"] if r["id"] == row_id)
            self.assertEqual(row.get("sort"), "most_voted")
