#!/usr/bin/env python3
"""Pick the posters, official network logos and hero backdrops for Nuvio collection tiles.

Usage: prepare.py <addon base url incl. token> <tmdb token file> <out.json>
"""
import json, os, sys, urllib.parse, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
addon, token_file, out_path = sys.argv[1].rstrip("/"), sys.argv[2], sys.argv[3]
tmdb_token = open(token_file).read().strip()
picks = json.load(open(os.path.join(HERE, "picks.json")))
TMDB_IMG = "https://image.tmdb.org/t/p/"


def fetch(url, headers=None, timeout=60):
    req = urllib.request.Request(url, headers=headers or {})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def tmdb(path):
    return fetch("https://api.themoviedb.org/3" + path, {"Authorization": "Bearer " + tmdb_token}, 30)


def best(images, langs):
    for lang in langs:
        found = [i for i in images if i.get("iso_639_1") == lang]
        if found:
            return max(found, key=lambda i: i["vote_average"] * 10 + i["vote_count"])["file_path"]
    return None


def tmdb_art(meta):
    kind = "tv" if meta.get("type") == "series" else "movie"
    mid = meta["id"]
    if mid.startswith("tt"):
        found = tmdb(f"/find/{mid}?external_source=imdb_id")
        results = found[kind + "_results"] or found["movie_results"] or found["tv_results"]
        if not results:
            return None, None
        tid = results[0]["id"]
    elif mid.startswith("tmdb:"):
        tid = int(mid.split(":")[1])
    else:
        return meta.get("poster"), meta.get("background")
    images = tmdb(f"/{kind}/{tid}/images?include_image_language=da,null,en")
    poster = best(images["posters"], ["da", None, "en"])
    backdrop = best(images["backdrops"], [None]) or best(images["backdrops"], ["da", "en"])
    return (TMDB_IMG + "w780" + poster if poster else meta.get("poster"),
            TMDB_IMG + "w1280" + backdrop if backdrop else None)


def tmdb_network_logo(hub):
    # Official vector SVG from TMDB (highest possible sharpness at any size).
    logo_path = hub.get("logo_path") or ""
    if logo_path:
        return TMDB_IMG + "original" + logo_path
    nid = hub.get("network_id")
    if not nid:
        return ""
    try:
        imgs = tmdb(f"/network/{nid}/images").get("logos") or []
        svgs = [i for i in imgs if i.get("file_type") == ".svg"]
        pick = (svgs or imgs)[0] if (svgs or imgs) else None
        if pick and pick.get("file_path"):
            fp = pick["file_path"]
            if pick.get("file_type") == ".svg" and fp.endswith(".png"):
                fp = fp[:-4] + ".svg"
            return TMDB_IMG + "original" + fp
    except Exception as err:
        print(f"network {nid}: logo lookup failed ({err})", file=sys.stderr)
    return ""


themes = picks.get("_themes") or {}
hubs = picks.get("_hubs") or {}
kids_hubs = picks.get("_kids_hubs") or {}

tiles = []
for collection in fetch(addon + "/collections.json"):
    kids = collection["id"] == "media-manager-kids"
    kids_hub = collection["id"] == "media-manager-kids-hubs"
    streaming_hub = collection["id"] == "media-manager-streaming"
    library = kids or collection["id"] == "media-manager-libraries"
    kicker = "Børn" if (kids or kids_hub) else "Bibliotek" if library else collection["title"]
    for folder in collection["folders"]:
        metas, seen = [], set()
        for source in folder["sources"][:12]:
            try:
                rows = fetch(f"{addon}/catalog/{urllib.parse.quote(source['type'], safe='')}/{source['catalogId']}.json").get("metas", [])
            except Exception as err:  # a broken row must not stop the other tiles
                print(f"{folder['id']}: row {source['catalogId']} skipped ({err})", file=sys.stderr)
                continue
            for m in rows:
                if m.get("poster") and m["id"] not in seen:
                    seen.add(m["id"])
                    metas.append(m)
        if streaming_hub or kids_hub:
            hub = (kids_hubs if kids_hub else hubs).get(folder["id"]) or {}
            hero = None
            for m in metas[:3]:
                _, backdrop = tmdb_art(m)
                if backdrop:
                    hero = backdrop
                    break
            logo_url = tmdb_network_logo(hub)
            logo_svg = ""
            if logo_url and hub.get("white_ink") and logo_url.endswith(".svg"):
                try:
                    with urllib.request.urlopen(logo_url, timeout=20) as r:
                        logo_svg = r.read().decode("utf-8", "ignore")
                except Exception as err:
                    print(f"{folder['id']}: svg inline failed ({err})", file=sys.stderr)
            tiles.append({
                "id": folder["id"],
                "title": folder["title"],
                "kicker": "Kanaler & Studier" if kids_hub else "Streaming",
                "sub": hub.get("sub") or "Serier & film",
                "style": "kids-hub" if kids_hub else "hub",
                "logo_url": logo_url,
                "logo_svg": logo_svg,
                "invert": bool(hub.get("invert", True)),
                "rounded": bool(hub.get("rounded", False)),
                "hero": hero,
                "color": hub.get("color", "#2f8cff"),
                "theme": {k: hub[k] for k in ("c1", "c2", "glow", "accent") if k in hub},
            })
            print(f"{folder['id']}: hub logo={'yes' if logo_url else 'no'} hero={'yes' if hero else 'no'}")
            continue
        if library:
            by_name = {m["name"]: m for m in metas}
            chosen = [by_name[n] for n in picks.get(folder["id"], []) if n in by_name]
            rest = sorted((m for m in metas if m not in chosen), key=lambda m: -float(m.get("imdbRating") or 0))
            chosen = (chosen + rest)[:3]
        else:
            chosen = metas[:3]
        if len(chosen) < 3:
            print(f"{folder['id']}: only {len(chosen)} posters, tile skipped", file=sys.stderr)
            continue
        posters, hero = [], None
        for i, m in enumerate(chosen):
            poster, backdrop = tmdb_art(m) if library else (m["poster"], None)
            posters.append(poster or m["poster"])
            if i == 0 and library:
                hero = backdrop
        theme = themes.get(folder["id"]) or {}
        tile_kicker = "Unge" if kids and folder["id"].startswith("mm-unge-") else (theme.get("kicker") or kicker)
        tiles.append({
            "id": folder["id"],
            "title": folder["title"],
            "tile_title": picks.get("_titles", {}).get(folder["id"], folder["title"]),
            "kicker": tile_kicker,
            "posters": posters,
            "hero": hero,
            "style": "kids" if kids else "",
            "color": picks.get("_colors", {}).get(folder["id"], ""),
            "theme": {k: theme[k] for k in ("c1", "c2", "glow", "accent") if k in theme},
        })
        print(f"{folder['id']}: {', '.join(m['name'] for m in chosen)}")
json.dump(tiles, open(out_path, "w"), ensure_ascii=False, indent=1)
