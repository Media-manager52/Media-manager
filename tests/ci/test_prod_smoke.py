import importlib.util
import json
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "smoke" / "prod-smoke.py"


def load_prod_smoke():
    spec = importlib.util.spec_from_file_location("prod_smoke", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


class OwnerGetExtractionTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.prod_smoke = load_prod_smoke()

    def test_extracts_only_owner_get_operations(self):
        document = {
            "paths": {
                "/api/v1/owner": {
                    "get": {
                        "operationId": "ownerGet",
                        "summary": "Owner GET",
                        "x-mm-auth": "owner",
                    }
                },
                "/api/v1/player": {"get": {"operationId": "playerGet", "x-mm-auth": "owner_or_player"}},
                "/api/v1/none": {"get": {"operationId": "noneGet", "x-mm-auth": "none"}},
                "/api/v1/write": {"post": {"operationId": "ownerPost", "x-mm-auth": "owner"}},
                "/api/v1/missing-auth": {"get": {"operationId": "missingAuth"}},
            }
        }

        operations = self.prod_smoke.owner_get_operations(document)

        self.assertEqual([operation.path for operation in operations], ["/api/v1/owner"])
        self.assertEqual(operations[0].operation_id, "ownerGet")
        self.assertEqual(operations[0].summary, "Owner GET")

    def test_sorts_paths_and_tolerates_missing_metadata(self):
        document = {
            "paths": {
                "/api/v1/z": {"get": {"x-mm-auth": "owner"}},
                "/api/v1/a": {"get": {"x-mm-auth": "owner", "operationId": "a"}},
                "/api/v1/broken": None,
            }
        }

        operations = self.prod_smoke.owner_get_operations(document)

        self.assertEqual([operation.path for operation in operations], ["/api/v1/a", "/api/v1/z"])
        self.assertEqual(operations[1].operation_id, "")
        self.assertEqual(operations[1].summary, "")

    def test_committed_openapi_contains_owner_get_routes(self):
        document = json.loads((ROOT / "docs" / "reference" / "openapi.json").read_text(encoding="utf-8"))
        paths = {operation.path for operation in self.prod_smoke.owner_get_operations(document)}

        self.assertIn("/api/v1/dashboard", paths)
        self.assertIn("/api/v1/system/info", paths)
        self.assertIn("/api/v1/media/{id}", paths)
        self.assertNotIn("/api/v1/media", paths)
        self.assertTrue(paths)


if __name__ == "__main__":
    unittest.main()
