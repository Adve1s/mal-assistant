"""Measures how many hidden favourites the model finds, as docs/SPEC.md defines it.

What is hidden, and what counts as a favourite, is the same for every variant.
"""

from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass

import numpy as np
import scipy.sparse as sp

from model import liked_matrix

TOP = 20
WELL_KNOWN = 500


@dataclass(frozen=True)
class Result:
    """Share of the favourites found for each user, NaN where there are none to find."""

    all: np.ndarray
    lesser_known: np.ndarray  # only anime outside the 500 most popular

    @property
    def mean_all(self):
        return np.nanmean(self.all)

    @property
    def mean_lesser_known(self):
        return np.nanmean(self.lesser_known)

    def __str__(self):
        return (
            f"all {self.mean_all:.1%} ± {standard_error(self.all):.1%}, "
            f"lesser-known {self.mean_lesser_known:.1%} ± {standard_error(self.lesser_known):.1%}, "
            f"{len(self.all):,} users"
        )


def standard_error(values):
    values = values[~np.isnan(values)]
    return values.std() / np.sqrt(len(values))


def hide(ratings, seed=0):
    """Splits each user's ratings into visible ones and a hidden quarter, at least 5."""
    keys = np.random.default_rng(seed).random(ratings.nnz)
    n = np.diff(ratings.indptr)
    users = np.repeat(np.arange(len(n)), n)
    order = np.lexsort((keys, users))
    place = np.empty(ratings.nnz, int)
    place[order] = np.arange(ratings.nnz) - ratings.indptr[users]
    hidden = place < np.maximum(5, n // 4)[users]

    def part(mask):
        indptr = np.concatenate([[0], np.cumsum(mask)])[ratings.indptr]
        return sp.csr_matrix((ratings.data[mask], ratings.indices[mask], indptr), shape=ratings.shape)

    return part(~hidden), part(hidden)


def find_favourites(visible, hidden, franchise):
    """Returns two users x anime arrays: the favourites, and which anime can be picked.

    A favourite is a hidden anime scored above the average of the visible ratings, from a
    franchise with no visible rating.
    """
    in_franchise = sp.csr_matrix((np.ones(len(franchise)), (np.arange(len(franchise)), franchise)))
    seen = (visible != 0) @ in_franchise
    allowed = seen.toarray()[:, franchise] == 0
    average = np.asarray(visible.sum(axis=1, dtype=np.float64)).ravel() / np.diff(visible.indptr)
    return (hidden.toarray() > average[:, None]) & allowed, allowed


def found(scores, favourites, allowed, top=TOP):
    """Returns favourites in the top picks / min(top, favourites) for each user."""
    scores = np.where(allowed, scores, -np.inf)
    picks = np.argpartition(-scores, top - 1, axis=1)[:, :top]
    hits = np.take_along_axis(favourites & allowed & np.isfinite(scores), picks, axis=1).sum(axis=1)
    total = np.minimum(favourites.sum(axis=1), top)
    return np.divide(hits, total, out=np.full(len(hits), np.nan), where=total > 0)


def evaluate(data, users, score, batch=250):
    """score maps visible ratings to a users x anime array, -inf for anime it can't pick."""
    visible, hidden = hide(data.ratings[users])
    lesser_known = data.popularity > WELL_KNOWN

    def measure(i):
        rows = visible[i : i + batch]
        favourites, allowed = find_favourites(rows, hidden[i : i + batch], data.franchise)
        scores = score(rows)
        measured = favourites.sum(axis=1) >= 2
        both = [found(scores, favourites & only, allowed & only) for only in (True, lesser_known)]
        return np.array(both)[:, measured]

    # Few threads, because each needs about 300 MB.
    with ThreadPoolExecutor(4) as pool:
        return Result(*np.concatenate(list(pool.map(measure, range(0, len(users), batch))), axis=1))


def model_scorer(data, model, settings):
    """Scores like the server: the sum of the weights from each liked anime."""
    column = np.flatnonzero(np.isin(data.ids, model.ids))
    column = column[np.argsort(data.ids[column])]
    weights = model.matrix()

    def score(visible):
        liked = liked_matrix(visible, settings.list_liked, data.relative_mal_score)[:, column]
        scores = np.full(visible.shape, -np.inf, np.float32)
        scores[:, column] = (liked @ weights).toarray()
        return scores

    return score


def popularity_scorer(data):
    return lambda visible: np.broadcast_to(data.list_users.astype(np.float32), visible.shape)
