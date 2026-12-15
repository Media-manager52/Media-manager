#!/usr/bin/env python3
"""Read-only production smoke checks for a running Media Manager.

Only HTTP GET requests are issued. The owner token is read from OWNER_TOKEN or
a token file and is never printed or sent to addon/Min side URLs.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
from dataclasses import dataclass
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urljoin
from urllib.request import HTTPRedirectHandler, Request, build_opener

DEFAULT_OPENAPI = Path(__file__).resolve().parents[2] / "docs" / "reference" / "openapi.json"
LOG_FAILURE = re.compile(r"\bERROR\b|\bPANIC\b|panic:")


@dataclass(frozen=True)
class OwnerGetOperation:
    path: str
    operation_id: str
    summary: str


@dataclass(frozen=True)
class HttpResult:
    status: int
    body: bytes
    content_type: str


class _NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class HttpClient:
    def __init__(self, base_url: str, token: str, timeout: float) -> None:
        self.base_url = base_url.rstrip("/")
        self.token = token
        self.timeout = timeout
        self.opener = build_opener(_NoRedirect())

    def get(
        self,
        target: str,
        *,
        owner: bool = False,
        read_body: bool = True,
        accept: str = "application/json, text/plain, */*",
    ) -> HttpResult:
        if target.startswith(("http://", "https://")):
            url = target
        elif target.startswith("//"):
            url = urljoin(self.base_url + "/", target)
        else:
            url = urljoin(self.base_url + "/", target.lstrip("/"))
        headers = {
            "Accept": accept,
            "User-Agent": "media-manager-prod-smoke/1",
        }
        if owner:
            headers["Authorization"] = "Bearer " + self.token
        request = Request(url, headers=headers, method="GET")
        try:
            with self.opener.open(request, timeout=self.timeout) as response:
                body = response.read() if read_body else b""
                return HttpResult(response.status, body, response.headers.get("Content-Type", ""))
        except HTTPError as error:
            try:
                body = error.read(4096) if read_body else b""
            except Exception:
                body = b""
            content_type = error.headers.get("Content-Type", "") if error.headers else ""
            return HttpResult(error.code, body, content_type)
        except (URLError, TimeoutError, OSError):
            return HttpResult(0, b"", "")


class Checks:
    def __init__(self) -> None:
        self.has_failure = False

    @staticmethod
    def _detail(detail: object) -> str:
        text = _one_line(detail)
        if len(text) > 200:
            return text[:197] + "..."
        return text

    def _emit(self, state: str, label: str, detail: object = "") -> None:
        suffix = f" {self._detail(detail)}" if detail not in ("", None) else ""
        print(f"{state} {_one_line(label)}{suffix}")

    def passed(self, label: str, detail: object = "") -> None:
        self._emit("PASS", label, detail)

    def failed(self, label: str, detail: object = "") -> None:
        self.has_failure = True
        self._emit("FAIL", label, detail)

    def skipped(self, label: str, detail: object = "") -> None:
        self._emit("SKIP", label, detail)


def _one_line(value: object) -> str:
    return " ".join(str(value).split())


def _status_text(result: HttpResult) -> str:
    return str(result.status) if result.status else "network error"


def _data_from_result(result: HttpResult) -> object:
    if result.status != 200:
        raise ValueError(f"HTTP {result.status}")
    payload = json.loads(result.body.decode("utf-8"))
    if not isinstance(payload, dict) or "data" not in payload:
        raise ValueError("response has no data envelope")
    return payload["data"]


def _items(value: object) -> list[dict]:
    if isinstance(value, list):
        return [item for item in value if isinstance(item, dict)]
    if isinstance(value, dict):
        for key in (
            "items",
            "entries",
            "rows",
            "backups",
            "requests",
            "integrations",
            "import_lists",
            "profiles",
            "viewers",
        ):
            nested = value.get(key)
            if isinstance(nested, list):
                return [item for item in nested if isinstance(item, dict)]
    return []


def owner_get_operations(document: dict) -> list[OwnerGetOperation]:
    """Return every GET operation whose x-mm-auth is owner, sorted by path."""
    paths = document.get("paths")
    if not isinstance(paths, dict):
        return []
    operations: list[OwnerGetOperation] = []
    for path in sorted(paths):
        item = paths[path]
        if not isinstance(item, dict):
            continue
        operation = item.get("get")
        if not isinstance(operation, dict):
            continue
        if operation.get("x-mm-auth") != "owner":
            continue
        operation_id = operation.get("operationId")
        summary = operation.get("summary")
        operations.append(
            OwnerGetOperation(
                path=path,
                operation_id=operation_id if isinstance(operation_id, str) else "",
                summary=summary if isinstance(summary, str) else "",
            )
        )
    return operations


class SampleResolver:
    def __init__(self, client: HttpClient, prowlarr_import_id: str | None = None) -> None:
        self.client = client
        self.prowlarr_import_id_value = prowlarr_import_id
        self._cache: dict[str, object] = {}
        self._catalog_loaded = False
        self._catalog_profile: str | None = None
        self._catalog_row: str | None = None

    def _data(self, path: str) -> object:
        if path in self._cache:
            return self._cache[path]
        result = self.client.get(path, owner=True)
        data: object = None
        if result.status == 200:
            try:
                data = _data_from_result(result)
            except (ValueError, UnicodeDecodeError):
                data = None
        self._cache[path] = data
        return data

    def _first_id(self, path: str) -> str | None:
        for item in _items(self._data(path)):
            identifier = item.get("id")
            if isinstance(identifier, str) and identifier:
                return identifier
        return None

    def media_id(self) -> str | None:
        return self._first_id("/api/v1/media?limit=1")

    def workflow_id(self) -> str | None:
        for path in (
            "/api/v1/workflows?active=true&limit=1",
            "/api/v1/workflows?active=false&limit=1",
        ):
            identifier = self._first_id(path)
            if identifier:
                return identifier
        return None

    def request_id(self) -> str | None:
        return self._first_id("/api/v1/requests?limit=1")

    def adoption_id(self) -> str | None:
        return self._first_id("/api/v1/adoption?limit=1")

    def import_list_id(self) -> str | None:
        return self._first_id("/api/v1/import-lists")

    def backup_id(self) -> str | None:
        items = _items(self._data("/api/v1/backups"))
        fallback: str | None = None
        for item in items:
            identifier = item.get("id")
            if not isinstance(identifier, str) or not identifier:
                continue
            if fallback is None:
                fallback = identifier
            status = str(item.get("status", "")).lower()
            if item.get("verified") is True or "verified" in status or status in ("complete", "completed"):
                return identifier
        return fallback

    def integration_id(self, kind_prefix: str) -> str | None:
        matches: list[dict] = []
        for item in _items(self._data("/api/v1/settings/integrations")):
            kind = str(item.get("kind", "")).lower()
            identifier = item.get("id")
            if kind_prefix in kind and isinstance(identifier, str) and identifier:
                matches.append(item)
        for item in matches:
            if item.get("enabled") is True:
                return str(item["id"])
        return str(matches[0]["id"]) if matches else None

    def _load_catalog(self) -> None:
        if self._catalog_loaded:
            return
        self._catalog_loaded = True
        profiles = _items(self._data("/api/v1/system/catalogs?summary=true"))
        if not profiles:
            return
        chosen = next((item for item in profiles if item.get("profile") == "main"), profiles[0])
        profile = chosen.get("profile")
        if isinstance(profile, str) and profile:
            self._catalog_profile = profile
        rows = chosen.get("rows")
        if isinstance(rows, list):
            for row in rows:
                if not isinstance(row, dict):
                    continue
                identifier = row.get("id")
                if isinstance(identifier, str) and identifier:
                    self._catalog_row = identifier
                    break

    def catalog_profile(self) -> str | None:
        self._load_catalog()
        return self._catalog_profile

    def catalog_row(self, profile: str | None = None) -> str | None:
        self._load_catalog()
        if profile is not None and profile != self._catalog_profile:
            return None
        return self._catalog_row

    def prowlarr_import_id(self) -> str | None:
        return self.prowlarr_import_id_value


def _resolve_id(template: str, samples: SampleResolver) -> str | None:
    if template.startswith("/api/v1/media/{id}"):
        return samples.media_id()
    if template.startswith("/api/v1/workflows/{id}"):
        return samples.workflow_id()
    if template.startswith("/api/v1/requests/{id}"):
        return samples.request_id()
    if template.startswith("/api/v1/adoption/{id}"):
        return samples.adoption_id()
    if template.startswith("/api/v1/import-lists/{id}"):
        return samples.import_list_id()
    if template.startswith("/api/v1/backups/{id}"):
        return samples.backup_id()
    if template.startswith("/api/v1/imports/prowlarr/{id}"):
        return samples.prowlarr_import_id()
    if template.startswith("/api/v1/settings/integrations/{id}/"):
        if template.endswith("/plex-libraries"):
            return samples.integration_id("plex")
        if template.endswith("/seerr-webhook") or template.endswith("/seerr-routes"):
            return samples.integration_id("seerr")
    return None


def resolve_operation_path(template: str, samples: SampleResolver) -> tuple[str | None, str]:
    resolved: list[str] = []
    profile: str | None = None
    for part in template.split("/"):
        if not part:
            resolved.append("")
            continue
        if part == "{profile}":
            profile = samples.catalog_profile()
            if not profile:
                return None, "no catalog profile"
            resolved.append(quote(profile, safe=""))
        elif part == "{row}":
            row = samples.catalog_row(profile)
            if not row:
                return None, "no catalog row"
            resolved.append(quote(row, safe=""))
        elif part == "{id}":
            identifier = _resolve_id(template, samples)
            if not identifier:
                return None, "no sample id"
            resolved.append(quote(identifier, safe=""))
        elif part.startswith("{") and part.endswith("}"):
            return None, f"unsupported path parameter {part}"
        else:
            resolved.append(part)
    return "/".join(resolved), ""


def _schema_version(value: object) -> str | None:
    if not isinstance(value, dict):
        return None
    for key in ("schema_version", "schemaVersion", "schema_migration", "migration_version", "schema"):
        if key not in value:
            continue
        candidate = value[key]
        if isinstance(candidate, (str, int)) and not isinstance(candidate, bool):
            text = str(candidate).strip()
            if text:
                return text
        if isinstance(candidate, dict):
            for inner_key in ("version", "current", "migration"):
                inner = candidate.get(inner_key)
                if isinstance(inner, (str, int)) and not isinstance(inner, bool) and str(inner).strip():
                    return str(inner).strip()
    for nested in value.values():
        if isinstance(nested, dict):
            found = _schema_version(nested)
            if found:
                return found
    return None


def check_health_ready(checks: Checks, client: HttpClient) -> None:
    result = client.get("/health/ready", read_body=False)
    if result.status == 200:
        checks.passed("health ready", "200")
    else:
        checks.failed("health ready", f"expected 200 got {_status_text(result)}")


def check_schema_version(checks: Checks, client: HttpClient) -> None:
    result = client.get("/api/v1/system/info", owner=True)
    if result.status != 200:
        checks.failed("schema version", f"system info expected 200 got {_status_text(result)}")
        return
    try:
        data = _data_from_result(result)
    except (ValueError, UnicodeDecodeError) as error:
        checks.failed("schema version", f"invalid response: {error}")
        return
    version = _schema_version(data)
    if version is None:
        checks.failed("schema version", "schema version missing in system info")
    else:
        checks.passed("schema version", version)


def check_addon_manifests(checks: Checks, client: HttpClient) -> None:
    result = client.get("/api/v1/settings/stremio", owner=True)
    if result.status != 200:
        detail = f"settings expected 200 got {_status_text(result)}"
        checks.failed("addon manifest main", detail)
        checks.failed("addon manifest kids", detail)
        return
    try:
        settings = _data_from_result(result)
    except (ValueError, UnicodeDecodeError) as error:
        detail = f"invalid settings response: {error}"
        checks.failed("addon manifest main", detail)
        checks.failed("addon manifest kids", detail)
        return
    for label, key in (("addon manifest main", "manifest_url"), ("addon manifest kids", "kids_manifest_url")):
        url = settings.get(key) if isinstance(settings, dict) else None
        if not isinstance(url, str) or not url:
            checks.failed(label, f"{key} missing")
            continue
        manifest_result = client.get(url, owner=False)
        if manifest_result.status != 200:
            checks.failed(label, f"expected 200 got {_status_text(manifest_result)}")
            continue
        try:
            manifest = json.loads(manifest_result.body.decode("utf-8"))
        except (ValueError, UnicodeDecodeError):
            checks.failed(label, "manifest is not JSON")
            continue
        if not isinstance(manifest, dict) or not isinstance(manifest.get("id"), str) or not manifest.get("id"):
            checks.failed(label, "manifest has no id")
        else:
            checks.passed(label, "200")


def check_min_side(checks: Checks, client: HttpClient, viewer_name: str | None) -> None:
    result = client.get("/api/v1/settings/stremio/viewers", owner=True)
    if result.status != 200:
        checks.failed("min side viewer", f"viewers expected 200 got {_status_text(result)}")
        return
    try:
        data = _data_from_result(result)
    except (ValueError, UnicodeDecodeError) as error:
        checks.failed("min side viewer", f"invalid viewers response: {error}")
        return
    viewers = _items(data)
    viewer: dict | None = None
    if viewer_name:
        viewer = next((item for item in viewers if item.get("name") == viewer_name), None)
        if viewer is None:
            checks.failed("min side viewer", f"viewer {viewer_name!r} not found")
            return
    else:
        if not viewers:
            checks.failed("min side viewer", "no viewer configured")
            return
        viewer = viewers[0]
    name = str(viewer.get("name") or "")
    label = "min side viewer" + (f" {name}" if name else "")
    portal_url = viewer.get("portal_url")
    if not isinstance(portal_url, str) or not portal_url:
        checks.failed(label, "portal_url missing")
        return
    side = client.get(
        portal_url,
        owner=False,
        read_body=False,
        accept="text/html,application/xhtml+xml,*/*",
    )
    if side.status == 200:
        checks.passed(label, "200")
    else:
        checks.failed(label, f"expected 200 got {_status_text(side)}")


def check_owner_get_endpoints(
    checks: Checks,
    client: HttpClient,
    operations: list[OwnerGetOperation],
    samples: SampleResolver,
) -> None:
    if not operations:
        checks.failed("owner GET endpoints", "none found in openapi")
        return
    for operation in operations:
        path, reason = resolve_operation_path(operation.path, samples)
        label = f"GET {operation.path}"
        if path is None:
            checks.skipped(label, reason or "no sample")
            continue
        result = client.get(path, owner=True, read_body=False)
        if result.status == 200:
            checks.passed(label, "200")
        else:
            checks.failed(label, f"expected 200 got {_status_text(result)}")


def check_logs(checks: Checks, container: str, since: str) -> None:
    if not container or container.startswith("-"):
        checks.failed("docker logs", "invalid container name")
        return
    try:
        completed = subprocess.run(
            ["docker", "logs", "--since", since, container],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=60,
            check=False,
        )
    except FileNotFoundError:
        checks.failed("docker logs", "docker is not installed")
        return
    except subprocess.TimeoutExpired:
        checks.failed("docker logs", "timed out reading logs")
        return
    except OSError as error:
        checks.failed("docker logs", error)
        return
    if completed.returncode != 0:
        output = _one_line(completed.stdout or "")
        detail = f"exit {completed.returncode}"
        if output:
            detail += f": {output[:160]}"
        checks.failed("docker logs", detail)
        return
    failures = sum(1 for line in (completed.stdout or "").splitlines() if LOG_FAILURE.search(line))
    label = f"logs no ERROR/panic (last {since})"
    if failures:
        checks.failed(label, f"{failures} matching lines")
    else:
        checks.passed(label, "0 matching lines")


def load_openapi(path: Path) -> dict:
    document = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(document, dict):
        raise ValueError("OpenAPI document is not an object")
    return document


def read_owner_token(token_file: str | None) -> str:
    if token_file:
        return Path(token_file).read_text(encoding="utf-8").strip()
    return os.environ.get("OWNER_TOKEN", "").strip()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("container", help="Docker container name to read logs from")
    parser.add_argument(
        "--base-url",
        default=os.environ.get("MEDIA_MANAGER_BASE_URL", "http://127.0.0.1:8080"),
        help="Media Manager base URL (default: MEDIA_MANAGER_BASE_URL or http://127.0.0.1:8080)",
    )
    parser.add_argument("--token-file", help="File containing OWNER_TOKEN (default: OWNER_TOKEN env var)")
    parser.add_argument("--openapi", type=Path, default=DEFAULT_OPENAPI)
    parser.add_argument("--viewer", help="Viewer name for the Min side check (default: first viewer)")
    parser.add_argument("--timeout", type=float, default=15.0)
    parser.add_argument("--log-since", default="30m")
    parser.add_argument("--prowlarr-import-id", help="Sample Prowlarr import id for /api/v1/imports/prowlarr/{id}")
    args = parser.parse_args(argv)

    checks = Checks()
    try:
        token = read_owner_token(args.token_file)
    except OSError as error:
        checks.failed("owner token", error)
        return 1
    if not token:
        checks.failed("owner token", "set OWNER_TOKEN or pass --token-file")
        return 1
    try:
        document = load_openapi(args.openapi)
    except (OSError, ValueError) as error:
        checks.failed("openapi", f"could not read {args.openapi.name}: {error}")
        return 1

    operations = owner_get_operations(document)
    client = HttpClient(args.base_url, token, args.timeout)

    check_health_ready(checks, client)
    check_schema_version(checks, client)
    check_addon_manifests(checks, client)
    check_min_side(checks, client, args.viewer)
    samples = SampleResolver(client, args.prowlarr_import_id)
    check_owner_get_endpoints(checks, client, operations, samples)
    check_logs(checks, args.container, args.log_since)

    return 1 if checks.has_failure else 0


if __name__ == "__main__":
    raise SystemExit(main())
