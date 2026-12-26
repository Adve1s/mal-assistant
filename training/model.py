"""Trains the ratings model (EASE), and reads and writes its file."""

import struct
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass

import numpy as np
import scipy.linalg
import scipy.sparse as sp

MAGIC = b"MODEL\0\0\1"


@dataclass(frozen=True)
class Model:
    """The weight of candidate columns[i, k] for rated anime i is weights[i, k] * scales[i]."""

    ids: np.ndarray  # int32, MAL IDs, ascending
    scales: np.ndarray  # float32
    columns: np.ndarray  # uint16, ascending in each row
    weights: np.ndarray  # int8

    def matrix(self):
        """Rated anime x candidates."""
        n, kept = self.columns.shape
        values = (self.weights * self.scales[:, None]).ravel()
        return sp.csr_matrix((values, self.columns.ravel().astype(np.int32), np.arange(n + 1) * kept), shape=(n, n))

    def save(self, path):
        """Little-endian: magic, number of anime, weights for each anime, then the four arrays."""
        n, kept = self.columns.shape
        with open(path, "wb") as f:
            f.write(MAGIC + struct.pack("<II", n, kept))
            for array, kind in zip((self.ids, self.scales, self.columns, self.weights), ("<i4", "<f4", "<u2", "i1")):
                f.write(array.astype(kind).tobytes())

    @staticmethod
    def load(path):
        data = path.read_bytes()
        if data[:8] != MAGIC:
            raise ValueError(f"{path} isn't a model file")
        n, kept = struct.unpack_from("<II", data, 8)
        arrays, at = [], 16
        for kind, shape in (("<i4", (n,)), ("<f4", (n,)), ("<u2", (n, kept)), ("i1", (n, kept))):
            array = np.frombuffer(data, kind, int(np.prod(shape)), at).reshape(shape)
            arrays.append(array)
            at += array.nbytes
        if at != len(data):
            raise ValueError(f"{path} has the wrong size")
        return Model(*arrays)


def train(data, settings):
    ratings = training_ratings(data, settings)
    count = np.bincount(ratings.indices, minlength=len(data.ids))
    kept = np.flatnonzero((count >= settings.min_anime_ratings) & (data.mal_score > 0))
    kept = kept[np.argsort(data.ids[kept])]
    evidence, liked = evidence_matrices(ratings, settings)
    del ratings
    weights = ease(evidence[:, kept], liked[:, kept], data.franchise[kept], settings.regularisation)
    # Leaves more of the kept weights for anime that can be recommended.
    weights[:, ~data.can_be_picked[kept]] = 0
    return compress(data.ids[kept], weights, settings.kept_weights)


def training_ratings(data, settings):
    n = np.diff(data.ratings.indptr)[data.train]
    return data.ratings[data.train[(n >= settings.min_user_ratings) & (n <= settings.max_user_ratings)]]


def evidence_matrices(ratings, settings):
    """Returns what each rating counts for, and the same with only the liked anime.

    Every user must have at least one rating.
    """
    n = np.diff(ratings.indptr)
    # Sums of whole numbers are exact here, as they are in the server.
    average = np.repeat(np.add.reduceat(ratings.data, ratings.indptr[:-1], dtype=np.float64) / n, n)
    liked = ratings.data >= average - settings.margin
    values = evidence(ratings.data, average, liked, settings).astype(np.float32)

    def part(mask):
        indptr = np.concatenate([[0], np.cumsum(mask)])[ratings.indptr].astype(np.int32)
        return sp.csr_matrix((values[mask], ratings.indices[mask], indptr), shape=ratings.shape)

    return part(values != 0), part(liked)


def evidence(score, average, liked, settings):
    return np.where(liked, 1 + settings.score_weight * (score - average), settings.other_weight)


def ease(evidence, liked, franchise, regularisation):
    """Returns the weights, rated anime x candidates, that best predict liked from evidence.

    The weights within a franchise are 0: the site never recommends from a franchise the visitor
    has started, so a candidate must be predicted from other franchises only.
    """
    n = evidence.shape[1]
    inverse = _products(evidence, evidence)
    inverse[np.diag_indices(n)] += regularisation
    # 32 bits are enough: the error is far below that of the 8-bit weights.
    inverse = scipy.linalg.inv(inverse, overwrite_a=True, check_finite=False, assume_a="pos")
    # By column, because the loop below works on columns.
    weights = np.asfortranarray(inverse @ _products(evidence, liked))
    order = np.argsort(franchise, kind="stable")
    for own in np.split(order, np.flatnonzero(np.diff(franchise[order])) + 1):
        block = np.ix_(own, own)
        excess = np.linalg.solve(inverse[block].astype(np.float64), weights[block].astype(np.float64))
        # The inverse is symmetric, and reading its rows is faster.
        weights[:, own] -= inverse[own].T @ excess.astype(np.float32)
        weights[block] = 0
    return np.ascontiguousarray(weights)


def _products(a, b):
    """a.T @ b as a full matrix."""
    rows = a.T.tocsr()
    result = np.empty((a.shape[1], b.shape[1]), np.float32)

    def multiply(i):
        result[i : i + 64] = (rows[i : i + 64] @ b).toarray()

    with ThreadPoolExecutor() as pool:
        list(pool.map(multiply, range(0, len(result), 64)))
    return result


def compress(ids, weights, kept):
    """Keeps the largest weights of each row by absolute value, as 8-bit numbers."""
    kept = min(kept, len(ids))
    columns = np.sort(np.argpartition(-np.abs(weights), kept - 1, axis=1)[:, :kept], axis=1)
    values = np.take_along_axis(weights, columns, axis=1)
    scales = np.maximum(np.abs(values).max(axis=1), 1e-9) / 127
    return Model(
        ids.astype(np.int32),
        scales.astype(np.float32),
        columns.astype(np.uint16),
        np.round(values / scales[:, None]).astype(np.int8),
    )
