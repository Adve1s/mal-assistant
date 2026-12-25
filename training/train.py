"""Trains the model with the settings in settings.py, checks it, and writes the server's files.

    uv run train.py
"""

import sys
from pathlib import Path

import fixtures
import model
import prepare
from evaluate import evaluate, model_scorer, popularity_scorer
from settings import Settings

SCORING = Path(__file__).parent.parent / "server/internal/scoring"
MODEL = SCORING / "model.bin"
FIXTURES = SCORING / "testdata/lists.json"

# Below this, something broke. It isn't the goal, which is the best that compare.py can find.
# Raise it when a better model is adopted.
MIN_ALL = 0.46
MIN_LESSER_KNOWN = 0.35


def main():
    data = prepare.load()
    settings = Settings()
    print("Training", settings)
    trained = model.train(data, settings)
    print(f"  {len(trained.ids):,} anime")

    print("Most popular:", evaluate(data, data.final, popularity_scorer(data)))
    result = evaluate(data, data.final, model_scorer(data, trained, settings))
    print("Model:       ", result)
    if result.mean_all < MIN_ALL or result.mean_lesser_known < MIN_LESSER_KNOWN:
        sys.exit(f"Not written: the model must find {MIN_ALL:.0%} and {MIN_LESSER_KNOWN:.0%}")

    lists = fixtures.to_json(trained)  # First, so that a failure here leaves both files as they were.
    FIXTURES.parent.mkdir(parents=True, exist_ok=True)
    trained.save(MODEL)
    FIXTURES.write_text(lists)
    print(f"Wrote {MODEL} ({MODEL.stat().st_size / 1e6:.1f} MB) and {FIXTURES}")


if __name__ == "__main__":
    main()
