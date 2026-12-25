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
    """The weight of candidate columns[i, k] for liked anime i is weights[i, k] * scales[i]."""

    ids: np.ndarray  # int32, MAL IDs, ascending
    scales: np.ndarray  # float32
    columns: np.ndarray  # uint16, ascending in each row
    weights: np.ndarray  # int8

    def matrix(self):
        """Liked anime x candidates."""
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
    ratings = _training_ratings(data, settings)
    count = np.bincount(ratings.indices, minlength=len(data.ids))
    kept = np.flatnonzero((count >= settings.min_anime_ratings) & (data.mal_score > 0))
    kept = kept[np.argsort(data.ids[kept])]
    liked = liked_matrix(ratings, settings.train_liked, data.relative_mal_score)[:, kept]
    del ratings
    return compress(data.ids[kept], ease(liked, settings.regularisation), settings.kept_weights)


def _training_ratings(data, settings):
    n = np.diff(data.ratings.indptr)[data.train]
    return data.ratings[data.train[(n >= settings.min_user_ratings) & (n <= settings.max_user_ratings)]]


def liked_matrix(ratings, liked, relative_mal_score):
    """1 for each rating that counts as liked, for users with at least one rating."""
    n = np.diff(ratings.indptr)
    # Sums of whole numbers are exact here, as they are in the server.
    average = np.add.reduceat(ratings.data, ratings.indptr[:-1], dtype=np.float64) / n
    keep = ratings.data >= liked.threshold(np.repeat(average, n), relative_mal_score[ratings.indices])
    indptr = np.concatenate([[0], np.cumsum(keep)])[ratings.indptr].astype(np.int32)
    indices = ratings.indices[keep]
    return sp.csr_matrix((np.ones(len(indices), np.float32), indices, indptr), shape=ratings.shape)


def ease(liked, regularisation):
    """Returns the weights, liked anime x candidates."""
    n = liked.shape[1]
    by_anime = liked.T.tocsr()
    together = np.empty((n, n), np.float32)  # Users who like both.

    def count(i):
        together[i : i + 64] = (by_anime[i : i + 64] @ liked).toarray()

    with ThreadPoolExecutor() as pool:
        list(pool.map(count, range(0, n, 64)))
    together[np.diag_indices(n)] += regularisation
    # 32 bits are enough: the error is far below that of the 8-bit weights.
    inverse = scipy.linalg.inv(together, overwrite_a=True, check_finite=False, assume_a="pos")
    weights = inverse / -np.diag(inverse)
    np.fill_diagonal(weights, 0)
    return weights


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
