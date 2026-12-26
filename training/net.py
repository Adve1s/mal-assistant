"""The neural net: trains it, runs it, and reads and writes its file.

It gets a part of a user's list and learns to predict the favourites in the hidden part.
PyTorch is only used for training. Net.scores does what the server must do.
"""

import struct
import time
from dataclasses import dataclass

import numpy as np
import scipy.sparse as sp

from model import training_ratings

MAGIC = b"NEURAL\0\1"


@dataclass(frozen=True)
class Net:
    """For n entries that count and are in ids, scored or not, each with a preference p (see preference):

    sum    = (sum of watched[i] + p x liked[i]) / sqrt(sum of 1 + p^2), or all 0 when n is 0
    x      = (sum - its mean) / sqrt(its variance + 1e-5) x gain + shift + length x (ln(1 + 2n) / 4 - 1)
    hidden = x / (1 + e^-x)
    score of candidate c = output[c] . hidden + bias[c]

    The mean and the variance are over the values of sum: variance = mean of (value - mean)^2.

    Each row of watched, liked and output is stored as 8-bit numbers times the row's scale.
    """

    ids: np.ndarray  # int32, MAL IDs of the anime in lists, ascending
    candidates: np.ndarray  # int32, MAL IDs of the candidates, ascending
    gain: np.ndarray  # float32, as are the next three
    shift: np.ndarray
    length: np.ndarray
    bias: np.ndarray
    watched: tuple[np.ndarray, np.ndarray]  # scales as float32, rows as int8
    liked: tuple[np.ndarray, np.ndarray]
    output: tuple[np.ndarray, np.ndarray]

    def scores(self, watched, preferences, kind=np.float32):
        """The first two are lists x ids. watched has a 1 for each entry."""
        total = watched @ _full(self.watched, kind) + preferences @ _full(self.liked, kind)
        n = np.asarray(watched.sum(axis=1))
        squares = np.asarray(preferences.multiply(preferences).sum(axis=1))
        total = total / np.sqrt(np.maximum(n + squares, 1e-6)).reshape(-1, 1).astype(kind)
        centred = total - total.mean(axis=1, keepdims=True)
        x = centred / np.sqrt(total.var(axis=1, keepdims=True) + 1e-5) * self.gain + self.shift
        x = x + self.length * (np.log1p(2 * n) / 4 - 1).reshape(-1, 1).astype(kind)
        return ((x / (1 + np.exp(-x))) @ _full(self.output, kind).T + self.bias).astype(kind)

    def save(self, path):
        """Little-endian: magic, number of ids, candidates and hidden values as uint32, then the
        arrays in the order above, each scale array before its rows. Rows are stored one after another."""
        with open(path, "wb") as f:
            f.write(MAGIC + struct.pack("<III", len(self.ids), len(self.candidates), len(self.gain)))
            for array, (kind, _) in zip(self._arrays(), _layout(0, 0, 0)):
                f.write(array.astype(kind).tobytes())

    def _arrays(self):
        return (
            self.ids, self.candidates, self.gain, self.shift, self.length, self.bias,
            *self.watched, *self.liked, *self.output,
        )

    @staticmethod
    def load(path):
        data = path.read_bytes()
        if data[:8] != MAGIC:
            raise ValueError(f"{path} isn't a net file")
        arrays, at = [], 20
        for kind, shape in _layout(*struct.unpack_from("<III", data, 8)):
            array = np.frombuffer(data, kind, int(np.prod(shape)), at).reshape(shape)
            arrays.append(array)
            at += array.nbytes
        if at != len(data):
            raise ValueError(f"{path} has the wrong size")
        return Net(*arrays[:6], *(tuple(arrays[i : i + 2]) for i in (6, 8, 10)))


def _layout(n, candidates, hidden):
    rows = [("<f4", (n,)), ("i1", (n, hidden))]
    return [
        ("<i4", (n,)), ("<i4", (candidates,)), *[("<f4", (hidden,))] * 3, ("<f4", (candidates,)),
        *rows, *rows, ("<f4", (candidates,)), ("i1", (candidates, hidden)),
    ]


def _full(rows, kind):
    scales, values = rows
    return values * scales[:, None].astype(kind)


def _compress(rows):
    scales = np.maximum(np.abs(rows).max(axis=1), 1e-9) / 127
    return scales.astype(np.float32), np.round(rows / scales[:, None]).astype(np.int8)


def preference(score, average):
    """How much an anime was liked: 0 when it has no score, which is stored as 0."""
    return np.where(score > 0, np.clip(score - average, -3, 3) / 2, 0)


def train(data, ids, settings, seed=0):
    """ids are the anime of the linear model, ascending."""
    import torch
    from torch import nn
    from torch.nn import functional

    torch.manual_seed(seed)
    rng = np.random.default_rng(seed)
    order = np.argsort(data.ids)
    known = order[np.searchsorted(data.ids, ids, sorter=order)]  # Columns of data.
    candidates = np.flatnonzero(data.can_be_picked[known])
    franchise = np.unique(data.franchise[known], return_inverse=True)[1]
    franchises = franchise.max() + 1
    output_of = np.full(len(ids), -1)
    output_of[candidates] = np.arange(len(candidates))
    ratings = _only(training_ratings(data, settings), known)
    batch, hidden = min(settings.net_batch, ratings.shape[0]), settings.net_hidden

    class Module(nn.Module):
        def __init__(self):
            super().__init__()
            self.inputs = nn.Parameter(torch.randn(2 * len(ids), hidden) * 0.02)
            self.norm = nn.LayerNorm(hidden)
            self.length = nn.Linear(1, hidden)
            self.drop = nn.Dropout(settings.net_dropout)
            self.output = nn.Linear(hidden, len(candidates))
            nn.init.normal_(self.output.weight, 0, 0.02)
            nn.init.zeros_(self.output.bias)

        def forward(self, anime, preferences, count):
            weights = torch.stack([torch.ones_like(preferences), preferences], 1).ravel()
            user = torch.repeat_interleave(torch.arange(len(count)), 2 * count)
            size = torch.zeros(len(count)).index_add_(0, user, weights**2).sqrt() + 1e-6
            total = functional.embedding_bag(
                torch.stack([anime, anime + len(ids)], 1).ravel(),
                self.inputs,
                2 * (torch.cumsum(count, 0) - count),
                mode="sum",
                per_sample_weights=weights / size[user],
            )
            length = torch.log1p(2 * count.float())[:, None] / 4 - 1
            return self.output(self.drop(functional.silu(self.norm(total) + self.length(length))))

    net = Module()
    optimiser = torch.optim.Adam(net.parameters(), lr=settings.net_learning_rate)
    started, users = time.time(), np.empty(0, int)
    for step in range(settings.net_steps):
        for group in optimiser.param_groups:
            warm_up = min(1, (step + 1) / 200)
            group["lr"] = settings.net_learning_rate * warm_up * max(0.02, 1 - step / settings.net_steps)
        if len(users) < batch:
            users = rng.permutation(ratings.shape[0])
        rows, users = ratings[np.sort(users[:batch])], users[batch:]
        user = np.repeat(np.arange(batch), np.diff(rows.indptr))
        anime, scores = rows.indices, rows.data.astype(np.float64)

        # Hide whole franchises, as the evaluation does. Some lists become very short.
        share = rng.uniform(0.1, 0.6, batch)
        short = rng.random(batch) < settings.net_short_lists
        share[short] = rng.uniform(0.6, 0.97, short.sum())
        cell = user * franchises + franchise[anime]
        cells, of_rating = np.unique(cell, return_inverse=True)
        is_hidden = (rng.random(len(cells)) < share[cells // franchises])[of_rating]
        seen = ~is_hidden
        count = np.bincount(user[seen], minlength=batch)
        preferences = preference(scores[seen], _average(scores[seen], user[seen], batch))
        predicted = net(
            torch.from_numpy(anime[seen].astype(np.int64)),
            torch.from_numpy(preferences.astype(np.float32)),
            torch.from_numpy(count),
        )
        started_franchise = np.zeros((batch, franchises), bool)
        started_franchise.ravel()[cell[seen]] = True
        blocked = torch.from_numpy(started_franchise[:, franchise[candidates]])
        predicted = functional.log_softmax(predicted.masked_fill(blocked, -1e9), 1)

        # Every user counts the same, and a user's higher scores count more.
        above = scores - _average(scores, user, batch)
        wanted = is_hidden & (above >= 0) & (output_of[anime] >= 0)
        value = np.exp(settings.net_score_weight * above[wanted])
        value /= np.bincount(user[wanted], value, batch)[user[wanted]]
        found = predicted[torch.from_numpy(user[wanted]), torch.from_numpy(output_of[anime[wanted]])]
        # The factor changes nothing but the size of the numbers.
        loss = -(found * torch.from_numpy(value.astype(np.float32))).sum() / batch * 20
        optimiser.zero_grad(set_to_none=True)
        loss.backward()
        optimiser.step()
        if (step + 1) % 500 == 0:
            left = (time.time() - started) / (step + 1) * (settings.net_steps - step - 1)
            print(f"  step {step + 1:,} of {settings.net_steps:,}, {left / 60:.0f} minutes left", flush=True)

    inputs, output = net.inputs.detach().numpy(), net.output.weight.detach().numpy()
    return Net(
        ids.astype(np.int32),
        ids[candidates].astype(np.int32),
        net.norm.weight.detach().numpy(),
        (net.norm.bias + net.length.bias).detach().numpy(),
        net.length.weight.detach().numpy()[:, 0],
        net.output.bias.detach().numpy(),
        _compress(inputs[: len(ids)]),
        _compress(inputs[len(ids) :]),
        _compress(output),
    )


def _only(ratings, known):
    """The same as ratings[:, known], with far less memory."""
    column = np.full(ratings.shape[1], -1, np.int32)
    column[known] = np.arange(len(known))
    columns = column[ratings.indices]
    keep = columns >= 0
    indptr = np.concatenate([[0], np.cumsum(keep)])[ratings.indptr]
    return sp.csr_matrix((ratings.data[keep], columns[keep], indptr), shape=(ratings.shape[0], len(known)))


def _average(values, group, groups):
    """The average of each value's group."""
    n = np.maximum(np.bincount(group, minlength=groups), 1)
    return (np.bincount(group, values, groups) / n)[group]
