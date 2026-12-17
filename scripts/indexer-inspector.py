#!/usr/bin/env python3
"""Read-only Newznab indexer API inspector for Media Manager.

This is a bounded diagnostic helper. It only performs query-class requests
(CAPS, search, details, NFO). It never requests an NZB, never uploads or
changes Media Manager state, and never prints credentials.

It reads provider configuration from Media Manager's read-only API
(http://127.0.0.1:28082 by default) and resolves credentials from an
environment variable or a dotenv file. Integrations whose secret_ref is
`sealed:...` cannot be resolved here; pass `--key-env NAME` with a temporary
key in the process environment if you need to test one.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

DEFAULT_MM_API = "http://127.0.0.1:28082"
DEFAULT_ENV_FILE = ".env.integrations"
USER_AGENT = "MediaManager/1"
MIN_INTERVAL = 3.0
TIMEOUT = 20.0
MAX_RESPONSE = 16 << 20
MAX_NFO = 1 << 20


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


@dataclass
class Provider:
    name: str
    kind: str
    enabled: bool
    secret_ref: str
    config: dict[str, Any]
    indexer: dict[str, Any] = field(default_factory=dict)

    @property
    def base_url(self) -> str:
        return str(self.config.get("base_url") or "")

    @property
    def hostname(self) -> str:
        return (urllib.parse.urlparse(self.base_url).hostname or "").lower()


@dataclass
class RequestLog:
    calls: list[dict[str, Any]] = field(default_factory=list)
    last_at: float = 0.0

    def note(self, purpose: str, url: str, params: dict[str, str], status: Any, bytes_read: int | None = None, error: str | None = None) -> None:
        # Record parameter names only; never values (they may contain credentials).
        entry: dict[str, Any] = {
            "purpose": purpose,
            "origin": f"{urllib.parse.urlparse(url).scheme}://{urllib.parse.urlparse(url).netloc}",
            "path": urllib.parse.urlparse(url).path,
            "param_names": sorted(params),
            "status": status,
        }
        if bytes_read is not None:
            entry["bytes"] = bytes_read
        if error:
            entry["error"] = error
        self.calls.append(entry)


def redact(text: str, secrets: list[str]) -> str:
    out = text
    for secret in secrets:
        if not secret:
            continue
        variants = {secret, urllib.parse.quote(secret, safe=""), urllib.parse.quote_plus(secret)}
        for variant in list(variants):
            current = variant
            for _ in range(4):
                variants.add(current)
                current = urllib.parse.quote(current, safe="")
        for variant in sorted(variants, key=len, reverse=True):
            out = out.replace(variant, "[redacted]")
    return out


def load_env_file(path: str, needed: str | None = None) -> dict[str, str]:
    values: dict[str, str] = {}
    p = Path(path)
    if not p.is_file():
        return values
    for line in p.read_text(errors="replace").splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        key = key.strip()
        if needed and key != needed:
            continue
        value = value.strip()
        if len(value) >= 2 and value[0] == value[-1] and value[0] in ("'", '"'):
            value = value[1:-1]
        values[key] = value
    return values


def mm_get(api: str, path: str) -> Any:
    req = urllib.request.Request(api.rstrip("/") + path, headers={"Accept": "application/json"})
    with urllib.request.urlopen(req, timeout=10) as response:
        return json.loads(response.read().decode("utf-8"))["data"]


def load_providers(api: str) -> tuple[list[Provider], list[dict[str, Any]]]:
    sources = mm_get(api, "/api/v1/sources")
    indexers = mm_get(api, "/api/v1/indexers")
    usage_by_name = {row.get("name"): row for row in indexers if isinstance(row, dict)}
    providers = []
    for row in sources:
        if row.get("kind") not in ("newznab", "oldboys"):
            continue
        name = row.get("name") or ""
        providers.append(Provider(
            name=name,
            kind=row.get("kind") or "",
            enabled=bool(row.get("enabled")),
            secret_ref=str(row.get("secret_ref") or ""),
            config=row.get("config") or {},
            indexer=usage_by_name.get(name, {}),
        ))
    return providers, indexers


def find_provider(providers: list[Provider], name: str) -> Provider | None:
    for candidate in providers:
        if candidate.name == name:
            return candidate
    lowered = name.lower()
    matches = [candidate for candidate in providers if lowered in candidate.name.lower()]
    if len(matches) == 1:
        return matches[0]
    return None


def resolve_key(provider: Provider | None, key_env: str | None, key_file: str | None, env_file: str) -> tuple[str, str]:
    """Return (key, description) without printing the key."""
    if key_file:
        value = Path(key_file).read_text(errors="replace").strip()
        if not value:
            raise SystemExit("key file is empty")
        return value, f"key file {key_file}"
    if key_env:
        if key_env in os.environ and os.environ[key_env]:
            return os.environ[key_env], f"environment variable {key_env}"
        loaded = load_env_file(env_file, key_env) if env_file else {}
        if loaded.get(key_env):
            return loaded[key_env], f"{env_file}:{key_env}"
        raise SystemExit(f"{key_env} was not found in the environment or env file {env_file!r}")
    if provider is None:
        raise SystemExit("pass --provider or --key-env/--key-file")
    ref = provider.secret_ref
    if not ref or ref.startswith("sealed:"):
        raise SystemExit(
            f"{provider.name} uses a sealed credential that this inspector cannot read. "
            "Pass --key-env NAME or --key-file PATH with a temporary key to test it."
        )
    if ref in os.environ and os.environ[ref]:
        return os.environ[ref], f"environment variable {ref}"
    loaded = load_env_file(env_file, ref) if env_file else {}
    if loaded.get(ref):
        return loaded[ref], f"{env_file}:{ref}"
    raise SystemExit(f"credential variable {ref} was not found in the environment or env file {env_file!r}")


def newznab_get(
    base_url: str,
    key: str,
    params: dict[str, str],
    purpose: str,
    log: RequestLog,
    delay: float,
    max_requests: int,
    secrets: list[str],
    allow_http: bool = False,
    limit_bytes: int = MAX_RESPONSE,
) -> tuple[int | None, bytes, dict[str, str], str | None]:
    if len(log.calls) >= max_requests:
        raise SystemExit(f"request ceiling reached ({max_requests}); stopping safely")
    parsed_base = urllib.parse.urlparse(base_url)
    if parsed_base.scheme not in ("https", "http") or (parsed_base.scheme == "http" and not allow_http):
        raise SystemExit("only HTTPS endpoints are allowed (pass --allow-http for a deliberate private HTTP test)")
    wait = log.last_at + delay - time.monotonic()
    if wait > 0:
        time.sleep(wait)
    query = {"apikey": key, "o": "xml"}
    query.update({k: v for k, v in params.items() if v not in (None, "")})
    url = base_url + "?" + urllib.parse.urlencode(query)
    req = urllib.request.Request(url, headers={
        "Accept": "application/xml, application/rss+xml, text/plain;q=0.8, text/html;q=0.7",
        "User-Agent": USER_AGENT,
    })
    opener = urllib.request.build_opener(NoRedirect)
    status = None
    headers: dict[str, str] = {}
    body = b""
    error = None
    try:
        with opener.open(req, timeout=TIMEOUT) as response:
            status = response.status
            headers = {k.lower(): v for k, v in response.headers.items()}
            body = response.read(limit_bytes + 1)
    except urllib.error.HTTPError as exc:
        status = exc.code
        headers = {k.lower(): v for k, v in (exc.headers or {}).items()}
        body = exc.read(min(limit_bytes, 1 << 20))
        error = f"HTTP {exc.code}"
    except Exception as exc:  # noqa: BLE001 - diagnostic surface
        error = f"{type(exc).__name__}: {str(exc).splitlines()[0][:200]}"
    log.last_at = time.monotonic()
    log.note(purpose, url, query, status, len(body) if body else None, error)
    if len(body) > limit_bytes:
        body = body[:limit_bytes]
        error = error or "response exceeded size limit (truncated)"
    # Ensure no secret is ever returned in headers used by callers.
    return status, body, headers, error


def parse_error(body: bytes, secrets: list[str]) -> dict[str, str] | None:
    try:
        root = ET.fromstring(body)
    except ET.ParseError:
        return None
    node = root if root.tag.lower() == "error" else root.find(".//error")
    if node is None:
        return None
    return {
        "code": node.attrib.get("code", ""),
        "description": redact(node.attrib.get("description", ""), secrets)[:300],
    }


def parse_caps(body: bytes) -> dict[str, Any]:
    root = ET.fromstring(body)
    result: dict[str, Any] = {"server": {}, "modes": [], "limits": {}, "category_roots": []}
    server = root.find(".//server")
    if server is not None:
        result["server"] = {k: server.attrib.get(k, "") for k in ("title", "version", "strapline", "email", "url") if k in server.attrib}
    searching = root.find(".//searching")
    if searching is not None:
        for child in list(searching):
            mode = child.tag
            params = sorted({p.strip() for p in (child.attrib.get("supportedParams") or "").split(",") if p.strip()})
            result["modes"].append({
                "mode": mode,
                "available": child.attrib.get("available", ""),
                "supported_params": params,
            })
    limits = root.find(".//limits")
    if limits is not None:
        result["limits"] = {k: limits.attrib.get(k, "") for k in ("max", "default")}
    categories = root.find(".//categories")
    if categories is not None:
        for cat in categories.findall("category"):
            result["category_roots"].append({"id": cat.attrib.get("id", ""), "name": cat.attrib.get("name", "")})
    return result


def parse_search(body: bytes, secrets: list[str]) -> dict[str, Any]:
    root = ET.fromstring(body)
    response: dict[str, Any] = {"items": [], "total": None, "api_limits": None, "error": None}
    node = root if root.tag.lower() == "error" else root.find(".//error")
    if node is not None:
        response["error"] = {
            "code": node.attrib.get("code", ""),
            "description": redact(node.attrib.get("description", ""), secrets)[:300],
        }
        return response
    resp = root.find(".//response")
    if resp is not None:
        response["total"] = resp.attrib.get("total")
    lim = None
    for elem in root.iter():
        if elem.tag.lower().endswith("apilimits"):
            lim = dict(elem.attrib)
            break
    response["api_limits"] = lim
    for item in root.findall(".//item"):
        fields = []
        for attr in item:
            if attr.tag.lower().endswith("attr"):
                fields.append({"name": attr.attrib.get("name", ""), "value": redact(attr.attrib.get("value", ""), secrets)[:400]})
        cats = [redact(c.text or "", secrets).strip() for c in item.findall("category") if (c.text or "").strip()]
        title = redact((item.findtext("title") or "").strip(), secrets)
        guid = redact((item.findtext("guid") or "").strip(), secrets)
        link = redact((item.findtext("link") or "").strip(), secrets)
        # Keep the locator shape without credentials or query values.
        parsed_link = urllib.parse.urlparse(link)
        link_shape = f"{parsed_link.scheme}://{parsed_link.netloc}{parsed_link.path}" if parsed_link.scheme else ""
        response["items"].append({
            "title": title,
            "guid": guid,
            "link_shape": link_shape,
            "categories": cats,
            "pub_date": (item.findtext("pubDate") or "").strip(),
            "attrs": fields,
        })
    return response


def attr_map(item: dict[str, Any]) -> dict[str, list[str]]:
    out: dict[str, list[str]] = {}
    for field in item.get("attrs", []):
        out.setdefault(field["name"].lower(), []).append(field["value"])
    return out


def retrieval_id(guid: str, base_url: str, provider_kind: str = "newznab") -> str | None:
    value = (guid or "").strip()
    if not value:
        return None
    if re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._~-]{0,199}", value):
        return value
    parsed = urllib.parse.urlparse(value)
    base = urllib.parse.urlparse(base_url)
    if parsed.scheme and parsed.netloc and (parsed.netloc.lower() == base.netloc.lower()):
        match = re.search(r"/details/([A-Za-z0-9][A-Za-z0-9._~-]{0,199})/?$", parsed.path)
        if match:
            return match.group(1)
    return None


def info_link(item: dict[str, Any]) -> urllib.parse.ParseResult | None:
    attrs = attr_map(item)
    for value in attrs.get("info", []):
        parsed = urllib.parse.urlparse(value)
        if parsed.scheme in ("http", "https") and parsed.netloc:
            return parsed
    return None


def supports_omg_nfo(base_url: str) -> bool:
    p = urllib.parse.urlparse(base_url)
    return (p.scheme == "https" and (p.hostname or "").lower() == "api.omgwtfnzbs.org"
            and p.port in (None, 443) and p.path.rstrip("/") == "/api" and not p.query)


def nfo_plan(item: dict[str, Any], retrieval: str | None, base_url: str) -> tuple[str, str, bool] | None:
    """Return (function, id, raw) or None when no NFO is advertised/served."""
    p = urllib.parse.urlparse(base_url)
    host = (p.hostname or "").lower()
    path = p.path.rstrip("/")
    if host == "treasure-maps.com" and path == "/api" and p.port in (None, 443) and p.scheme == "https" and not p.query:
        return None
    if host == "api.omgwtfnzbs.org" and path == "/api" and p.scheme == "https" and p.port in (None, 443) and not p.query:
        if retrieval:
            return ("getnfo", retrieval, True)
    attrs = attr_map(item)
    info = info_link(item)
    if info is not None:
        if info.scheme.lower() == p.scheme.lower() and info.netloc.lower() == p.netloc.lower() and info.path.rstrip("/") == path:
            query = urllib.parse.parse_qs(info.query)
            function = (query.get("t") or [""])[0].lower()
            ident = (query.get("id") or [""])[0]
            if function in ("getnfo", "info") and retrieval and ident == retrieval:
                return (function, retrieval, function == "getnfo")
    if any(v.strip().lower() in ("1", "yes") for v in attrs.get("nfo", [])) and retrieval:
        return ("getnfo", retrieval, True)
    return None


MEDIA_SECTIONS = {"general", "video", "audio", "text", "menu", "chapters"}
LANG_HINTS = {
    "danish": "da", "dansk": "da", "danske": "da", "dk": "da", "dan": "da", "da": "da",
    "english": "en", "engelsk": "en", "eng": "en", "en": "en",
    "swedish": "sv", "svensk": "sv", "swe": "sv", "sv": "sv",
    "norwegian": "no", "norsk": "no", "nor": "no", "nb": "no", "nn": "no",
    "finnish": "fi", "finsk": "fi", "fin": "fi", "fi": "fi",
    "german": "de", "tysk": "de", "deu": "de", "ger": "de", "de": "de",
    "french": "fr", "fransk": "fr", "fra": "fr", "fre": "fr", "fr": "fr",
    "spanish": "es", "spa": "es", "es": "es", "italian": "it", "ita": "it", "it": "it",
    "dutch": "nl", "flemish": "nl", "nld": "nl", "dut": "nl", "nl": "nl",
    "polish": "pl", "pol": "pl", "pl": "pl", "portuguese": "pt", "por": "pt", "pt": "pt",
    "none": "none", "n/a": "none", "-": "none", "ingen": "none",
}


def nfo_text(body: bytes) -> str:
    text = body.decode("utf-8", errors="replace")
    trimmed = text.lstrip()
    lower = trimmed.lower()
    if lower.startswith("<?xml") or lower.startswith("<rss") or lower.startswith("<error"):
        try:
            root = ET.fromstring(body)
        except ET.ParseError:
            return text
        if root.tag.lower() == "error":
            return ""
        items = root.findall(".//item")
        if len(items) != 1:
            return ""
        text = "".join(items[0].find("description").itertext()) if items[0].find("description") is not None else ""
    if re.search(r"<br\s*/?>", text, re.I) or "&nbsp;" in text or "&amp;" in text or "&#" in text or text.lstrip().lower().startswith("<pre"):
        text = re.sub(r"<br\s*/?>", "\n", text, flags=re.I)
        text = re.sub(r"<[^>]{0,200}>", "", text)
        import html as html_module
        text = html_module.unescape(text)
    text = re.sub(r"\[/?[a-z*]{1,10}(?:=[^\]]{0,100})?\]", "", text, flags=re.I)
    return text.replace("\r\n", "\n").replace("\r", "\n")


def parse_nfo(body: bytes, secrets: list[str]) -> dict[str, Any]:
    text = nfo_text(body)
    if not text:
        return {"kind": "not-nfo", "excerpt": "", "media_info": {}, "languages": {}}
    lines = [line.strip() for line in text.splitlines()]
    media: dict[str, list[str]] = {}
    section = ""
    subtitle_langs: set[str] = set()
    audio_langs: set[str] = set()
    audio_mentions: set[str] = set()
    snippet = redact("\n".join(lines[:12]), secrets)[:900]
    heading = re.compile(r"^(general|video|audio|text|menu|chapters?)(?:\s*#\s*\d+)?$", re.I)
    scene_subs = re.compile(r"(?:^|[^a-z])(?:subtitles?|subtitle\(s\)|subs|subtitle languages|undertekster|tekster)[\s._]*[:=]\s*(.*)$", re.I)
    scene_audio = re.compile(r"(?:^|[^a-z])(?:audio|lyd)[\s._]*[:=]\s*(.*)$", re.I)

    def langs_in(value: str) -> list[str]:
        found = []
        cleaned = re.sub(r"\([^)]{0,40}\)", " ", value)
        for word in re.findall(r"[A-Za-zÆØÅæøå]+", cleaned):
            mapped = LANG_HINTS.get(word.lower())
            if mapped and mapped != "none" and mapped not in found:
                found.append(mapped)
        return found

    for raw_line in lines:
        line = raw_line.strip(" \t│█▓░▄▀■□<>[]:=-")
        if not line:
            continue
        m = heading.match(line)
        if m:
            section = m.group(1).lower()
            continue
        if ":" in line:
            key, value = line.split(":", 1)
            key_clean = re.sub(r"[^a-z() ]", "", key.strip().lower())
            value = value.strip()
            if key_clean == "language":
                if section == "text":
                    subtitle_langs.update(langs_in(value))
                    media.setdefault("text_language", []).append(value)
                elif section == "audio":
                    audio_langs.update(langs_in(value))
                    media.setdefault("audio_language", []).append(value)
            elif key_clean == "format":
                if section == "video":
                    media.setdefault("video_format", []).append(value)
                elif section == "audio":
                    media.setdefault("audio_format", []).append(value)
                elif section == "general":
                    media.setdefault("container", []).append(value)
            elif key_clean in ("channel(s)", "channels") and section == "audio":
                media.setdefault("audio_channels", []).append(value)
            elif key_clean == "frame rate" and section == "video":
                media.setdefault("frame_rate", []).append(value)
            elif key_clean == "duration" and section == "general":
                media.setdefault("duration", []).append(value)
            elif key_clean == "hdr format" and section == "video":
                media.setdefault("hdr", []).append(value)
        m = scene_subs.search(line)
        if m:
            subtitle_langs.update(langs_in(m.group(1)))
        if not section:
            m = scene_audio.search(line)
            if m:
                audio_mentions.update(langs_in(m.group(1)))
    return {
        "kind": "nfo",
        "excerpt": snippet,
        "media_info": {k: v[:5] for k, v in sorted(media.items())},
        "languages": {
            "subtitle_languages": sorted(subtitle_langs),
            "audio_languages": sorted(audio_langs),
            "audio_mentions": sorted(audio_mentions),
        },
        "has_media_info": bool(media),
    }


def summarize_item(item: dict[str, Any]) -> dict[str, Any]:
    attrs = attr_map(item)
    keys = sorted(attrs)
    media_attr_names = [k for k in ("resolution", "video", "videocodec", "audio", "language", "subs", "subtitles",
                                    "subtitle_language", "framerate", "fps", "hdr", "dynamicrange", "container",
                                    "format", "audiochannels", "channels", "duration", "runtime") if k in attrs]
    identity_names = [k for k in ("imdbid", "imdb", "tmdbid", "tmdb", "tvdbid", "tvdb", "tvmazeid", "rageid",
                                  "season", "episode", "year") if k in attrs]
    flags = [k for k in ("info", "nfo", "password", "group", "size", "files", "grabs", "comments", "usenetdate") if k in attrs]
    return {
        "title": item.get("title", ""),
        "guid": item.get("guid", ""),
        "categories": item.get("categories", []),
        "attr_names": keys,
        "media_info_attrs": {k: attrs[k] for k in media_attr_names},
        "identity_attrs": {k: attrs[k] for k in identity_names},
        "flags": {k: attrs[k] for k in flags},
    }


def build_search_params(args: argparse.Namespace, provider: Provider | None) -> tuple[str, dict[str, str], list[int], bool, str]:
    config = provider.config if provider else {}
    dialects = config.get("search_dialects") or {}
    if args.newest:
        return "search", {}, [2000, 5000], True, "newest uploads"
    kind = args.kind
    if kind == "auto":
        if args.mode in ("movie", "movie-search"):
            kind = "movie"
        elif args.mode in ("tvsearch", "tv-search") or args.season is not None or args.episode is not None:
            kind = "series"
        else:
            kind = "movie"
    dialect_key = "movie" if kind == "movie" else "series"
    dialect = (dialects.get(dialect_key) or {}) if isinstance(dialects, dict) else {}
    mode = args.mode or dialect.get("mode") or ("movie" if kind == "movie" else "tvsearch")
    supported = set(dialect.get("params") or []) if dialect else set()
    def add(params: dict[str, str], name: str, value: Any) -> None:
        if value in (None, ""):
            return
        if supported and name not in supported:
            return
        params[name] = str(value)
    params: dict[str, str] = {}
    title = args.query.strip() if args.query else ""
    if title:
        # Mirror Media Manager's scene spelling for the common Nordic letters.
        spelled = (title.replace("æ", "ae").replace("Æ", "Ae").replace("ø", "oe").replace("Ø", "Oe")
                   .replace("å", "aa").replace("Å", "Aa").replace("é", "e").replace("É", "E"))
        spelled = re.sub(r"[^A-Za-z0-9]+", " ", spelled).strip()
        add(params, "q", spelled or title)
    add(params, "imdbid", (args.imdb or "").lower().removeprefix("tt"))
    add(params, "tmdbid", args.tmdb)
    add(params, "tvdbid", args.tvdb)
    add(params, "season", args.season)
    add(params, "ep", args.episode)
    add(params, "year", args.year)
    categories = args.categories
    if categories is None:
        if config.get("categories"):
            categories = [int(c) for c in config["categories"]]
        else:
            categories = [2000] if kind == "movie" else [5000] if kind == "series" else [2000, 5000]
    extended = True if args.extended is None else args.extended
    return mode, params, categories, extended, kind


def cmd_list(args: argparse.Namespace) -> int:
    providers, indexers = load_providers(args.mm_api)
    rows = []
    for p in providers:
        config = p.config
        dialects = config.get("search_dialects") or {}
        rows.append({
            "name": p.name,
            "kind": p.kind,
            "enabled": p.enabled,
            "secret": "sealed" if p.secret_ref.startswith("sealed:") else p.secret_ref,
            "base_url": p.base_url,
            "movie_dialect": dialects.get("movie"),
            "series_dialect": dialects.get("series"),
            "page_limit": config.get("page_limit"),
            "budget": p.indexer.get("budget") if p.indexer else None,
            "new_uploads": (p.indexer.get("new_uploads") if p.indexer else None),
        })
    if args.json:
        print(json.dumps(rows, indent=2, ensure_ascii=False))
    else:
        for row in rows:
            print(f"{row['name']} [{row['kind']}] enabled={row['enabled']} key={row['secret']} base={row['base_url']}")
            print(f"  movie={row['movie_dialect']}")
            print(f"  series={row['series_dialect']}")
    return 0


def cmd_inspect(args: argparse.Namespace) -> int:
    if args.command == "newest":
        args.newest = True
    if args.command == "discover":
        args.caps = True
        args.details = True
        args.nfo = True
        if not args.query:
            args.newest = True
    providers, _ = load_providers(args.mm_api) if args.provider else ([], [])
    provider = find_provider(providers, args.provider) if args.provider else None
    if args.provider and provider is None:
        raise SystemExit(f"provider not found or ambiguous: {args.provider}")
    if provider is None:
        if not args.base_url:
            raise SystemExit("pass --provider NAME or --base-url URL")
        provider = Provider(name=args.name or "standalone", kind="newznab", enabled=True, secret_ref="", config={"base_url": args.base_url})
    if provider.kind != "newznab":
        raise SystemExit(f"this inspector supports Newznab providers; {provider.name} is {provider.kind}")
    key, key_source = resolve_key(provider, args.key_env, args.key_file, args.env_file)
    secrets = [key]
    log = RequestLog()
    result: dict[str, Any] = {
        "provider": {"name": provider.name, "base_url": provider.base_url, "key_source": key_source},
        "requests": log.calls,
    }
    allowed = bool(provider.config.get("allow_http")) or args.allow_http

    if args.caps or args.command == "caps":
        status, body, _, err = newznab_get(provider.base_url, key, {"t": "caps"}, "caps", log, args.delay, args.max_requests, secrets, allowed)
        if err:
            result["caps"] = {"status": status, "error": err}
        elif status and 200 <= status < 300:
            try:
                result["caps"] = parse_caps(body)
            except ET.ParseError as exc:
                result["caps"] = {"status": status, "error": f"malformed XML: {exc}"}
        else:
            result["caps"] = {"status": status, "error": parse_error(body, secrets) or err}

    if args.command in ("inspect", "search", "newest", "discover") and not args.caps_only:
        mode, params, categories, extended, kind = build_search_params(args, provider)
        if not params.get("q") and not args.newest and mode != "search":
            raise SystemExit("pass --query (or --newest for the newest-uploads request)")
        search_params = {"t": mode}
        search_params.update(params)
        if categories:
            search_params["cat"] = ",".join(str(c) for c in categories)
        search_params["limit"] = str(args.limit)
        if extended:
            search_params["extended"] = "1"
        status, body, headers, err = newznab_get(provider.base_url, key, search_params, f"search({mode})", log, args.delay, args.max_requests, secrets, allowed)
        search_result: dict[str, Any] = {"request_shape": {
            "mode": mode, "kind": kind, "param_names": sorted(["t", "apikey", "o"] + list(search_params)),
            "categories": categories, "limit": args.limit, "extended": extended,
        }}
        if err:
            search_result["error"] = err
        else:
            error = parse_error(body, secrets)
            if error:
                search_result["error"] = error
            else:
                try:
                    parsed = parse_search(body, secrets)
                    search_result.update(parsed)
                except ET.ParseError as exc:
                    search_result["error"] = f"malformed XML: {exc}; preview={redact(body[:300].decode('utf-8', 'replace'), secrets)!r}"
        result["search"] = search_result
        items = search_result.get("items") or []
        if items:
            result["first_item"] = summarize_item(items[0])
            first = items[0]
            native = None
            for candidate in attr_map(first).get("guid", []):
                if re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._~-]{0,199}", candidate):
                    native = candidate
                    break
            if native is None:
                native = retrieval_id(first.get("guid", ""), provider.base_url)
            result["retrieval_id"] = native
            if args.details:
                if not native:
                    result["details"] = {"skipped": "no safe native retrieval id in guid"}
                else:
                    d_status, d_body, _, d_err = newznab_get(provider.base_url, key, {"t": "details", "id": native}, "details", log, args.delay, args.max_requests, secrets, allowed)
                    detail: dict[str, Any] = {"status": d_status}
                    if d_err:
                        detail["error"] = d_err
                    else:
                        d_error = parse_error(d_body, secrets)
                        if d_error:
                            detail["error"] = d_error
                        else:
                            try:
                                parsed_detail = parse_search(d_body, secrets)
                                detail["error"] = parsed_detail.get("error")
                                detail["items"] = []
                                for item in parsed_detail.get("items", []):
                                    detail["items"].append(summarize_item(item))
                            except ET.ParseError as exc:
                                detail["error"] = f"malformed XML: {exc}"
                    result["details"] = detail
            if args.nfo:
                plan = nfo_plan(first, native, provider.base_url)
                if plan is None:
                    result["nfo"] = {"skipped": "no NFO advertised/served for this release (or known unsupported endpoint)"}
                else:
                    function, ident, raw = plan
                    nfo_params = {"t": function, "id": ident}
                    if raw:
                        nfo_params["raw"] = "1"
                    n_status, n_body, n_headers, n_err = newznab_get(provider.base_url, key, nfo_params, f"nfo({function})", log, args.delay, args.max_requests, secrets, allowed, limit_bytes=MAX_NFO)
                    nfo_result: dict[str, Any] = {"status": n_status, "request_function": function, "raw": raw}
                    if n_err:
                        nfo_result["error"] = n_err
                    else:
                        n_error = parse_error(n_body, secrets)
                        if n_error:
                            nfo_result["error"] = n_error
                        else:
                            nfo_result["content_type"] = redact(n_headers.get("content-type", ""), secrets)
                            nfo_result.update(parse_nfo(n_body, secrets))
                            if args.show_raw:
                                nfo_result["body_preview"] = redact(n_body[:2000].decode("utf-8", "replace"), secrets)
                    result["nfo"] = nfo_result
    result["request_count"] = len(log.calls)
    if args.json:
        print(json.dumps(result, indent=2, ensure_ascii=False))
    else:
        print(f"Provider: {provider.name} ({provider.base_url})")
        print(f"Credential: {key_source}")
        if "caps" in result:
            print("CAPS:", json.dumps(result["caps"], ensure_ascii=False))
        if "search" in result:
            search = result["search"]
            print("Search shape:", json.dumps(search.get("request_shape"), ensure_ascii=False))
            if search.get("error"):
                print("Search error:", json.dumps(search["error"], ensure_ascii=False))
            else:
                print(f"Items: {len(search.get('items') or [])} total={search.get('total')} api_limits={search.get('api_limits')}")
                for index, item in enumerate((search.get("items") or [])[:args.limit]):
                    summary = summarize_item(item)
                    print(f"  [{index}] {summary['title']}")
                    print(f"      media_attrs={summary['media_info_attrs']}")
                    print(f"      identity_attrs={summary['identity_attrs']} flags={summary['flags']}")
                    if args.show_raw:
                        print(f"      all_attrs={item.get('attrs')}")
        if "first_item" in result and args.show_fields:
            print("First item summary:", json.dumps(result["first_item"], ensure_ascii=False))
            if result.get("retrieval_id"):
                print("Retrieval id:", result["retrieval_id"])
        if "details" in result:
            print("Details:", json.dumps(result["details"], ensure_ascii=False))
        if "nfo" in result:
            print("NFO:", json.dumps(result["nfo"], ensure_ascii=False))
        print(f"Requests made: {len(log.calls)} ({', '.join(c['purpose'] for c in log.calls)})")
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--mm-api", default=DEFAULT_MM_API, help="Media Manager read-only API (default %(default)s)")
    parser.add_argument("--env-file", default=DEFAULT_ENV_FILE, help="dotenv file used to resolve env-reference keys")
    sub = parser.add_subparsers(dest="command", required=True)

    list_parser = sub.add_parser("list", help="List configured indexer integrations from Media Manager (no network calls)")
    list_parser.add_argument("--json", action="store_true")
    list_parser.set_defaults(func=cmd_list)

    for name, help_text in (("inspect", "Run one bounded search and optionally details/NFO"),
                            ("discover", "CAPS + one bounded search + details + advertised NFO (API discovery)"),
                            ("search", "Run one bounded search"),
                            ("newest", "Run the newest-uploads request"),
                            ("caps", "Fetch CAPS only")):
        p = sub.add_parser(name, help=help_text)
        p.add_argument("--provider", help="Configured provider name (exact or unique substring)")
        p.add_argument("--base-url", help="Standalone Newznab API base URL")
        p.add_argument("--name", help="Display name for a standalone provider")
        p.add_argument("--key-env", help="Environment variable holding the API key")
        p.add_argument("--key-file", help="File containing the API key")
        p.add_argument("--caps", action="store_true", help="Also fetch CAPS")
        p.add_argument("--caps-only", action="store_true", help="Do not run the search")
        p.add_argument("--newest", action="store_true", help="Use t=search with cat=2000,5000 and no q")
        p.add_argument("--kind", choices=("auto", "movie", "series"), default="auto")
        p.add_argument("--mode", help="Newznab mode override (search, movie, tvsearch)")
        p.add_argument("--query", "-q", help="Search title")
        p.add_argument("--season", type=int)
        p.add_argument("--episode", type=int)
        p.add_argument("--year", type=int)
        p.add_argument("--imdb", help="IMDb id (tt... or numeric)")
        p.add_argument("--tmdb", help="TMDB id")
        p.add_argument("--tvdb", help="TVDB id")
        p.add_argument("--limit", type=int, default=5, help="Page size / number of items to show (default 5)")
        p.add_argument("--categories", help="Comma-separated Newznab category ids (override)")
        p.add_argument("--extended", dest="extended", action="store_true", default=None, help="Send extended=1 (default true)")
        p.add_argument("--no-extended", dest="extended", action="store_false", help="Do not send extended=1")
        p.add_argument("--details", action="store_true", help="Fetch t=details for the first result")
        p.add_argument("--nfo", action="store_true", help="Fetch the NFO for the first result using known provider rules")
        p.add_argument("--show-raw", action="store_true", help="Show raw sanitized attributes and NFO preview")
        p.add_argument("--show-fields", action="store_true", help="Show the first item summary")
        p.add_argument("--json", action="store_true", help="Print structured JSON")
        p.add_argument("--delay", type=float, default=3.2, help="Minimum seconds between requests (>=3 for Newznab)")
        p.add_argument("--max-requests", type=int, default=8, help="Hard request ceiling for this invocation")
        p.add_argument("--allow-http", action="store_true", help="Allow an explicit private HTTP endpoint")
        p.set_defaults(func=cmd_inspect)
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    if getattr(args, "delay", 3.2) < MIN_INTERVAL:
        parser.error(f"--delay must be at least {MIN_INTERVAL} seconds for Newznab")
    if getattr(args, "categories", None):
        raw = args.categories
        try:
            args.categories = [int(part.strip()) for part in raw.split(",") if part.strip()]
        except ValueError:
            parser.error("--categories must be comma-separated integers")
    return args.func(args)


if __name__ == "__main__":
    raise SystemExit(main())
