"""Trains both models with the settings in settings.py, checks them, and writes the server's files.

    uv run train.py
"""

import sys
from pathlib import Path

import numpy as np

import fixtures
import model
import net
import prepare
from evaluate import evaluate, model_scorer, popularity_scorer
from settings import Settings

SCORING = Path(__file__).parent.parent / "server/internal/scoring"
MODEL = SCORING / "model.bin"
NET = SCORING / "net.bin"
FIXTURES = SCORING / "testdata/lists.json"

# Below this, something broke. It isn't the goal, which is the best that compare.py can find.
# Raise it when a better model is adopted.
MIN_ALL = 0.58
MIN_LESSER_KNOWN = 0.43


def main():
    settings = Settings()
    if not settings.net_steps:
        sys.exit("The server needs the net: net_steps must be above 0")
    data = prepare.load()
    print("Training", settings)
    trained = model.train(data, settings)
    print(f"  {len(trained.ids):,} anime")

    trained_net = net.train(data, trained.ids, settings)
    # So that hours of training aren't lost when the check fails.
    trained.save(prepare.DATA / MODEL.name)
    trained_net.save(prepare.DATA / NET.name)
    check_and_write(data, trained, trained_net, settings)


def check_and_write(data, trained, trained_net, settings):
    score = model_scorer(data, trained, trained_net, settings)
    result = evaluate(data, data.final, score)
    print("Most popular:", evaluate(data, data.final, popularity_scorer(data)))
    print("Models:      ", result)
    for length in (5, 10, 20):
        print(f"With only {length} ratings of each user:")
        print("  Most popular:", evaluate(data, data.final, popularity_scorer(data), length))
        print("  Models:      ", evaluate(data, data.final, score, length))
    if np.nanmean(result.all) < MIN_ALL or np.nanmean(result.lesser_known) < MIN_LESSER_KNOWN:
        sys.exit(
            f"Not written: the models must find {MIN_ALL:.0%} and {MIN_LESSER_KNOWN:.0%}. They are kept in {prepare.DATA}"
        )

    lists = fixtures.to_json(trained, trained_net)  # First, so that a failure here leaves all files as they were.
    FIXTURES.parent.mkdir(parents=True, exist_ok=True)
    trained.save(MODEL)
    trained_net.save(NET)
    FIXTURES.write_text(lists)
    print(f"Wrote {MODEL.name}, {NET.name} and {FIXTURES.name} to {SCORING}")


if __name__ == "__main__":
    main()
