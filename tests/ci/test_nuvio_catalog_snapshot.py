import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]
GENERATOR = ROOT / "deploy/stremio/scripts/gen_catalog_snapshot.py"
CONFIG = ROOT / "deploy/stremio/config/catalogs.json"


def title(id_, language, genre, *, kind="movie", rating=7):
    return {"id": id_, "type": kind, "name": id_, "language": language,
            "genres": [genre], "imdbRating": rating}


class NuvioCatalogSnapshotTests(unittest.TestCase):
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
