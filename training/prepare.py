"""Matches the ratings dataset to the catalogue and splits its users into groups.

The result is cached in data/ and made again when an input or this code changes.
"""

import hashlib
import json
import os
import re
import unicodedata
from collections import defaultdict
from dataclasses import dataclass
from pathlib import Path

import numpy as np
import scipy.sparse as sp

import catalogue

HERE = Path(__file__).parent
DATA = HERE / "data"
CATALOGUE = Path(os.environ.get("CATALOGUE_PATH", DATA / "catalogue.db"))
# The folder with animes.bin and ratings.bin from Kaggle.
DATASET = Path(os.environ.get("DATASET_PATH", Path.home() / "Projects/research-mal-assistant/ds"))

# Users left out of training, in each of the two groups.
HELD_OUT = 10_000


@dataclass(frozen=True)
class Data:
    """Anime are the catalogue's anime that have ratings, most popular first."""

    ratings: sp.csr_matrix  # users x anime, 1-10
    train: np.ndarray  # rows of ratings
    tune: np.ndarray  # held-out users for choosing settings
    final: np.ndarray  # held-out users for checking the chosen model only
    ids: np.ndarray  # MAL IDs
    mal_score: np.ndarray  # 0 when there is none
    popularity: np.ndarray  # rank in the whole catalogue, 1 is the most popular
    list_users: np.ndarray
    franchise: np.ndarray
    key: str  # changes when any of the above does

    @property
    def relative_mal_score(self):
        """MAL's score minus the average one, 0 when there is none."""
        known = self.mal_score > 0
        average = self.mal_score[known].mean() if known.any() else 0
        return np.where(known, self.mal_score - average, 0).astype(np.float32)


def load():
    path = DATA / "prepared.npz"
    key = _inputs_key()
    if path.exists():
        with np.load(path) as f:
            if str(f["key"]) == key:
                return _from_arrays(f)
    print("Preparing the ratings")
    DATA.mkdir(exist_ok=True)
    arrays = _prepare() | {"key": np.array(key)}
    # Renamed when complete, so that a stopped run leaves no broken file.
    unfinished = DATA / "unfinished.npz"
    np.savez(unfinished, **arrays)
    unfinished.replace(path)
    return _from_arrays(arrays)


def _inputs_key():
    h = hashlib.sha256()
    for f in (DATASET / "ratings.bin", DATASET / "animes.bin", CATALOGUE):
        s = f.stat()
        h.update(f"{f.resolve()} {s.st_size} {s.st_mtime_ns}\n".encode())
    for f in ("prepare.py", "catalogue.py"):
        h.update((HERE / f).read_bytes())
    return h.hexdigest()


def _from_arrays(a):
    shape = (len(a["indptr"]) - 1, len(a["ids"]))
    ratings = sp.csr_matrix((a["scores"], a["indices"], a["indptr"]), shape=shape)
    names = ("train", "tune", "final", "ids", "mal_score", "popularity", "list_users", "franchise")
    return Data(ratings, *(a[n] for n in names), key=str(a["key"]))


def _prepare():
    anime, franchise = catalogue.load(CATALOGUE)
    names = {int(k): v for k, v in json.loads((DATASET / "animes.bin").read_bytes()).items()}
    # allow_pickle stays off: a pickle in a downloaded file could run code.
    raw = np.load(DATASET / "ratings.bin", mmap_mode="r")
    count = np.bincount(raw[:, 1], minlength=max(names) + 1)

    matched = match_titles(names, anime)
    kept = np.array(sorted(set(matched.values())))
    column = np.full(len(count), -1, np.int32)
    for dataset_id, i in matched.items():
        column[dataset_id] = np.searchsorted(kept, i)
    print(f"  matched {len(matched)} of {len(names)} titles, with {count[column >= 0].sum() / count.sum():.2%} of the ratings")
    missing = sorted((d for d in names if d not in matched), key=lambda d: -count[d])
    print("  most rated without a match:", ", ".join(f"{names[d][-1]} ({count[d]})" for d in missing[:5]))

    ratings = _to_matrix(raw, column, len(kept))
    train, tune, final = split_users(ratings)
    print(f"  {ratings.nnz:,} ratings of {len(kept):,} anime, {len(train):,} users for training")

    def pick(field):
        return np.array([getattr(anime[i], field) for i in kept])

    return dict(
        scores=ratings.data, indices=ratings.indices, indptr=ratings.indptr,
        train=train, tune=tune, final=final,
        ids=pick("id"), mal_score=pick("score"), popularity=pick("popularity"),
        list_users=pick("list_users"), franchise=franchise[kept],
    )


def _to_matrix(raw, column, width):
    """Users x anime, without unmatched anime and entries that have no score."""
    keep = (column[raw[:, 1]] >= 0) & (raw[:, 2] > 0)
    # Some users have an anime twice, even with different scores. The first one counts.
    cell, first = np.unique(raw[keep, 0].astype(np.int64) * width + column[raw[keep, 1]], return_index=True)
    scores = raw[keep, 2][first].astype(np.uint8)
    users = np.unique(cell // width, return_inverse=True)[1]
    indptr = np.concatenate([[0], np.cumsum(np.bincount(users))]).astype(np.int32)
    return sp.csr_matrix((scores, (cell % width).astype(np.int32), indptr), shape=(len(indptr) - 1, width))


def split_users(ratings, held_out=HELD_OUT):
    """Returns the rows for training, tuning and the final check. Held-out users have 20 to
    1,500 ratings that aren't nearly all the same; the others can't be measured well."""
    n = np.diff(ratings.indptr)
    users = np.repeat(np.arange(len(n)), n)
    scores = ratings.data.astype(np.float64)
    mean = np.bincount(users, scores, len(n)) / n
    spread = np.sqrt(np.maximum(np.bincount(users, scores**2, len(n)) / n - mean**2, 0))
    fit = np.flatnonzero((n >= 20) & (n <= 1500) & (spread > 0.5))
    chosen = np.random.default_rng(0).permutation(fit)[: 2 * held_out]
    train = np.setdiff1d(np.arange(len(n)), chosen)
    return train, np.sort(chosen[:held_out]), np.sort(chosen[held_out:])


def _exact(name):
    return unicodedata.normalize("NFKC", name).strip()


def _loose(name):
    return re.sub(r"[\W_]+", "", _exact(name).casefold())


def match_titles(names, anime):
    """Maps dataset IDs to positions in anime.

    names has the English title, if any, and then MAL's title for each dataset ID. Exact titles
    go first, so that "K-On!" and "K-On!!" stay apart. A looser match counts only when it
    points to one anime, and that one isn't taken.
    """
    titles = [[a.title] for a in anime]
    all_names = [[a.title, a.english_title, a.japanese_title, *a.synonyms] for a in anime]
    mal_title = {d: n[-1:] for d, n in names.items()}

    matched, taken = {}, set()
    for form, dataset_names, anime_names in (
        (_exact, mal_title, titles),
        (_loose, mal_title, titles),
        (_exact, mal_title, all_names),
        (_loose, mal_title, all_names),
        (_exact, names, all_names),
        (_loose, names, all_names),
    ):
        by_name = defaultdict(set)
        for i, own_names in enumerate(anime_names):
            if i not in taken:
                for name in own_names:
                    by_name[form(name)].add(i)
        by_name.pop("", None)
        found = defaultdict(list)
        for dataset_id, own_names in dataset_names.items():
            if dataset_id not in matched:
                candidates = set().union(*(by_name.get(form(n), ()) for n in own_names if n))
                if len(candidates) == 1:
                    found[candidates.pop()].append(dataset_id)
        for i, dataset_ids in found.items():
            if len(dataset_ids) == 1:
                matched[dataset_ids[0]] = i
                taken.add(i)
    return matched
