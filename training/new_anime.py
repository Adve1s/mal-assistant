"""Measures the formula of the New section on older anime that are treated as new.

    uv run new_anime.py

The table also says how many of the real New picks a user shares with the unpersonalised ones and
with another user. Uses the committed models. The server's version is in server/internal/recommend/new.go.
"""

from collections import Counter, defaultdict
from dataclasses import dataclass

import numpy as np
import scipy.sparse as sp

import catalogue
import prepare
from catalogue import TYPES, before, may_be_picked
from evaluate import WELL_KNOWN, find_favourites, found, model_scorer, standard_error
from model import Model
from net import Net
from settings import Settings
from train import MODEL, NET

TOP = 10
MIN_LIST_USERS = 10_000
YEARS = 5
NEW_SINCE = "2025"  # As text it comes before 2025-01 and 2025-01-01.
# Anime that started in this period are treated as new. The dataset ends in July 2025.
PRETEND_NEW = ("2023-01-01", "2025-01-01")


@dataclass(frozen=True)
class Formula:
    score: float = 0.5
    taste: float = 0.5
    nearest: int = 50  # Known anime that say how much a user would like a new one.
    typical: int = 30  # The typical visitor has seen this many of the most popular anime.
    # What makes anime similar:
    genres: float = 0.5
    studios: float = 0.2
    kind: float = 0.15  # source, type and age rating
    year: float = 0.1


VARIANTS = {f"taste {w:g}": Formula(taste=w) for w in (0, 0.25, 0.5, 0.75, 1)}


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
        may_be_picked(a)
        and since <= a.start_date < until
        and a.list_users >= MIN_LIST_USERS
        and a.score > 0
    )


def later_parts(anime, franchise):
    """Marks anime with an earlier one in their franchise: roughly those the rule on sequels blocks."""
    dates = defaultdict(set)
    for a, f in zip(anime, franchise):
        if a.start_date and a.type in TYPES:
            dates[f].add(a.start_date)
    return np.array([any(before(d, a.start_date) for d in dates[f]) for a, f in zip(anime, franchise)])


def tastes(scores, typical, near, nearest):
    """How much more each user would like each new anime than a typical visitor would: users x new anime.

    scores are users x known anime, typical is one more row of them, and near has the similarity of
    each new anime to each known one. A new anime gets the average of the known ones most similar to it.
    """
    nearest = min(nearest, near.shape[1])
    neighbours = np.argpartition(-near, nearest - 1, axis=1)[:, :nearest]
    above = z(scores) - z(typical)
    return np.stack([above[:, own].mean(axis=1) for own in neighbours], axis=1)


def main():
    data = prepare.load()
    anime, franchise, _ = catalogue.load(prepare.CATALOGUE)
    position = {a.id: i for i, a in enumerate(anime)}
    rated = np.array([position[i] for i in data.ids])  # Positions in the catalogue of data's columns.
    later = later_parts(anime, franchise)
    model, net = Model.load(MODEL), Net.load(NET)
    in_model = np.isin(data.ids, net.candidates)
    similarity = Similarity(anime)

    pretend = np.array([is_candidate(anime[i], *PRETEND_NEW) for i in rated])
    in_period = np.array([PRETEND_NEW[0] <= anime[i].start_date for i in rated])
    covered = set(net.candidates.tolist())
    real = np.array([i for i, a in enumerate(anime) if is_candidate(a, NEW_SINCE) and a.id not in covered])

    ratings = data.ratings[data.tune]
    hidden, visible = ratings.multiply(pretend).tocsr(), ratings.multiply(~in_period).tocsr()
    for part in (hidden, visible):
        part.eliminate_zeros()
    enough = np.diff(visible.indptr) >= 5
    hidden, visible = hidden[enough].astype(np.uint8), visible[enough].astype(np.uint8)
    favourites, allowed = find_favourites(visible, hidden, data.franchise)
    allowed = allowed[:, pretend] & ~later[rated][pretend]
    favourites = favourites[:, pretend] & allowed
    measured = favourites.sum(axis=1) >= 2
    visible, favourites, allowed = visible[measured], favourites[measured], allowed[measured]
    lesser_known = data.popularity[pretend] > WELL_KNOWN

    # Which of the real candidates each user could get.
    seen = np.zeros((len(favourites), franchise.max() + 1), bool)
    users, columns = visible.nonzero()
    seen[users, franchise[rated[columns]]] = True
    real_allowed = ~seen[:, franchise[real]] & ~later[real]

    score = model_scorer(data, model, net, Settings())
    known = np.flatnonzero(in_model & ~in_period & (data.mal_score > 0))
    user_scores = score(visible)[:, known]
    others = np.random.default_rng(0).permutation(len(favourites))

    def typical_scores(count):
        """Of someone who gave the most popular anime all the same score, which counts like none."""
        columns = np.flatnonzero(np.isin(data.ids, model.ids) & ~in_period)
        columns = columns[np.argsort(data.popularity[columns])][:count]
        ones = np.full(count, 8, np.uint8), (np.zeros(count, int), columns)
        return score(sp.csr_matrix(ones, shape=(1, len(data.ids))))[:, known]

    def scorer(candidates):
        """Returns a function from a formula to the score of each candidate for each user."""
        list_users = z(np.log(np.array([anime[i].list_users for i in candidates])))
        mal_score = z(np.array([anime[i].score for i in candidates]))

        def scores(formula):
            near = similarity.between(candidates, rated[known], formula)
            taste = tastes(user_scores, typical_scores(formula.typical), near, formula.nearest)
            return list_users + formula.score * mal_score + formula.taste * z(taste)

        return scores

    pretend_scores, real_scores = scorer(rated[pretend]), scorer(real)

    def real_picks(formula):
        s = np.where(real_allowed, real_scores(formula), -np.inf)
        return np.argpartition(-s, TOP - 1, axis=1)[:, :TOP]

    def shared(some, others):
        return np.mean([len(np.intersect1d(a, b)) for a, b in zip(some, others)])

    print(f"{len(favourites):,} users, {pretend.sum()} anime treated as new, {len(real)} real candidates")
    print(f"{'':14} {'hits, all':>14} {'hits, lesser-known':>19} {'picks shared: unpersonalised':>29} {'another user':>13}")
    unpersonalised = real_picks(Formula(taste=0))
    for name, formula in VARIANTS.items():
        s = pretend_scores(formula)
        hits = [found(s, favourites & only, allowed & only, TOP) for only in (True, lesser_known)]
        picks = real_picks(formula)
        cells = [f"{np.nanmean(h):.1%} ± {standard_error(h):.1%}" for h in hits]
        print(f"{name:14} {cells[0]:>14} {cells[1]:>19} {shared(picks, unpersonalised):29.1f} {shared(picks, picks[others]):13.1f}")


if __name__ == "__main__":
    main()
