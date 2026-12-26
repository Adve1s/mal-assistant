"""Trains and measures variants of the settings, and prints how each differs from the first.

    uv run compare.py [variants.toml]

It uses other held-out users than train.py, so that the final check stays honest after choosing
the best of many variants. Finished variants are remembered in data/results until the data or
the code changes, so a stopped run goes on where it was.
"""

import hashlib
import json
import sys
import tomllib
from dataclasses import asdict
from pathlib import Path

import numpy as np

import model
import net
import prepare
from evaluate import Result, evaluate, model_scorer, standard_error
from settings import Settings

HERE = Path(__file__).parent
RESULTS = prepare.DATA / "results"


def main():
    path = Path(sys.argv[1]) if len(sys.argv) > 1 else HERE / "variants.toml"
    variants = read(path)
    data = prepare.load()
    width = max(map(len, variants))
    parts = ("all", "lesser_known", "top")
    print(" " * width, *(f"{name:>23}" for name in ("all anime", "lesser-known", "top favourites")), sep="  ")
    first = None
    for name, settings in variants.items():
        result = measure(data, settings)
        first = first or result
        cells = (
            f"{np.nanmean(getattr(result, part)):7.1%}  {difference(getattr(result, part), getattr(first, part))}"
            for part in parts
        )
        print(f"{name:{width}}", *cells, sep="  ", flush=True)
    print("Differences are in points, ± one standard error. Below about 2 of them, it can be chance.")


def read(path):
    """Returns the settings of each variant. A misspelt one fails here, before any training."""
    return {name: Settings(**changed) for name, changed in tomllib.loads(path.read_text()).items()}


def difference(values, base):
    """Compares user by user, which is far more exact than comparing two averages."""
    if values is base:
        return " " * 14
    d = (values - base) * 100
    return f"{np.nanmean(d):+6.2f} ± {standard_error(d):.2f} "


def measure(data, settings):
    key = hashlib.sha256((data.key + json.dumps(asdict(settings))).encode())
    for f in ("model.py", "net.py", "evaluate.py", "settings.py", "uv.lock"):
        key.update((HERE / f).read_bytes())
    path = RESULTS / f"{key.hexdigest()[:20]}.npy"
    if not path.exists():
        trained = model.train(data, settings)
        trained_net = net.train(data, trained.ids, settings) if settings.net_steps else None
        result = evaluate(data, data.tune, model_scorer(data, trained, trained_net, settings))
        RESULTS.mkdir(parents=True, exist_ok=True)
        unfinished = RESULTS / "unfinished.npy"
        np.save(unfinished, [result.all, result.lesser_known, result.top])
        unfinished.replace(path)
    return Result(*np.load(path))


if __name__ == "__main__":
    main()
