# Training

Trains the two models and writes them to `server/internal/scoring/`, with fixtures for testing the server's scoring. Needs [uv](https://docs.astral.sh/uv/) and about 4 GB of free memory.

## Inputs

- **Ratings:** `animes.bin` and `ratings.bin` from the dataset in [IDEA.md](../docs/IDEA.md), in `~/Projects/research-mal-assistant/ds` or `DATASET_PATH`.
- **Catalogue:** `training/data/catalogue.db`, or `CATALOGUE_PATH`. Copy it from the host, from this folder:

```bash
mkdir -p data && ssh root@172.104.146.58 'set -e; v=$(docker volume inspect -f "{{.Mountpoint}}" mal-assistant_data); t=$(mktemp -d); trap "rm -r $t" EXIT
python3 -c "import sqlite3, sys; s, d = sqlite3.connect(f\"file:{sys.argv[1]}/catalogue.db?mode=ro\", uri=True), sqlite3.connect(sys.argv[2]); s.backup(d); d.execute(\"PRAGMA journal_mode=DELETE\")" "$v" "$t/copy.db"
cat "$t/copy.db"' > data/new.db && mv data/new.db data/catalogue.db
```

Don't copy the file itself: the newest changes are in a second file next to it.

## Commands

| Command | Does | Takes |
|---|---|---|
| `uv run train.py` | Trains with `settings.py`, checks the result and writes the server's files | 3½ hours |
| `uv run compare.py [file]` | Measures the variants in `variants.toml` or another file | 2 minutes for each new variant without the net, 3 hours with it |
| `uv run new_anime.py` | Measures the formula of the New section | 1 minute |

Commit `model.bin` and `net.bin` only when they should ship: each version adds 38 MB to the repo.

## Trying a change

- **A setting:** add a table to `variants.toml` with what differs from `settings.py`. With `net_steps = 0` it measures the linear model alone.
- **A new idea:** add a field to `Settings` whose default changes nothing, and use it in `model.py` or `net.py`. A net trained for 1,500 steps (20 minutes) already shows most differences.
- To adopt a variant, put its values, except `net_steps = 0`, in `settings.py` and run `train.py`. It checks on other users than `compare.py`, because the best of many variants is partly lucky on the users it was chosen on. So don't choose settings by the result of `train.py`.
