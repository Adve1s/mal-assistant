"""Reads the server's SQLite catalogue."""

import json
import sqlite3
from collections import defaultdict
from dataclasses import dataclass

import numpy as np

# The relations that make a franchise (docs/SPEC.md).
FRANCHISE_RELATIONS = {
    "sequel", "prequel", "side_story", "parent_story", "summary", "full_story", "alternative_version",
}
# The relations to what should be watched first.
EARLIER_RELATIONS = {"prequel", "parent_story", "full_story"}
TYPES = {"tv", "ona", "ova", "movie", "special", "tv_special"}
EXPLICIT_GENRES = {12, 49}  # Hentai, Erotica


@dataclass(frozen=True)
class Anime:
    id: int
    title: str
    english_title: str
    japanese_title: str
    synonyms: list[str]
    start_date: str
    score: float  # 0 when there is none
    popularity: int  # 1 is the most popular
    list_users: int
    type: str
    status: str  # finished_airing, currently_airing or not_yet_aired
    source: str
    rating: str
    genres: list[int]
    studios: list[int]


def load(path):
    """Returns all anime, most popular first, with the franchise number of each and whether it is a start."""
    # Without mode=ro, SQLite would create a missing file.
    db = sqlite3.connect(f"{path.resolve().as_uri()}?mode=ro", uri=True)
    try:
        rows = db.execute("""
            SELECT id, title, english_title, japanese_title, synonyms, start_date, score, popularity,
                list_users, type, status, source, rating, genres, studios
            FROM anime ORDER BY popularity, id""").fetchall()
        relations = db.execute("SELECT anime_id, related_id, type FROM relations").fetchall()
    finally:
        db.close()

    def ids(named):
        return [x["id"] for x in json.loads(named)]

    anime = [Anime(*r[:4], json.loads(r[4]), *r[5:13], ids(r[13]), ids(r[14])) for r in rows]
    links = [(a, b) for a, b, kind in relations if kind in FRANCHISE_RELATIONS]
    earlier = [(a, b) for a, b, kind in relations if kind in EARLIER_RELATIONS]
    return anime, franchises([a.id for a in anime], links), starts(anime, earlier)


def may_be_picked(a):
    """The product rules that need no relations."""
    return (
        a.type in TYPES and a.status != "not_yet_aired" and a.rating != "rx" and not EXPLICIT_GENRES & set(a.genres)
    )


def starts(anime, links):
    """Marks anime where nothing reachable through the links started airing earlier."""
    dates = {a.id: a.start_date for a in anime}
    linked = defaultdict(list)
    for a, b in links:
        # MAL can link to an anime it no longer lists.
        if a in dates and b in dates:
            linked[a].append(b)

    def is_start(a):
        reached, todo = {a.id}, [a.id]
        while todo:
            for b in linked[todo.pop()]:
                if b not in reached:
                    if before(dates[b], a.start_date):
                        return False
                    reached.add(b)
                    todo.append(b)
        return True

    return np.array([is_start(a) for a in anime])


def before(a, b):
    """Compares only what both dates have: 2023 isn't before 2023-04-01."""
    n = min(len(a), len(b))
    return a[:n] < b[:n]


def franchises(ids, links):
    """Numbers the groups of anime connected by links, directly or through others."""
    parent = {i: i for i in ids}

    def find(i):
        while parent[i] != i:
            parent[i] = parent[parent[i]]
            i = parent[i]
        return i

    for a, b in links:
        # MAL can link to an anime it no longer lists.
        if a in parent and b in parent:
            parent[find(a)] = find(b)
    return np.unique([find(i) for i in ids], return_inverse=True)[1]
