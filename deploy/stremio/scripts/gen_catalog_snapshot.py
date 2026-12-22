#!/usr/bin/env python3
"""Build config/catalog-snapshot.json from the curated catalog config.

With --config config/catalogs-kids.json --out config/catalog-snapshot-kids.json
it builds the kids snapshot instead. A config's top-level "match" applies to
every library; "max_age" in a filter keeps only titles whose age rating
(see AGE_COUNTRIES) is at most that age, and "min_age" only rated titles of at
least that age (the teen section skips what the youngest already have). The
kids snapshot is also the kids addon's playback allowlist.

Catalog metadata comes from TMDB discovery/details. IMDb ratings and votes are
filled in through MDBList's batch lookup when a key is available. The addon
serves this snapshot directly; it never asks Plex or the Media Manager library
which titles exist. Playback is still resolved by the addon's indexer search.
"""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import date, datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CONFIG = ROOT / "config" / "catalogs.json"
OUT = ROOT / "config" / "catalog-snapshot.json"
TMDB = "https://api.themoviedb.org/3"
IMAGE = "https://image.tmdb.org/t/p/w500"
MDBLIST = "https://api.mdblist.com"
MDBLIST_SITE = "https://mdblist.com"

GENRES = {
    "action": 28, "adventure": 12, "animation": 16, "comedy": 35,
    "crime": 80, "documentary": 99, "drama": 18, "family": 10751,
    "fantasy": 14, "history": 36, "horror": 27, "music": 10402,
    "mystery": 9648, "romance": 10749, "science fiction": 878,
    "tv movie": 10770, "thriller": 53, "war": 10752, "western": 37,
    "action & adventure": 10759, "kids": 10762, "news": 10763,
    "reality": 10764, "sci-fi & fantasy": 10765, "soap": 10766,
    "talk": 10767, "war & politics": 10768,
    "kriminalitet": 80, "komedie": 35, "familie": 10751,
    "mysterium": 9648, "eventyr": 12, "gyser": 27, "romantik": 10749,
    "dokumentar": 99, "børn": 10762, "born": 10762, "krig": 10752,
    "sci-fi": 878, "sci fi": 878,
}
COMPANIES = {
    "marvel studios": 420, "pixar": 3,
    "walt disney pictures": 2, "walt disney animation studios": 6125,
    "walt disney productions": 3166,
    "dreamworks pictures": 27, "dreamworks animation": 521,
    "a24": 41077, "lucasfilm": 1,
    "apple studios": 194232, "apple original films": 194232,
    "amazon mgm studios": 210099, "amazon studios": 208227,
    "illumination": 6704, "studio ghibli": 10342, "sony pictures animation": 2251,
    "aardman": 297, "blue sky studios": 9383, "laika": 11537,
    "warner bros. pictures": 174, "neon": 90733, "searchlight pictures": 127929,
    "fox searchlight pictures": 43, "blumhouse productions": 3172, "netflix": 178464,
    "nordisk film": 235, "zentropa entertainments": 76,
}
NETWORKS = {
    "netflix": 213, "hbo": 49, "hbo max": 3186, "max": 3186,
    "disney+": 2739, "apple tv": 2552, "apple tv+": 2552,
    "prime video": 1024, "amazon": 1024, "hulu": 453,
    "paramount+": 4330, "showtime": 67, "fx": 88, "fxx": 88,
    "amc": 174, "amc+": 174, "bbc one": 4, "bbc two": 332,
    "bbc three": 3, "abc": 2, "nbc": 6, "cbs": 16, "fox": 19,
    "dr": 391, "danmarks radio (dr)": 391, "dr1": 391, "drtv": 6880, "dr ultra": 2151,
    "dr ramasjang": 3279, "disney channel": 54, "disney xd": 44, "disney junior": 281,
    "playhouse disney": 2991, "nickelodeon": 13, "cartoon network": 56, "abc kids": 2854,
    "tv 2": 125, "tv2": 125, "viaplay": 2869,
}
KEYWORDS = {
    "christmas": 207317, "holiday": 207317, "xmas": 207317,
    "james bond": 306278, "horror": 315058,
    "superhero": 9715, "princess": 7376, "dinosaur": 12616, "musical": 4344,
    "dog": 15162, "cat": 977, "talking animal": 267848, "dragon": 12554,
    "pirate": 12988, "magic": 2343, "fairy tale": 3205, "robot": 14544, "space": 9882,
}
COLLECTIONS = {
    "star wars": 10,
    "james bond": 645,
    "harry potter": 1241,
    "mission: impossible": 87359,
    "mission impossible": 87359,
    "jurassic park": 328,
    "fast & furious": 9485,
    "fast and the furious": 9485,
}
STATUS = {
    "returning series": 0, "planned": 1, "in production": 2,
    "ended": 3, "canceled": 4, "cancelled": 4, "pilot": 5,
}
# Age ratings, as the youngest age a title is rated for. A Danish rating
# decides on its own; without one, the strictest of the other countries does,
# so one lenient country can't let a title through. "PG" counts as Danish 7.
AGE_COUNTRIES = ["DK", "SE", "NO", "DE", "GB", "US"]
AGES = {
    "GB": {"U": 0, "UC": 0, "PG": 7, "12A": 12, "12": 12, "15": 15, "18": 18, "R18": 18},
    "US": {"G": 0, "PG": 7, "PG-13": 13, "R": 17, "NC-17": 18,
           "TV-Y": 0, "TV-Y7": 7, "TV-Y7-FV": 7, "TV-G": 0, "TV-PG": 7, "TV-14": 14, "TV-MA": 17},
}
# Nordic and German ratings are an age ("7", "Från 15 år", "ab 12") or "for
# everyone" ("A", "Btl", "Barntillåten", "0").
EVERYONE = {"A", "BTL", "BARNTILLÅTEN", "ALLE"}


def rating_age(country: str, value: str) -> int | None:
    value = value.strip().upper()
    if not value or value == "NR":
        return None
    if country in AGES:
        return AGES[country].get(value)
    if country == "DK" and value == "F":
        return 18  # "Forbudt for børn", the old Danish adult rating
    if value in EVERYONE:
        return 0
    match = re.search(r"\d+", value)
    return int(match.group()) if match else None

COUNTRY_KEYS = {
    "denmark": "dk", "danmark": "dk", "dk": "dk",
    "united states": "us", "united states of america": "us", "usa": "us", "us": "us",
    "united kingdom": "gb", "great britain": "gb", "uk": "gb", "gb": "gb",
}

lock = __import__("threading").Lock()
detail_cache: dict[tuple[str, int], dict] = {}
search_cache: dict[tuple[str, str], list] = {}


def env_value(name: str) -> str:
    value = os.environ.get(name, "").strip()
    if value:
        return value
    # Media Manager keeps the addon's settings in .env.stremio, prefixed STREMIO_.
    path = Path(__file__).resolve().parents[3] / ".env.stremio"
    if path.exists():
        for line in path.read_text().splitlines():
            if line.startswith("STREMIO_" + name + "="):
                return line.split("=", 1)[1].strip()
    return ""


def tmdb_token() -> str:
    value = env_value("TMDB_ACCESS_TOKEN")
    if value:
        return value
    path = os.environ.get("TMDB_ACCESS_TOKEN_FILE", "")
    if not path:
        path = str(Path(__file__).resolve().parents[3] / "data" / "provider-secrets" / "tmdb_token")
    return Path(path).read_text().strip()


def mdblist_key() -> str:
    return env_value("MDBLIST_API_KEY")


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    """Refuse redirects: urllib would resend the Authorization header to any host."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise urllib.error.HTTPError(req.full_url, code, f"redirect to {newurl} refused", headers, fp)


_opener = urllib.request.build_opener(_NoRedirect)


def http_json(url: str, headers: dict[str, str], data: bytes | None = None, timeout: int = 40) -> dict | list:
    req = urllib.request.Request(url, data=data, headers=headers)
    try:
        with _opener.open(req, timeout=timeout) as response:
            return json.load(response)
    except urllib.error.HTTPError as err:
        body = err.read(300).decode("utf-8", "replace")
        raise RuntimeError(f"HTTP {err.code}: {body}") from err


def tmdb_get(path: str, params: dict[str, str] | None = None) -> dict:
    query = urllib.parse.urlencode(params or {})
    url = TMDB + path + ("?" + query if query else "")
    return http_json(url, {"Authorization": "Bearer " + TOKEN, "Accept": "application/json"})


def tmdb_details(kind: str, tmdb_id: int) -> dict:
    key = (kind, int(tmdb_id))
    with lock:
        cached = detail_cache.get(key)
    if cached is not None:
        return cached
    ratings = "content_ratings" if kind == "tv" else "release_dates"
    # Posters in Danish too: a Danish title shows its Danish poster
    # ("Sygeplejeskolen", not "The New Nurses"); see danish_poster().
    extra = ",translations"
    # Where a film can be watched at home (JustWatch data); see availability_facts().
    if kind == "movie":
        extra += ",watch/providers"
    details = tmdb_get(f"/{kind}/{tmdb_id}", {"append_to_response": "external_ids,keywords,images," + ratings + extra,
                                               "include_image_language": "da,en,null"})
    with lock:
        detail_cache[key] = details
    return details


def discover(kind: str, params: dict[str, str], wanted: int) -> list[dict]:
    out: list[dict] = []
    seen: set[int] = set()
    # Up to 50 pages (1,000 titles) for an "Alle A–Å" row; TMDB allows 500.
    for page in range(1, min(50, (wanted + 19) // 20) + 1):
        # An empty value clears a library parameter for one row.
        query = {k: v for k, v in params.items() if v != ""}
        query["page"] = str(page)
        data = tmdb_get(f"/discover/{kind}", query)
        results = data.get("results") or []
        for result in results:
            tmdb_id = int(result.get("id") or 0)
            if tmdb_id and tmdb_id not in seen:
                seen.add(tmdb_id)
                out.append(result)
        if len(out) >= wanted or page >= int(data.get("total_pages") or 1):
            break
    return out


def search(kind: str, term: str) -> list[dict]:
    key = (kind, term.lower())
    with lock:
        cached = search_cache.get(key)
    if cached is not None:
        return cached
    data = tmdb_get(f"/search/{kind}", {"query": term, "page": "1", "include_adult": "false"})
    results = data.get("results") or []
    with lock:
        search_cache[key] = results
    return results


list_cache: dict[str, list[dict]] = {}


def mdblist_list(path: str, key: str) -> list[dict]:
    """All items of an MDBList list, given as "user/slug". A public list needs
    no key: without one it is read from its public JSON address, the one
    Radarr and Sonarr import (each item's "id" is its TMDB id)."""
    with lock:
        if path in list_cache:
            return list_cache[path]
    user, slug = path.split("/", 1)
    items: list[dict] = []
    if not key:
        url = f"{MDBLIST_SITE}/lists/{urllib.parse.quote(user)}/{urllib.parse.quote(slug)}/json"
        try:
            data = http_json(url, {"Accept": "application/json", "User-Agent": "stremio-media-manager/3.0"})
        except Exception as err:
            # A list that cannot be read leaves its row smaller; the refresh
            # keeps the previous snapshot when too much is missing.
            print(f"  mdblist list {path}: {err}", file=sys.stderr)
            return []
        items = data if isinstance(data, list) else []
        with lock:
            list_cache[path] = items
        return items
    for offset in range(0, 20000, 1000):
        url = (f"{MDBLIST}/lists/{urllib.parse.quote(user)}/{urllib.parse.quote(slug)}/items?"
               + urllib.parse.urlencode({"apikey": key, "limit": 1000, "offset": offset}))
        data = http_json(url, {"Accept": "application/json", "User-Agent": "stremio-media-manager/3.0"})
        page = (data.get("movies") or []) + (data.get("shows") or []) if isinstance(data, dict) else []
        items.extend(page)
        if len(page) < 1000:
            break
    with lock:
        list_cache[path] = items
    return items


def norm(value: str) -> str:
    return re.sub(r"\s+", " ", (value or "").strip().lower())


def country_key(value: str) -> str:
    value = norm(value)
    return COUNTRY_KEYS.get(value, value)


def genre_id(name: str) -> int | None:
    return GENRES.get(norm(name))


def walk_filters(node: dict):
    if not node:
        return
    yield node
    for child in node.get("all", []) or []:
        yield from walk_filters(child)
    for child in node.get("any", []) or []:
        yield from walk_filters(child)
    if node.get("not"):
        yield from walk_filters(node["not"])


def first_value(node: dict, field: str) -> str:
    """The first value of a field every title must have: only "all" branches
    count, since a value under "any" or "not" is just one option."""
    if not node:
        return ""
    values = node.get(field) or []
    if values:
        return values[0]
    for child in node.get("all", []) or []:
        value = first_value(child, field)
        if value:
            return value
    return ""


def base_params(library: dict, row: dict) -> dict[str, str]:
    kind = "tv" if library["type"] == "series" else "movie"
    params: dict[str, str] = {"include_adult": "false", "language": "en-US"}
    params["first_air_date.lte" if kind == "tv" else "primary_release_date.lte"] = date.today().isoformat()
    params["vote_count.gte"] = "10"
    library_id = library.get("id", "")
    language = first_value(library.get("match") or {}, "original_language_any")
    if language:
        params["with_original_language"] = language
    elif "danish" in library_id:
        params["with_original_language"] = "da"
    elif "english" in library_id:
        params["with_original_language"] = "en"
    elif library_id == "christmas-calendars":
        params["with_original_language"] = "da"
    if library_id == "christmas-movies":
        params["with_keywords"] = str(KEYWORDS["christmas"])
    if library_id == "kids-movies":
        params["with_genres"] = "10751|16"
    # Extra TMDB discover parameters a library or row asks for directly.
    for source in (library.get("tmdb") or {}, row.get("tmdb") or {}):
        for key, value in source.items():
            params[key] = str(value)
    return params


def add_param(params: dict[str, str], key: str, value: str, sep: str = "|") -> None:
    if not value:
        return
    if key not in params:
        params[key] = value
    elif value not in params[key].split(sep):
        params[key] += sep + value


def add_genres(params: dict[str, str], names: list[str], field: str = "with_genres") -> None:
    ids = [str(genre_id(name)) for name in names if genre_id(name)]
    if ids:
        add_param(params, field, "|".join(ids))


def add_companies(params: dict[str, str], names: list[str]) -> None:
    ids = [str(COMPANIES[norm(name)]) for name in names if norm(name) in COMPANIES]
    if ids:
        add_param(params, "with_companies", "|".join(ids))


def add_networks(params: dict[str, str], names: list[str]) -> None:
    ids = [str(NETWORKS[norm(name)]) for name in names if norm(name) in NETWORKS]
    if ids:
        add_param(params, "with_networks", "|".join(ids))


def add_keywords(params: dict[str, str], names: list[str]) -> None:
    ids = [str(KEYWORDS[norm(name)]) for name in names if norm(name) in KEYWORDS]
    if ids:
        add_param(params, "with_keywords", "|".join(ids))


def add_filters(params: dict[str, str], node: dict, kind: str) -> None:
    if not node:
        return
    for child in node.get("all", []) or []:
        add_filters(params, child, kind)
    for child in node.get("any", []) or []:
        add_filters(params, child, kind)
    if node.get("not"):
        add_filters(params, node["not"], kind)
    add_genres(params, node.get("genres_any") or [])
    add_genres(params, node.get("genres_none") or [], "without_genres")
    add_companies(params, node.get("companies_any") or [])
    add_networks(params, node.get("networks_any") or [])
    add_keywords(params, node.get("keywords_any") or [])
    if node.get("year_min") is not None:
        params["primary_release_date.gte" if kind == "movie" else "first_air_date.gte"] = f"{node['year_min']}-01-01"
    if node.get("year_max") is not None:
        params["primary_release_date.lte" if kind == "movie" else "first_air_date.lte"] = f"{node['year_max']}-12-31"
    if node.get("year") is not None:
        params["primary_release_year" if kind == "movie" else "first_air_date_year"] = str(node["year"])
    if node.get("rating_min") is not None:
        params["vote_average.gte"] = str(node["rating_min"])
    if node.get("votes_min") is not None:
        params["vote_count.gte"] = str(max(30, int(node["votes_min"]) // 10))
    if node.get("runtime_min") is not None:
        params["with_runtime.gte"] = str(node["runtime_min"])
    if node.get("runtime_max") is not None:
        params["with_runtime.lte"] = str(node["runtime_max"])
    if node.get("status_any") and kind == "tv":
        statuses = [str(STATUS[norm(value)]) for value in node["status_any"] if norm(value) in STATUS]
        if statuses:
            params["with_status"] = "|".join(statuses)


def sort_param(order: str, kind: str) -> str:
    if order == "rating_desc":
        return "vote_average.desc"
    if order == "most_voted":
        return "vote_count.desc"
    if order in ("year_desc", "release_desc", "available_desc"):
        return "first_air_date.desc" if kind == "tv" else "primary_release_date.desc"
    if order == "year_asc":
        return "first_air_date.asc" if kind == "tv" else "primary_release_date.asc"
    if order == "title":
        return "original_title.asc" if kind == "movie" else "name.asc"
    return "popularity.desc"


def year_of(details: dict) -> int:
    value = details.get("release_date") or details.get("first_air_date") or ""
    if value[:4].isdigit():
        return int(value[:4])
    return int(details.get("year") or 0)


def list_names(values: list[dict] | None, field: str = "name") -> list[str]:
    return [str(value.get(field) or "") for value in values or [] if value.get(field)]


def keywords_of(details: dict) -> list[str]:
    group = details.get("keywords") or {}
    values = group.get("keywords") or group.get("results") or []
    return list_names(values)


def age_of(details: dict, kind: str) -> int | None:
    """The youngest age the title is rated for, or None when it has no rating."""
    by_country = ages_by_country(details, kind)
    if "DK" in by_country:
        return by_country["DK"]
    return max(by_country.values()) if by_country else None


def ages_by_country(details: dict, kind: str) -> dict[str, int]:
    ratings: dict[str, list[str]] = {}
    if kind == "tv":
        for entry in (details.get("content_ratings") or {}).get("results") or []:
            ratings.setdefault(entry.get("iso_3166_1") or "", []).append(entry.get("rating") or "")
    else:
        for entry in (details.get("release_dates") or {}).get("results") or []:
            for release in entry.get("release_dates") or []:
                ratings.setdefault(entry.get("iso_3166_1") or "", []).append(release.get("certification") or "")
    by_country: dict[str, int] = {}
    for country in AGE_COUNTRIES:
        # A country can rate a title more than once (cinema, home release);
        # the strictest one counts.
        ages = [age for age in (rating_age(country, value) for value in ratings.get(country, [])) if age is not None]
        if ages:
            by_country[country] = max(ages)
    return by_country


def cert_age(value: str) -> int | None:
    """Age for a certification of unknown country, as MDBList reports it."""
    value = (value or "").strip().upper()
    for country in ("US", "GB"):
        if value in AGES[country]:
            return AGES[country][value]
    if value in EVERYONE:
        return 0
    match = re.search(r"\d+", value)
    return int(match.group()) if match else None


def combined_age(item: dict) -> int | None:
    """The age a title is shown from.

    With a Common Sense Media age (MDBList's age field counts only when
    "commonsense" is true), the strictest of that age, the Danish rating and
    MDBList's certification decides; other countries' ratings don't, since
    Common Sense is a review for that exact age. Requiring the certification to
    agree catches bad data, such as an adult series with a Common Sense age of
    2 but a TV-MA certification. Without Common Sense, the TMDB rating and
    MDBList's certification decide, strictest first."""
    cert = cert_age(item.get("mdb_cert") or "")
    if item.get("csm") and item.get("csm_age") is not None:
        ages = [item["csm_age"], item.get("dk_age"), cert]
    else:
        ages = [item.get("tmdb_age"), cert]
    ages = [age for age in ages if age is not None]
    return max(ages) if ages else None


# Danish, Swedish and Norwegian titles are shown (and searched) under their own
# name: Badehotellet, not TMDB's English "Seaside Hotel". Same set as the
# addon's nordicOriginalLanguages.
NORDIC_LANGUAGES = {"da", "sv", "no", "nb", "nn"}


def display_name(details: dict) -> str:
    title = details.get("title") or details.get("name") or ""
    original = (details.get("original_title") or details.get("original_name") or "").strip()
    if original and (details.get("original_language") or "").lower() in NORDIC_LANGUAGES:
        return original
    return danish_translation(details).get("title") or danish_translation(details).get("name") or title


# The kids catalog ("danish_titles": true) shows TMDB's Danish title and
# description when there is one: "Løvernes Konge", not "The Lion King".
# Children search and read in Danish.
DANISH_TITLES = False


def danish_translation(details: dict, require_titles: bool = True) -> dict:
    if require_titles and not DANISH_TITLES:
        return {}
    for translation in ((details.get("translations") or {}).get("translations")) or []:
        if translation.get("iso_639_1") == "da" and translation.get("iso_3166_1") == "DK":
            return {k: (v or "").strip() for k, v in (translation.get("data") or {}).items() if isinstance(v, str)}
    return {}


# Which titles get a Danish poster when TMDB has one: "titles" (Danish-
# language titles only) or "all" (the kids catalog, watched with Danish
# voices). Set by the config's top-level "danish_posters".
DANISH_POSTERS = "titles"


def danish_poster(details: dict) -> str:
    if DANISH_POSTERS != "all" and details.get("original_language") != "da":
        return ""
    posters = ((details.get("images") or {}).get("posters")) or []
    danish = [p for p in posters if p.get("iso_639_1") == "da" and p.get("file_path")]
    if not danish:
        return ""
    danish.sort(key=lambda p: -(float(p.get("vote_average") or 0) * 10 + int(p.get("vote_count") or 0)))
    return danish[0]["file_path"]


def item_from_details(details: dict, kind: str) -> dict | None:
    external = details.get("external_ids") or {}
    imdb = details.get("imdb_id") or external.get("imdb_id") or ""
    if not imdb.startswith("tt"):
        return None
    title = display_name(details)
    if not title:
        return None
    poster = danish_poster(details) or details.get("poster_path") or ""
    backdrop = details.get("backdrop_path") or ""
    return {
        "id": imdb,
        "type": "series" if kind == "tv" else "movie",
        "name": title,
        "year": year_of(details),
        "releaseInfo": str(year_of(details)) if year_of(details) else "",
        "poster": (IMAGE + poster) if poster else f"https://images.metahub.space/poster/medium/{imdb}/img",
        "background": ("https://image.tmdb.org/t/p/w1280" + backdrop) if backdrop else "",
        "genres": list_names(details.get("genres")),
        "countries": [country_key(value) for value in details.get("origin_country") or []],
        "language": details.get("original_language") or "",
        "companies": list_names(details.get("production_companies")),
        "networks": list_names(details.get("networks")),
        "collection": int((details.get("belongs_to_collection") or {}).get("id") or 0),
        "keywords": keywords_of(details),
        "status": details.get("status") or "",
        "runtime": int(details.get("runtime") or 0),
        "rating": float(details.get("vote_average") or 0),
        "votes": int(details.get("vote_count") or 0),
        "popularity": float(details.get("popularity") or 0),
        "release_date": details.get("release_date") or details.get("first_air_date") or "",
        "overview": danish_translation(details, require_titles=False).get("overview") or details.get("overview") or "",
        "imdb_rating": 0.0,
        "imdb_votes": 0,
        "age": age_of(details, kind),
        "tmdb_age": age_of(details, kind),
        "dk_age": ages_by_country(details, kind).get("DK"),
        "csm": False,
        "csm_age": None,
        "mdb_cert": "",
        "tmdb_id": int(details.get("id") or 0),
        "curated": False,
        "home": home_facts(details) if kind == "movie" else None,
    }


def matches_filter(node: dict | None, item: dict) -> bool:
    if not node:
        return True
    if not all(matches_filter(child, item) for child in node.get("all", []) or []):
        return False
    any_nodes = node.get("any", []) or []
    if any_nodes and not any(matches_filter(child, item) for child in any_nodes):
        return False
    if node.get("not") and matches_filter(node["not"], item):
        return False
    if node.get("year") is not None and item["year"] != node["year"]:
        return False
    if node.get("year_min") is not None and (not item["year"] or item["year"] < node["year_min"]):
        return False
    if node.get("year_max") is not None and (not item["year"] or item["year"] > node["year_max"]):
        return False
    if node.get("countries_any"):
        wanted = {country_key(value) for value in node["countries_any"]}
        if not wanted.intersection(item["countries"]):
            return False
    if node.get("original_language_any"):
        if norm(item["language"]) not in {norm(value) for value in node["original_language_any"]}:
            return False
    if node.get("genres_any"):
        if not any(any(norm(g) == norm(w) for g in item["genres"]) for w in node["genres_any"]):
            return False
    if node.get("genres_none") and any(any(norm(g) == norm(w) for g in item["genres"]) for w in node["genres_none"]):
        return False
    if node.get("keywords_any"):
        if not any(any(norm(k) == norm(w) for k in item["keywords"]) for w in node["keywords_any"]):
            return False
    if node.get("companies_any"):
        if not any(any(norm(w) in norm(c) for c in item["companies"]) for w in node["companies_any"]):
            return False
    if node.get("networks_any"):
        if not any(any(norm(w) in norm(c) for c in item["networks"]) for w in node["networks_any"]):
            return False
    if node.get("status_any"):
        if norm(item["status"]) not in {norm(value) for value in node["status_any"]}:
            return False
    if node.get("rating_min") is not None:
        value = item["imdb_rating"] or item["rating"]
        if not value or value < node["rating_min"]:
            return False
    if node.get("votes_min") is not None:
        votes = item["imdb_votes"] or item["votes"]
        if votes < node["votes_min"]:
            return False
    if node.get("runtime_min") is not None and (not item["runtime"] or item["runtime"] < node["runtime_min"]):
        return False
    if node.get("runtime_max") is not None and (not item["runtime"] or item["runtime"] > node["runtime_max"]):
        return False
    if node.get("max_age") is not None:
        age = item.get("age")
        if age is None:
            # Unrated titles only pass when they were picked by hand or carry
            # a genre the config trusts, such as TMDB's "Kids" for children's
            # television.
            trusted = {norm(value) for value in node.get("unrated_genres_ok") or []}
            # ...but not from channels for older children, such as DR Ultra.
            older = {norm(value) for value in node.get("unrated_networks_not_ok") or []}
            # A channel the config trusts for this age lets its unrated
            # titles in (DR Ultra in the teen section).
            channels = {norm(value) for value in node.get("unrated_networks_ok") or []}
            networks = {norm(n) for n in item["networks"]}
            if not item.get("curated") and not channels.intersection(networks) and (
                    not trusted.intersection(norm(g) for g in item["genres"]) or older.intersection(networks)):
                return False
        elif age > node["max_age"]:
            return False
    if node.get("min_age") is not None:
        age = item.get("age")
        if age is None or age < node["min_age"]:
            return False
    if node.get("commonsense") is not None and bool(item.get("csm")) != bool(node["commonsense"]):
        return False
    # TMDB collections ("James Bond Collection" = 645): a franchise without
    # relying on keywords, which TMDB editors change.
    if node.get("collections_any"):
        if item.get("collection") not in {int(value) for value in node["collections_any"]}:
            return False
    if node.get("tmdb_ids_any"):
        if item.get("tmdb_id") not in {int(value) for value in node["tmdb_ids_any"]}:
            return False
    if node.get("title_contains_any"):
        if not any(norm(w) in norm(item["name"]) for w in node["title_contains_any"]):
            return False
    if node.get("title_not_contains_any"):
        if any(norm(w) in norm(item["name"]) for w in node["title_not_contains_any"]):
            return False
    return True


def sort_key(item: dict, order: str):
    if order == "list":
        return (item.get("list_position", 1 << 30), norm(item["name"]))
    if order == "rating_desc":
        return (-(item["imdb_rating"] or item["rating"]), -(item["imdb_votes"] or item["votes"]), norm(item["name"]))
    if order == "most_voted":
        return (-(item["imdb_votes"] or item["votes"]), -item["popularity"], norm(item["name"]))
    if order == "votes_desc":
        return (-item["popularity"], -(item["imdb_votes"] or item["votes"]), norm(item["name"]))
    if order == "year_asc":
        return (item["year"], norm(item["name"]))
    if order == "year_desc":
        return (-item["year"], -item["popularity"], -(item["imdb_votes"] or item["votes"]), norm(item["name"]))
    if order == "release_desc":
        raw_date = (item.get("release_date") or "").replace("-", "")
        date_key = -int(raw_date) if len(raw_date) == 8 and raw_date.isdigit() else 0
        return (date_key, -item["year"], -item["popularity"], norm(item["name"]))
    if order == "title":
        return (norm(item["name"]),)
    return (-item["popularity"], -item["year"], norm(item["name"]))


# --- Home availability ("available_desc" rows) ------------------------------
#
# "Nye danske film" should start with the films that just became watchable at
# home, not with the most popular film of the year or one that still only runs
# in cinemas. TMDB knows, per country, where a film can be streamed, rented or
# bought now (JustWatch data, appended to the details call, so no extra
# requests) and sometimes the digital release date. Neither says since when a
# film has been on offer, so the nightly refresh keeps a small state file and
# records the night a film first showed up. Usenet uploads of a Danish film
# appear the day it reaches the Danish shops, so no indexer is asked.

AVAILABLE_COUNTRIES = ("DK", "US")
# Only films this young are watched for their first home release; older ones
# count as available (a film that comes back to a service is not new).
WATCH_DAYS = 540
# Days from cinema to home when the date is unknown (first run): Danish films
# take about ten weeks, American ones about six.
CINEMA_WINDOW = {"DK": 70}
CINEMA_WINDOW_DEFAULT = 45
# "Buy" offers this soon after the cinema premiere are usually pre-orders.
PREORDER_DAYS = 45
# Entries not seen for this long are dropped on a full run.
STATE_KEEP_DAYS = 400
IMMEDIATE_OFFERS = ("flatrate", "free", "ads", "rent")


# Dates further apart than this from the first release are reruns: a 2016
# film shown on DR in 2026 or back in cinemas for an anniversary.
RERUN_DAYS = 730


def iso_day(value: object) -> str:
    """A real calendar day "YYYY-MM-DD", else "" (TMDB has "2020" and the odd
    impossible date)."""
    if not isinstance(value, str) or not re.fullmatch(r"\d{4}-\d{2}-\d{2}", value[:10]):
        return ""
    try:
        return date.fromisoformat(value[:10]).isoformat()
    except ValueError:
        return ""


def add_days(day: str, days: int) -> str:
    ordinal = date.fromisoformat(day).toordinal() + days
    return date.fromordinal(min(max(ordinal, 1), date.max.toordinal())).isoformat()


def days_between(first: str, second: str) -> int:
    return date.fromisoformat(second).toordinal() - date.fromisoformat(first).toordinal()


def home_facts(details: dict) -> dict:
    """The raw facts for availability(), kept small: per country the release
    dates by TMDB type (2/3 cinema, 4 digital, 5 physical, 6 TV) and the kinds
    of offer (flatrate, rent, buy, ...) JustWatch lists today."""
    dates: dict[str, dict[str, list[str]]] = {}
    for entry in (details.get("release_dates") or {}).get("results") or []:
        country = entry.get("iso_3166_1") or ""
        for release in entry.get("release_dates") or []:
            day = iso_day(release.get("release_date") or "")
            if day:
                dates.setdefault(country, {}).setdefault(str(release.get("type")), []).append(day)
    offers: dict[str, list[str]] = {}
    providers = (details.get("watch/providers") or {}).get("results") or {}
    for country in AVAILABLE_COUNTRIES:
        kinds = [kind for kind, value in (providers.get(country) or {}).items()
                 if kind != "link" and value]
        if kinds:
            offers[country] = sorted(kinds)
    return {
        "dates": {country: {kind: sorted(days) for kind, days in by_type.items()}
                  for country, by_type in dates.items()
                  if country in AVAILABLE_COUNTRIES or {"2", "3"} & set(by_type)},
        "offers": offers,
        "providers_known": bool(providers),
        "release_date": iso_day(details.get("release_date") or ""),
    }


def first_day(days: list[str], before: str | None = None, after: str | None = None) -> str:
    chosen = [day for day in days if (before is None or day <= before) and (after is None or day > after)]
    return min(chosen) if chosen else ""


def not_rerun(facts: dict, days: list[str]) -> list[str]:
    first = facts["release_date"]
    return [day for day in days if not first or days_between(first, day) <= RERUN_DAYS]


def cinema_date(facts: dict, country: str) -> str:
    """The country's cinema premiere (also one still ahead), else the
    earliest one anywhere; re-releases don't count."""
    own = facts["dates"].get(country) or {}
    day = first_day(not_rerun(facts, (own.get("2") or []) + (own.get("3") or [])))
    if day:
        return day
    return first_day(not_rerun(facts, [day for by_type in facts["dates"].values()
                                       for day in (by_type.get("2") or []) + (by_type.get("3") or [])]))


def country_now(facts: dict, country: str, today: str) -> dict:
    """Whether the film can be watched at home in a country today, the exact
    home release date if TMDB has one that has passed, and a known future
    digital date."""
    own = facts["dates"].get(country) or {}
    exact = first_day(not_rerun(facts, (own.get("4") or []) + (own.get("5") or []) + (own.get("6") or [])),
                      before=today)
    upcoming = first_day(own.get("4") or [], after=today)
    offers = set(facts["offers"].get(country) or [])
    cinema = cinema_date(facts, country)
    if offers & set(IMMEDIATE_OFFERS):
        available = True
    elif "buy" in offers:
        # Buy only: a pre-order while a digital date is still ahead, the
        # cinema premiere is recent or still ahead, or the film is not out.
        preorder = not exact and bool(
            upcoming
            or (cinema and days_between(cinema, today) < PREORDER_DAYS)
            or (facts["release_date"] and facts["release_date"] > today))
        available = not preorder
    else:
        available = bool(exact)
    return {"available": available, "exact": exact, "upcoming": upcoming}


def is_recent(facts: dict, today: str) -> bool:
    """Premiered (the later of its first release and the Danish cinema
    premiere, so a festival screening long before does not count) within
    WATCH_DAYS."""
    own = facts["dates"].get("DK") or {}
    cinema = first_day(not_rerun(facts, (own.get("2") or []) + (own.get("3") or [])))
    days = [day for day in [facts["release_date"], cinema] if day]
    return bool(days) and days_between(max(days), today) <= WATCH_DAYS


def estimate(facts: dict, country: str, cap: str) -> str:
    """When a film reached homes, guessed from its cinema premiere; a film
    without one went straight to streaming on its release date."""
    cinema = cinema_date(facts, country)
    if cinema:
        guess = add_days(cinema, CINEMA_WINDOW.get(country, CINEMA_WINDOW_DEFAULT))
    else:
        guess = facts["release_date"]
    return min(guess, cap) if guess else ""


class Availability:
    """The state file: per IMDb id and country, null while the film could not
    be watched at home yet, then {"since": day, "seed": bool}. "seed" means it
    was already available the first night it was checked, so the day is a
    guess. Availability never goes back: a film that leaves a service is
    still on Usenet."""

    def __init__(self, path: str, today: str):
        self.today = today
        self.state: dict[str, dict] = {}
        if path and Path(path).exists():
            try:
                titles = json.loads(Path(path).read_text()).get("titles")
            except (ValueError, AttributeError) as err:
                # A broken file must not stop the nightly catalog; the films
                # get guessed dates again.
                print(f"WARNING: {path} unreadable ({err}); starting a new availability state", flush=True)
                titles = {}
            self.state = {imdb: entry for imdb, entry in (titles if isinstance(titles, dict) else {}).items()
                          if isinstance(entry, dict) and isinstance(entry.get("countries"), dict)
                          and iso_day(entry.get("first"))}
        self.observed = False

    def observe(self, items: list[dict]) -> None:
        movies = [item for item in items if item.get("home")]
        recent = [item for item in movies if is_recent(item["home"], self.today)]
        known = sum(1 for item in recent if item["home"]["providers_known"])
        # A TMDB/JustWatch hiccup must not record every film as unavailable.
        if len(recent) >= 30 and known < 0.3 * len(recent):
            print(f"WARNING: watch providers missing for {len(recent) - known}/{len(recent)} recent films; "
                  "availability state not updated", flush=True)
            return
        self.observed = True
        for item in movies:
            # A film older than WATCH_DAYS is no longer followed; its entry
            # is pruned STATE_KEEP_DAYS later.
            if not is_recent(item["home"], self.today):
                continue
            entry = self.state.setdefault(item["id"], {"first": self.today, "countries": {}})
            entry["seen"] = self.today
            for country in AVAILABLE_COUNTRIES:
                now = country_now(item["home"], country, self.today)["available"]
                countries = entry["countries"]
                if country not in countries:
                    countries[country] = {"since": self.today, "seed": True} if now else None
                elif countries[country] is None and now:
                    countries[country] = {"since": self.today, "seed": False}

    def country(self, item: dict, country: str) -> tuple[bool, str, str]:
        facts = item["home"]
        now = country_now(facts, country, self.today)
        if not is_recent(facts, self.today):
            # Old films count as available, dated by their premiere: a TV
            # rerun or a new streaming deal does not make them new.
            return True, estimate(facts, country, self.today), ""
        record = ((self.state.get(item["id"]) or {}).get("countries") or {}).get(country)
        if not (now["available"] or record):
            return False, "", now["upcoming"]
        days = [now["exact"]] if now["exact"] else []
        if record and not record["seed"]:
            days.append(record["since"])
        if not days:
            days.append(estimate(facts, country, record["since"] if record else self.today))
        return True, min(days), ""

    def key(self, item: dict, countries: list[str]):
        """Sort key: available films by the week they reached homes, newest
        week first and the best known film first within a week (a Toy Story
        before a TV special from the same days); then the films that are not
        available yet, soonest known digital date first."""
        if not item.get("home"):
            return (2, 0, -item["popularity"], norm(item["name"]))
        results = [self.country(item, country) for country in countries]
        days = [day for available, day, _ in results if available and day]
        if days or any(available for available, _, _ in results):
            # Available without any date (TMDB has only a year): oldest.
            week = days_between(min(days), self.today) // 7 if days else 1 << 30
            return (0, week, -(item["imdb_votes"] or item["votes"]), -item["popularity"], norm(item["name"]))
        upcoming = [day for _, _, day in results if day]
        return (1, int(min(upcoming).replace("-", "")) if upcoming else 99999999,
                -item["popularity"], norm(item["name"]))

    def write(self, path: str, prune: bool) -> None:
        if not path or not self.observed:
            return
        if prune:
            self.state = {imdb: entry for imdb, entry in self.state.items()
                          if days_between(iso_day(entry.get("seen")) or entry["first"], self.today)
                          <= STATE_KEEP_DAYS}
        output = {"updated": self.today, "titles": dict(sorted(self.state.items()))}
        Path(path).write_text(json.dumps(output, ensure_ascii=False, indent=1) + "\n")


def enrich_mdblist(items: list[dict], key: str) -> None:
    if not key or not items:
        return
    by_kind: dict[str, dict[str, dict]] = {"movie": {}, "show": {}}
    for item in items:
        by_kind["movie" if item["type"] == "movie" else "show"][item["id"]] = item
    for kind, group in by_kind.items():
        ids = list(group)
        for start in range(0, len(ids), 100):
            batch = ids[start:start + 100]
            body = json.dumps({"ids": batch}).encode()
            url = f"{MDBLIST}/imdb/{kind}?apikey=" + urllib.parse.quote(key)
            try:
                data = http_json(url, {"Accept": "application/json", "Content-Type": "application/json",
                                       "User-Agent": "stremio-media-manager/3.0"}, body)
            except Exception as err:
                print(f"  mdblist {kind}: {err}", file=sys.stderr)
                continue
            for row in data if isinstance(data, list) else []:
                imdb = ((row.get("ids") or {}).get("imdb") or row.get("imdb_id") or "")
                item = group.get(imdb)
                if not item:
                    continue
                ratings = row.get("ratings") or []
                imdb_rating = next((float(r.get("value") or 0) for r in ratings if r.get("source") == "imdb"), 0.0)
                imdb_votes = next((int(r.get("votes") or 0) for r in ratings if r.get("source") == "imdb"), 0)
                if imdb_rating:
                    item["imdb_rating"] = imdb_rating
                    item["imdb_votes"] = imdb_votes
                if row.get("country"):
                    item["countries"] = [country_key(row["country"])]
                item["csm"] = row.get("commonsense") is True
                if isinstance(row.get("age_rating"), (int, float)):
                    item["csm_age"] = int(row["age_rating"])
                item["mdb_cert"] = str(row.get("certification") or "")
                item["age"] = combined_age(item)
                if row.get("language"):
                    item["language"] = row["language"]
            time.sleep(1.1)


def row_every(every: dict, library: dict, row: dict) -> dict:
    """The top-level "match" for one row. A library or row with
    "all_languages": true is exempt from the top-level original-language rule
    (Danish productions in another language, Studio Ghibli)."""
    if every.get("original_language_any") and (row.get("all_languages") or library.get("all_languages")):
        return {key: value for key, value in every.items() if key != "original_language_any"}
    return every


def apply_snapshot_options(config: dict, catalogs: dict[str, list[dict]]) -> dict[str, list[dict]]:
    languages = set((config.get("match") or {}).get("original_language_any") or [])
    exempt = {row["id"] for library in config["libraries"] for row in library["rows"]
              if row.get("all_languages") or library.get("all_languages")}
    snapshot = {}
    candidates = {}
    for row_id, items in catalogs.items():
        eligible = [item for item in items
                    if not languages or row_id in exempt or item.get("language") in languages]
        if eligible:
            snapshot[row_id] = eligible
        for item in eligible:
            if not languages or item.get("language") in languages:
                candidates.setdefault((item["type"], item["id"]), item)

    for library in config["libraries"]:
        for row in library["rows"]:
            if not row.get("extend_from_snapshot") or row.get("enabled") is False:
                continue
            row_id = row["id"]
            match = row["match"]
            row_languages = set(match["original_language_any"])
            genres = {norm(genre) for genre in match["genres_any"]}
            items = {
                item["id"]: item for item in snapshot.get(row_id, [])
                if item.get("language") in row_languages
            }
            additions = [item for (kind, item_id), item in candidates.items()
                         if kind == library["type"] and item_id not in items
                         and item.get("language") in row_languages
                         and genres.intersection(norm(genre) for genre in item.get("genres", []))]
            additions.sort(key=lambda item: (-(item.get("imdbRating") or 0), norm(item["name"]), item["id"]))
            ordered = [*items.values(), *additions][:row["limit"]]
            if ordered:
                snapshot[row_id] = ordered
            else:
                snapshot.pop(row_id, None)
    return snapshot


def build_unions(config: dict, snapshot: dict[str, list[dict]], own_rows: set[str]) -> None:
    """A "union" row ("Alle A–Å") lists every title of its library's other
    rows, so it is complete without a discover query sorted by title. Its own
    titles are kept only for the rows in own_rows."""
    for library in config["libraries"]:
        for row in library["rows"]:
            if not row.get("union") or row.get("enabled") is False:
                continue
            # Its own discover results (with "candidates") plus every sibling row.
            own = snapshot.get(row["id"]) if row.get("candidates") and row["id"] in own_rows else None
            merged: dict[str, dict] = {meta["id"]: meta for meta in own or []}
            for sibling in library["rows"]:
                if sibling is not row and not sibling.get("union"):
                    for meta in snapshot.get(sibling["id"]) or []:
                        merged.setdefault(meta["id"], meta)
            ordered = sorted(merged.values(), key=lambda meta: norm(meta["name"]))
            ordered = ordered[:int(row.get("limit") or 3000)]
            if ordered:
                snapshot[row["id"]] = ordered
            else:
                snapshot.pop(row["id"], None)
            print(f"  {row['id']}: {len(ordered)} (all rows)", flush=True)


def fill_row_ids(config: dict) -> dict:
    """Give every row the id the addon reads it by. A row may leave its id out;
    loadCatalogSet() in internal/stremio/catalog_load.go then makes the same one."""
    for library in config["libraries"]:
        for row in library["rows"]:
            name = re.sub(r"[^a-z0-9]+", "-", str(row.get("name") or "").lower()).strip("-")
            row["id"] = str(row.get("id") or "").strip() or f"{str(library.get('id') or '').strip()}-{name}"
    return config


def main() -> int:
    global TOKEN
    parser = argparse.ArgumentParser()
    parser.add_argument("--only", default="", help="comma-separated catalog ids")
    parser.add_argument("--config", default=str(CONFIG))
    parser.add_argument("--out", default=str(OUT))
    parser.add_argument("--merge", action="store_true",
                        help="keep the other rows of the existing --out snapshot (use with --only)")
    parser.add_argument("--availability-state", default="",
                        help="state file for \"available_desc\" rows (read); without it every run guesses")
    parser.add_argument("--availability-state-out", default="",
                        help="where to write the updated state (the refresh script installs it)")
    parser.add_argument("--from-existing", help="apply catalog options to a snapshot without requesting provider data")
    args = parser.parse_args()
    config = fill_row_ids(json.loads(Path(args.config).read_text()))
    if args.from_existing:
        output = json.loads(Path(args.from_existing).read_text())
        catalogs = apply_snapshot_options(config, output["catalogs"])
        build_unions(config, catalogs, {row["id"] for library in config["libraries"] for row in library["rows"]})
        output["catalogs"] = catalogs
        Path(args.out).write_text(json.dumps(output, ensure_ascii=False, separators=(",", ":")) + "\n")
        return 0
    TOKEN = tmdb_token()
    key = mdblist_key()
    global DANISH_POSTERS
    DANISH_POSTERS = config.get("danish_posters") or "titles"
    global DANISH_TITLES
    DANISH_TITLES = bool(config.get("danish_titles"))
    # A top-level "match" (the kids age limit) applies to every library.
    every = config.get("match") or {}
    only = {value.strip() for value in args.only.split(",") if value.strip()}

    rows: list[tuple[dict, dict, dict]] = []
    for library in config["libraries"]:
        for row in library["rows"]:
            if row.get("enabled") is False:
                continue
            if only and row.get("id") not in only:
                continue
            if row.get("episodes"):
                continue  # episode rows are filled by the addon from TMDB
            if row.get("playback"):
                continue  # playback-driven rows are filled by the addon from playback history
            rows.append((library, row, {}))

    print(f"Building {len(rows)} rows from TMDB", flush=True)
    work: list[tuple[dict, dict, list[dict]]] = []
    for library, row, _ in rows:
        kind = "tv" if library["type"] == "series" else "movie"
        if row.get("union") and not row.get("candidates"):
            work.append((library, row, []))  # filled from its sibling rows below
            continue
        # A row with "mdblist": "user/slug" shows that list, in the list's
        # order, instead of a TMDB discover query. The library's filters still
        # apply (e.g. Danske klassikere keeps only films up to 1989), unless
        # the row says "trust_list": true.
        if row.get("mdblist"):
            candidates = []
            for position, entry in enumerate(mdblist_list(row["mdblist"], key)):
                tmdb_id = int((entry.get("ids") or {}).get("tmdb") or entry.get("id") or 0)
                if tmdb_id and not any(int(c["id"]) == tmdb_id for c in candidates):
                    candidates.append({"id": tmdb_id, "list_position": position})
            work.append((library, row, candidates))
            continue
        params = base_params(library, row)
        add_filters(params, {"all": [row_every(every, library, row), row.get("match") or {}]}, kind)
        # A row's own TMDB parameters win over the ones derived from its
        # filters: a Danish "Topfilm" row needs 5,000 IMDb votes but asks TMDB
        # (where Danish films have far fewer votes) with its own low floor.
        for tmdb_key, tmdb_value in (row.get("tmdb") or {}).items():
            if tmdb_key != "sort_by":
                params[tmdb_key] = str(tmdb_value)
        # A row's own TMDB sort_by wins: "Alle A–Å" shows titles A–Å but asks
        # TMDB for the most-voted ones.
        params["sort_by"] = str((row.get("tmdb") or {}).get("sort_by") or sort_param(row.get("sort") or "", kind))
        if params["sort_by"] == "vote_average.desc" and "vote_count.gte" not in params:
            params["vote_count.gte"] = "50"
        limit = int(row.get("limit") or 30)
        wanted = int(row.get("candidates") or library.get("candidates") or min(100, max(limit * 3, 60)))
        candidates = discover(kind, params, wanted)
        # Franchise rows and title-only rows need title search; discover can't
        # express "title contains" and some keywords are too sparse.
        terms: list[str] = []
        for node in walk_filters({"all": [row_every(every, library, row), library.get("match") or {}, row.get("match") or {}]}):
            terms.extend(node.get("title_contains_any") or [])
        for term in dict.fromkeys(terms):
            for result in search(kind, term):
                if not any(int(result.get("id") or 0) == int(c.get("id") or 0) for c in candidates):
                    candidates.append(result)
            collection = COLLECTIONS.get(norm(term))
            if collection and kind == "movie":
                try:
                    parts = tmdb_get(f"/collection/{collection}").get("parts") or []
                except Exception as err:
                    print(f"  collection {collection}: {err}", file=sys.stderr)
                    parts = []
                for result in parts:
                    if not any(int(result.get("id") or 0) == int(c.get("id") or 0) for c in candidates):
                        candidates.append(result)
        # A film series row ("collections_any": TMDB collection ids) takes
        # every film of the series as a candidate.
        if kind == "movie":
            for node in walk_filters({"all": [row_every(every, library, row), library.get("match") or {}, row.get("match") or {}]}):
                for collection in node.get("collections_any") or []:
                    try:
                        parts = tmdb_get(f"/collection/{int(collection)}").get("parts") or []
                    except Exception as err:
                        print(f"  collection {collection}: {err}", file=sys.stderr)
                        parts = []
                    for result in parts:
                        if not any(int(result.get("id") or 0) == int(c.get("id") or 0) for c in candidates):
                            candidates.append(result)
        # MDBList lists (e.g. Common Sense Media age lists) add candidates;
        # each title still has to pass the library's filters and age limit.
        for path in library.get("mdblist") or []:
            have = {int(c.get("id") or 0) for c in candidates}
            for entry in mdblist_list(path, key):
                tmdb_id = int((entry.get("ids") or {}).get("tmdb") or entry.get("id") or 0)
                if tmdb_id and tmdb_id not in have:
                    have.add(tmdb_id)
                    candidates.append({"id": tmdb_id})
        # Hand-picked titles ("curated" TMDB ids) are always candidates and
        # may be unrated; a rating they do have still counts.
        for tmdb_id in library.get("curated") or []:
            if not any(int(c.get("id") or 0) == int(tmdb_id) for c in candidates):
                candidates.append({"id": int(tmdb_id), "curated": True})
        work.append((library, row, candidates))

    pending = sorted({("tv" if library["type"] == "series" else "movie", int(c.get("id") or 0))
                      for library, _, candidates in work for c in candidates if c.get("id")})
    pending = [pair for pair in pending if pair not in detail_cache]
    print(f"Loading {len(pending)} TMDB titles", flush=True)
    def prefetch(pair):
        try:
            tmdb_details(*pair)
        except Exception as err:
            print(f"  tmdb {pair[0]}/{pair[1]}: {err}", file=sys.stderr)
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
        list(pool.map(prefetch, pending))

    all_details: dict[tuple[str, int], dict] = {}
    def load(pair):
        library, row, candidates = pair
        kind = "tv" if library["type"] == "series" else "movie"
        loaded = []
        for candidate in candidates:
            tmdb_id = int(candidate.get("id") or 0)
            if not tmdb_id:
                continue
            try:
                details = tmdb_details(kind, tmdb_id)
            except Exception as err:
                print(f"  tmdb {kind}/{tmdb_id}: {err}", file=sys.stderr)
                continue
            item = item_from_details(details, kind)
            if item:
                if "list_position" in candidate:
                    item = dict(item, list_position=candidate["list_position"])
                loaded.append(item)
        return loaded

    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
        loaded_lists = list(pool.map(load, work))

    unique: dict[tuple[str, str], dict] = {}
    for items in loaded_lists:
        for item in items:
            unique[(item["type"], item["id"])] = item
    print(f"Enriching {len(unique)} unique titles with MDBList", flush=True)
    enrich_mdblist(list(unique.values()), key)
    today = date.today().isoformat()
    available = Availability(args.availability_state, today)
    available.observe(list(unique.values()))

    snapshot: dict[str, list[dict]] = {}
    for (library, row, _), items in zip(work, loaded_lists):
        curated = {int(value) for value in library.get("curated") or []}
        filtered = []
        seen = set()
        for item in items:
            enriched = unique.get((item["type"], item["id"]), item)
            # Titles are shared between libraries; only this one's hand-picked
            # list makes a title curated here.
            enriched = dict(enriched, curated=enriched.get("tmdb_id") in curated)
            if "list_position" in item:
                enriched["list_position"] = item["list_position"]
            if enriched["id"] in seen:
                continue
            if not enriched.get("year"):
                continue
            # Not yet released titles wait, unless picked by hand (this
            # year's julekalendere are listed the day before they start).
            if enriched.get("release_date") and enriched["release_date"] > today and not enriched["curated"]:
                continue
            # A hand-curated list ("trust_list": true on an "mdblist" row) is
            # taken as it is: the library's own rule (Julefilm wants "jul" in
            # the title or a Christmas keyword) would drop films such as
            # Nøddebo præstegård. The top-level rule and the row's own still apply.
            library_match = {} if row.get("trust_list") and row.get("mdblist") else library.get("match") or {}
            if not matches_filter({"all": [row_every(every, library, row), library_match, row.get("match") or {}]}, enriched):
                continue
            seen.add(enriched["id"])
            filtered.append(enriched)
        if row.get("sort") == "available_desc":
            # "available_in": the countries whose home release counts; a row
            # for small children wants the Danish one (Danish voices).
            countries = row.get("available_in") or ["DK"]
            filtered.sort(key=lambda value: available.key(value, countries))
        else:
            filtered.sort(key=lambda value: sort_key(value, row.get("sort") or ""))
        limit = int(row.get("limit") or 30)
        meta = []
        for item in filtered[:limit]:
            entry = {
                "id": item["id"],
                "tmdb_id": item["tmdb_id"],
                "type": item["type"],
                "name": item["name"],
                "poster": item["poster"],
                "releaseInfo": item["releaseInfo"],
                "imdbRating": round(item["imdb_rating"] or item["rating"], 1) or None,
                "genres": item["genres"][:4],
                "description": item["overview"][:500],
                "language": item.get("language") or "",
            }
            if item.get("background"):
                entry["background"] = item["background"]
            # Kept for the catalog linter: the age the filter used, so kids
            # rows can be checked against their library's max_age.
            if item.get("age") is not None:
                entry["age"] = int(item["age"])
            meta.append(entry)
        if meta:
            snapshot[row["id"]] = meta
        print(f"  {row['id']}: {len(meta)}/{len(filtered)}", flush=True)

    if args.merge and Path(args.out).exists():
        # Rebuild only the --only rows; every other row stays as it was.
        previous = json.loads(Path(args.out).read_text()).get("catalogs") or {}
        built = {row["id"] for _, row, _ in rows}
        snapshot = {**{k: v for k, v in previous.items() if k not in built}, **snapshot}
    snapshot = apply_snapshot_options(config, snapshot)
    build_unions(config, snapshot, {row["id"] for _, row, _ in work})
    output = {
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "source": "tmdb+mdblist",
        "catalogs": snapshot,
    }
    Path(args.out).write_text(json.dumps(output, ensure_ascii=False, separators=(",", ":")) + "\n")
    print(f"Wrote {len(snapshot)} catalogs to {args.out}")
    available.write(args.availability_state_out, prune=not only)
    return 0


if __name__ == "__main__":
    try:
        TOKEN = ""
        raise SystemExit(main())
    except KeyboardInterrupt:
        raise SystemExit(130)
