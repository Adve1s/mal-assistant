"""Writes made-up lists with the scores they should get, to test the scoring in the server.

Each list has:
- entries: as the API gets them. A score of 0 means unscored.
- liked: the IDs of the liked entries that are in the model.
- top: the highest scores before any product rule, so anime on the list can be among them.
  because has the largest contributions, and positive counts the liked anime that add to the score.
"""

import json

import numpy as np

from settings import Settings

TOP = 30
BECAUSE = 5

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


def liked_entries(entries, liked):
    """Returns the IDs of the entries that are evidence of what the visitor likes."""
    scores = [score for _, status, score in entries if score and status != "plan_to_watch"]
    # Settings.list_correction needs the catalogue, and the product rule doesn't use it.
    if liked.correction:
        raise ValueError("the fixtures don't support a correction for the MAL score")
    limit = liked.threshold(sum(scores) / len(scores), 0) if scores else 0
    return [
        i
        for i, status, score in entries
        if status != "plan_to_watch" and (score >= limit if score else status in ("completed", "watching"))
    ]


def expected(entries, model, settings=None):
    known = set(model.ids.tolist())
    liked = [i for i in liked_entries(entries, (settings or Settings()).list_liked) if i in known]
    contributions = model.matrix()[np.searchsorted(model.ids, liked)].toarray().astype(np.float64)
    scores = contributions.sum(axis=0)
    top = np.argsort(-scores, kind="stable")[:TOP] if liked else []
    return {
        "entries": [{"id": i, "status": status, "score": score} for i, status, score in entries],
        "liked": liked,
        "top": [
            {
                "id": int(model.ids[c]),
                "score": round(scores[c], 6),
                "because": [
                    {"id": liked[k], "weight": round(contributions[k, c], 6)}
                    for k in np.argsort(-contributions[:, c], kind="stable")[:BECAUSE]
                    if contributions[k, c] > 0
                ],
                "positive": int((contributions[:, c] > 0).sum()),
            }
            for c in top
        ],
    }


def make(model):
    return {name: expected(entries, model) for name, entries in LISTS.items()}


def write(path, model):
    # One line for each pick keeps it readable.
    text = json.dumps(make(model), indent=1)
    path.write_text(text + "\n")
