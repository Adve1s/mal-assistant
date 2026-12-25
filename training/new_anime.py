"""Measures the formula of the New section on older anime that are treated as new.

    uv run new_anime.py

The table also says how many of the real New picks stay the same as without similarity.
Uses the committed model, only to know which anime it doesn't cover.
"""

from collections import Counter, defaultdict
from dataclasses import dataclass

import numpy as np
import scipy.sparse as sp

import catalogue
import prepare
from evaluate import find_favourites, found, standard_error
from model import Model, liked_matrix
from settings import Settings
from train import MODEL

TOP = 10
MIN_LIST_USERS = 10_000
TYPES = {"tv", "ona", "ova", "movie", "special", "tv_special"}
EXPLICIT_GENRES = {12, 49}  # Hentai, Erotica
YEARS = 5
NEW_SINCE = "2025-01-01"
# Anime that started in this period are treated as new. The dataset ends in July 2025.
PRETEND_NEW = ("2023-01-01", "2025-01-01")


@dataclass(frozen=True)
class Formula:
    score: float = 0.5
    similarity: float = 1.0
    genres: float = 0.5
    studios: float = 0.2
    kind: float = 0.15  # source, type and age rating
    year: float = 0.1


VARIANTS = {f"similarity {w:g}": Formula(similarity=w) for w in (0, 0.5, 1, 2)}


class Similarity:
    """Cosine similarity of the catalogue's anime, for each group of features. Rare ones count more."""

    def __init__(self, anime):
        self.genres = _vectors([a.genres for a in anime])
        self.studios = _vectors([a.studios for a in anime])
        self.kind = _vectors([[("source", a.source), ("type", a.type), ("rating", a.rating)] for a in anime])
        self.year = np.array([float(a.start_date[:4] or "nan") for a in anime])

    def between(self, some, others, formula):
        total = np.zeros((len(some), len(others)))
        for weight, v in ((formula.genres, self.genres), (formula.studios, self.studios), (formula.kind, self.kind)):
            total += weight * (v[some] @ v[others].T).toarray()
        apart = self.year[some][:, None] - self.year[others][None]
        # An unknown year is similar to nothing.
        return total + formula.year * np.nan_to_num(np.exp(-((apart / (2 * YEARS)) ** 2)))


def _vectors(features):
    """anime x features, each row of length 1. A feature weighs log(all anime / anime with it)."""
    count = Counter(f for own in features for f in set(own))
    number = {f: i for i, f in enumerate(count)}
    rows = [i for i, own in enumerate(features) for _ in set(own)]
    columns = [number[f] for own in features for f in set(own)]
    weights = [np.log(len(features) / count[f]) for own in features for f in set(own)]
    m = sp.csr_matrix((weights, (rows, columns)), shape=(len(features), len(count)))
    length = np.sqrt(np.asarray(m.multiply(m).sum(axis=1)).ravel())
    return sp.diags_array(1 / np.maximum(length, 1e-9)).tocsr() @ m


def z(values):
    """Standardised over all candidates, which are the last axis."""
    spread = values.std(axis=-1, keepdims=True)
    return (values - values.mean(axis=-1, keepdims=True)) / np.maximum(spread, 1e-9)


def is_candidate(a, since, until="9999"):
    return (
        a.type in TYPES
        and a.status != "not_yet_aired"
        and since <= a.start_date < until
        and a.list_users >= MIN_LIST_USERS
        and a.rating != "rx"
        and not EXPLICIT_GENRES & set(a.genres)
    )


def later_parts(anime, franchise):
    """Marks anime with an earlier one in their franchise: roughly those the rule on sequels blocks."""
    dates = defaultdict(set)
    for a, f in zip(anime, franchise):
        if a.start_date and a.type in TYPES:
            dates[f].add(a.start_date)
    return np.array([any(_before(d, a.start_date) for d in dates[f]) for a, f in zip(anime, franchise)])


def _before(a, b):
    """Compares only what both dates have: 2023 isn't before 2023-04-01."""
    n = min(len(a), len(b))
    return a[:n] < b[:n]


def main():
    data = prepare.load()
    anime, franchise = catalogue.load(prepare.CATALOGUE)
    position = {a.id: i for i, a in enumerate(anime)}
    rated = np.array([position[i] for i in data.ids])  # Positions in the catalogue of data's columns.
    later = later_parts(anime, franchise)
    in_model = set(Model.load(MODEL).ids.tolist())
    similarity = Similarity(anime)

    pretend = np.array([is_candidate(anime[i], *PRETEND_NEW) for i in rated])
    in_period = np.array([PRETEND_NEW[0] <= anime[i].start_date for i in rated])
    real = np.array([i for i, a in enumerate(anime) if is_candidate(a, NEW_SINCE) and a.id not in in_model])

    ratings = data.ratings[data.tune]
    hidden, visible = ratings.multiply(pretend).tocsr(), ratings.multiply(~in_period).tocsr()
    for part in (hidden, visible):
        part.eliminate_zeros()
    enough = np.diff(visible.indptr) >= 5
    hidden, visible = hidden[enough].astype(np.uint8), visible[enough].astype(np.uint8)
    favourites, allowed = find_favourites(visible, hidden, data.franchise)
    measured = (favourites & ~later[rated])[:, pretend].sum(axis=1) >= 2
    liked = liked_matrix(visible[measured], Settings().list_liked, data.relative_mal_score)
    keep = np.diff(liked.indptr) > 0
    liked = liked[keep]
    allowed = allowed[measured][keep][:, pretend] & ~later[rated][pretend]
    favourites = favourites[measured][keep][:, pretend] & allowed
    lesser_known = data.popularity[pretend] > 500

    # Which of the real candidates each user could get.
    seen = np.zeros((len(favourites), franchise.max() + 1), bool)
    users, columns = visible[measured][keep].nonzero()
    seen[users, franchise[rated[columns]]] = True
    real_allowed = ~seen[:, franchise[real]] & ~later[real]

    def scores(candidates, formula):
        list_users = np.array([anime[i].list_users for i in candidates])
        mal_score = np.array([anime[i].score for i in candidates])
        near = liked @ similarity.between(rated, candidates, formula) / np.diff(liked.indptr)[:, None]
        return z(np.log(list_users)) + formula.score * z(mal_score) + formula.similarity * z(near)

    def real_picks(formula):
        s = np.where(real_allowed, scores(real, formula), -np.inf)
        return np.argpartition(-s, TOP - 1, axis=1)[:, :TOP]

    print(f"{len(favourites):,} users, {pretend.sum()} anime treated as new, {len(real)} real candidates")
    print(f"{'':14} {'hits, all':>14} {'hits, lesser-known':>19} {'picks shared':>13}")
    unpersonalised = real_picks(Formula(similarity=0))
    for name, formula in VARIANTS.items():
        s = scores(rated[pretend], formula)
        hits = [found(s, favourites & only, allowed & only, TOP) for only in (True, lesser_known)]
        shared = np.mean([len(np.intersect1d(a, b)) for a, b in zip(real_picks(formula), unpersonalised)])
        cells = [f"{np.nanmean(h):.1%} ± {standard_error(h):.1%}" for h in hits]
        print(f"{name:14} {cells[0]:>14} {cells[1]:>19} {shared:13.1f}")


if __name__ == "__main__":
    main()
