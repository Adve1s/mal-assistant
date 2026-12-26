"""Measures how many hidden favourites the model finds, as docs/SPEC.md defines it.

What is hidden, and what counts as a favourite, is the same for every variant.
"""

from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass

import numpy as np
import scipy.sparse as sp

from model import evidence_matrices
from net import preference

TOP = 20
WELL_KNOWN = 500


@dataclass(frozen=True)
class Result:
    """Share of the favourites found for each user, NaN where there are none to find."""

    all: np.ndarray
    lesser_known: np.ndarray  # only anime outside the 500 most popular
    top: np.ndarray  # only the user's top favourites

    def __str__(self):
        parts = zip(("all", "lesser-known", "top favourites"), (self.all, self.lesser_known, self.top))
        return ", ".join(f"{name} {np.nanmean(v):.1%} ± {standard_error(v):.1%}" for name, v in parts)


def standard_error(values):
    values = values[~np.isnan(values)]
    return values.std() / np.sqrt(len(values))


def hide(ratings, franchise, seed=0):
    """Splits each user's ratings into visible ones and those of a quarter of the franchises, at least 3.

    A visitor hasn't seen any part of what the site recommends. Hiding single anime would test
    mostly franchises of which the user rated only one, because the others are rarely hidden whole.
    """
    users = np.repeat(np.arange(ratings.shape[0]), np.diff(ratings.indptr))
    width = franchise.max() + 1
    rated, of_rating = np.unique(users.astype(np.int64) * width + franchise[ratings.indices], return_inverse=True)
    user = rated // width
    count = np.bincount(user, minlength=ratings.shape[0])
    order = np.lexsort((np.random.default_rng(seed).random(len(rated)), user))
    place = np.empty(len(rated), int)
    place[order] = np.arange(len(rated)) - (np.cumsum(count) - count)[user]
    hidden = (place < np.maximum(3, count // 4)[user])[of_rating]
    return _part(ratings, ~hidden), _part(ratings, hidden)


def shorten(ratings, length, seed=0):
    """Splits each user's ratings into this many visible ones and the rest, as if the list were short."""
    users = np.repeat(np.arange(ratings.shape[0]), np.diff(ratings.indptr))
    order = np.lexsort((np.random.default_rng(seed).random(ratings.nnz), users))
    place = np.empty(ratings.nnz, int)
    place[order] = np.arange(ratings.nnz) - ratings.indptr[users]
    return _part(ratings, place < length), _part(ratings, place >= length)


def _part(ratings, mask):
    indptr = np.concatenate([[0], np.cumsum(mask)])[ratings.indptr]
    return sp.csr_matrix((ratings.data[mask], ratings.indices[mask], indptr), shape=ratings.shape)


def find_favourites(visible, hidden, franchise, known=None):
    """Returns two users x anime arrays: the favourites, and which anime can be picked.

    A favourite is a hidden anime scored above the user's average, from a franchise with no
    visible rating. The average is over known, by default the visible ratings.
    """
    known = visible if known is None else known
    in_franchise = sp.csr_matrix((np.ones(len(franchise)), (np.arange(len(franchise)), franchise)))
    seen = (visible != 0) @ in_franchise
    allowed = seen.toarray()[:, franchise] == 0
    average = np.asarray(known.sum(axis=1, dtype=np.float64)).ravel() / np.diff(known.indptr)
    return (hidden.toarray() > average[:, None]) & allowed, allowed


def top_favourites(known, hidden):
    """Marks the hidden anime scored at least a standard deviation above the average."""
    n = np.diff(known.indptr)
    average = np.asarray(known.sum(axis=1, dtype=np.float64)).ravel() / n
    squares = np.asarray(known.astype(np.float64).power(2).sum(axis=1)).ravel() / n
    spread = np.sqrt(np.maximum(squares - average**2, 0))
    return hidden.toarray() >= (average + spread)[:, None]


def found(scores, favourites, allowed, top=TOP):
    """Returns favourites in the top picks / min(top, favourites) for each user."""
    scores = np.where(allowed, scores, -np.inf)
    picks = np.argpartition(-scores, top - 1, axis=1)[:, :top]
    hits = np.take_along_axis(favourites & allowed & np.isfinite(scores), picks, axis=1).sum(axis=1)
    total = np.minimum(favourites.sum(axis=1), top)
    return np.divide(hits, total, out=np.full(len(hits), np.nan), where=total > 0)


class Franchises:
    """Turns arrays of users x anime into users x franchises."""

    def __init__(self, franchise):
        self.order = np.argsort(franchise, kind="stable")
        self.first = np.flatnonzero(np.diff(franchise[self.order], prepend=-1))

    def best(self, values):
        return np.maximum.reduceat(values[:, self.order], self.first, axis=1)

    def found(self, scores, favourites, allowed):
        """Like found, with one pick for each franchise: its highest-scoring anime."""
        scores = np.where(allowed, scores, -np.inf)
        best = self.best(scores)
        hits = self.best(np.where(favourites, scores, -np.inf)) == best
        picks = np.argpartition(-best, TOP - 1, axis=1)[:, :TOP]
        hits = np.take_along_axis(hits & np.isfinite(best), picks, axis=1).sum(axis=1)
        total = np.minimum(self.best(favourites & allowed).sum(axis=1), TOP)
        return np.divide(hits, total, out=np.full(len(hits), np.nan), where=total > 0)


def evaluate(data, users, score, length=None, batch=250):
    """score maps visible ratings to a users x anime array, -inf for anime it can't pick.

    With a length, only that many ratings of each user are visible.
    """
    ratings = data.ratings[users]
    visible, hidden = shorten(ratings, length) if length else hide(ratings, data.franchise)
    known = ratings if length else visible
    enough = np.diff(visible.indptr) >= 5
    visible, hidden, known = visible[enough], hidden[enough], known[enough]
    lesser_known = data.popularity > WELL_KNOWN
    franchises = Franchises(data.franchise)

    def measure(i):
        rows, hidden_rows, known_rows = (m[i : i + batch] for m in (visible, hidden, known))
        favourites, allowed = find_favourites(rows, hidden_rows, data.franchise, known_rows)
        allowed &= data.can_be_picked
        favourites &= allowed
        measured = franchises.best(favourites).sum(axis=1) >= 2
        scores = score(rows)
        return np.array([
            franchises.found(scores, favourites, allowed),
            franchises.found(scores, favourites & lesser_known, allowed & lesser_known),
            franchises.found(scores, favourites & top_favourites(known_rows, hidden_rows), allowed),
        ])[:, measured]

    # Few threads, because each needs about 300 MB.
    with ThreadPoolExecutor(4) as pool:
        return Result(*np.concatenate(list(pool.map(measure, range(0, visible.shape[0], batch))), axis=1))


def model_scorer(data, model, net, settings):
    """Scores like the server. Without a net, only the linear model counts."""
    order = np.argsort(data.ids)
    column = order[np.searchsorted(data.ids, model.ids, sorter=order)]
    weights = model.matrix()

    def score(visible):
        evidence = evidence_matrices(visible, settings)[0][:, column]
        linear = (evidence @ weights).toarray() * settings.linear_weight
        scores = np.full(visible.shape, -np.inf, np.float32)
        if net is None:
            scores[:, column] = linear
            return scores
        n = np.diff(visible.indptr)
        average = np.repeat(np.asarray(visible.sum(axis=1, dtype=np.float64)).ravel() / n, n)

        def part(values):
            return sp.csr_matrix((values, visible.indices, visible.indptr), shape=visible.shape)[:, column]

        watched, preferences = part(np.ones(visible.nnz, np.float32)), part(preference(visible.data, average).astype(np.float32))
        candidates = np.searchsorted(model.ids, net.candidates)
        scores[:, column[candidates]] = linear[:, candidates] + net.scores(watched, preferences)
        return scores

    return score


def popularity_scorer(data):
    return lambda visible: np.broadcast_to(data.list_users.astype(np.float32), visible.shape)
