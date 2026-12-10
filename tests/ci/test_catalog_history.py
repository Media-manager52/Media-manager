"""The built-in catalog settings history must list the current files.

internal/stremio/catalog_refresh.go replaces a local copy that equals any
listed version with the current built-in settings; a version missing from
the list would leave unchanged installations behind.
"""
import hashlib
import pathlib
import unittest

CONFIG = pathlib.Path(__file__).resolve().parents[2] / "deploy" / "stremio" / "config"


class CatalogHistoryTest(unittest.TestCase):
    def test_current_built_in_settings_are_listed(self):
        listed = set()
        for line in (CONFIG / "builtin-history.sha256").read_text().splitlines():
            fields = line.split()
            if len(fields) == 2 and not fields[0].startswith("#"):
                listed.add((fields[0], fields[1]))
        for name in ("catalogs.json", "catalogs-kids.json"):
            digest = hashlib.sha256((CONFIG / name).read_bytes()).hexdigest()
            self.assertIn((digest, name), listed, f"append '{digest}  {name}' to deploy/stremio/config/builtin-history.sha256")


if __name__ == "__main__":
    unittest.main()
