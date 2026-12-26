"""Writes made-up lists with the scores they should get, to test the scoring in the server.

Each list has:
- entries: as the API gets them. A score of 0 means unscored.
- evidence: the entries that count and are in the models. value is for the linear model and
  preference for the net. Only a liked one can be a reason.
- top: the highest scores before any product rule, so anime on the list can be among them.
  because has the liked anime that matter most, and positive counts all that add at least
  MIN_ADDED. What an anime adds is how much the score falls without it, with the average score unchanged.
"""

import json

import numpy as np
import scipy.sparse as sp

from model import evidence
from net import preference
from settings import Settings

TOP = 30
BECAUSE = 5
# An anime that adds less than this is no reason.
MIN_ADDED = 0.01

# Cowboy Bebop 1, Naruto 20, One Piece 21, Monster 19, Death Note 1535, Code Geass 1575,
# Toradora 4224, Clannad 2167, Steins;Gate 9253, Attack on Titan 16498, Your Name 32281,
# K-On! 5680, K-On!! 7791, Mushishi 457, FMA: Brotherhood 5114, Violet Evergarden 33352.
LISTS = {
    "scored": [
        (1, "completed", 9), (19, "completed", 10), (457, "completed", 9), (9253, "completed", 9),
        (20, "dropped", 4), (21, "on_hold", 6), (4224, "completed", 5), (1535, "completed", 8),
    ],
    # The average is 8.25, so 8 is exactly on the limit.
    "on the limit": [
        (5114, "completed", 9), (1575, "completed", 8), (16498, "watching", 9), (1535, "completed", 7),
    ],
    "all 10s": [(5680, "completed", 10), (7791, "completed", 10), (4224, "completed", 10)],
    "unscored": [
        (2167, "completed", 0), (33352, "watching", 0), (32281, "completed", 0),
        (20, "dropped", 0), (21, "on_hold", 0), (5114, "plan_to_watch", 0),
    ],
    # The average is 8, and the unscored ones count as neither liked more nor less than that.
    "some unscored": [
        (1, "completed", 10), (19, "completed", 8), (20, "dropped", 6), (457, "completed", 0), (9253, "watching", 0),
    ],
    # Neither counts for the average, which would otherwise be 4.
    "scored but planned": [
        (1, "completed", 6), (457, "completed", 7), (20, "plan_to_watch", 1), (21, "plan_to_watch", 2),
    ],
    # The unknown anime counts for the average, and so Cowboy Bebop isn't liked.
    "not in the model": [
        (999999999, "completed", 10), (1, "completed", 8), (9253, "completed", 7), (19, "completed", 9),
    ],
    "nothing liked": [(20, "dropped", 0), (5114, "plan_to_watch", 0)],
}


def evidence_entries(entries, settings):
    """Returns the entries that count, as dicts."""
    scores = [score for _, status, score in entries if score and status != "plan_to_watch"]
    average = sum(scores) / len(scores) if scores else 0
    result = []
    for i, status, score in entries:
        if status == "plan_to_watch" or not score and status not in ("completed", "watching"):
            continue
        liked = not score or score >= average - settings.margin
        value = float(evidence(score, average, liked, settings)) if score else 1.0
        result.append({
            "id": i, "liked": liked, "value": value, "preference": float(preference(score, average)),
        })
    return result


def score(entries, model, net, settings):
    """Returns a score for each of net.candidates."""
    rows = np.searchsorted(model.ids, [e["id"] for e in entries])

    def part(values):
        return sp.csr_matrix((values, rows, [0, len(rows)]), shape=(1, len(model.ids)))

    linear = (part([e["value"] for e in entries]) @ model.matrix()).toarray()[0]
    # Exact enough to get the same result on every computer.
    scores = net.scores(part(np.ones(len(rows))), part([e["preference"] for e in entries]), np.float64)[0]
    return settings.linear_weight * linear[np.searchsorted(model.ids, net.candidates)] + scores


def expected(entries, model, net, settings=Settings()):
    known = set(model.ids.tolist())
    counted = [e for e in evidence_entries(entries, settings) if e["id"] in known]
    liked = [k for k, e in enumerate(counted) if e["liked"]]
    top, added = [], np.empty((0, 0))
    if liked:
        scores = score(counted, model, net, settings)
        top = np.argsort(-scores, kind="stable")[:TOP]
        added = np.array([(scores - score(counted[:k] + counted[k + 1 :], model, net, settings))[top] for k in liked])
    return {
        "entries": [{"id": i, "status": status, "score": score} for i, status, score in entries],
        "evidence": [{k: round(v, 6) if isinstance(v, float) else v for k, v in e.items()} for e in counted],
        "top": [
            {
                "id": int(net.candidates[c]),
                "score": round(scores[c], 4),
                "because": [
                    {"id": counted[liked[k]]["id"], "adds": round(added[k, t], 4)}
                    for k in np.argsort(-added[:, t], kind="stable")[:BECAUSE]
                    if added[k, t] >= MIN_ADDED
                ],
                "positive": int((added[:, t] >= MIN_ADDED).sum()),
            }
            for t, c in enumerate(top)
        ],
    }


def make(model, net):
    return {name: expected(entries, model, net) for name, entries in LISTS.items()}


def to_json(model, net):
    return json.dumps(make(model, net), indent=1) + "\n"
