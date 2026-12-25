"""Reads the server's SQLite catalogue."""

import json
import sqlite3
from dataclasses import dataclass

import numpy as np

# The relations that make a franchise (docs/SPEC.md).
FRANCHISE_RELATIONS = {
    "sequel", "prequel", "side_story", "parent_story", "summary", "full_story", "alternative_version",
}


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
    """Returns all anime, most popular first, and the franchise number of each."""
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
    return anime, franchises([a.id for a in anime], links)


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
