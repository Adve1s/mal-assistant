# MAL Assistant

Personal anime recommendations based on your [MyAnimeList](https://myanimelist.net) list.

**Status:** in development. The server has the API, described in [docs/SPEC.md](docs/SPEC.md#api), but the website is a placeholder page.

## Run

```sh
export MAL_CLIENT_ID=...   # from https://myanimelist.net/apiconfig
cd server && go run .      # http://localhost:8080
```

Or in a container:

```sh
docker build -f deploy/Dockerfile -t mal-assistant .
docker run --rm -p 127.0.0.1:8080:8080 -e MAL_CLIENT_ID -v mal-assistant-data:/data mal-assistant
```

| Variable | Default | What |
|---|---|---|
| `MAL_CLIENT_ID` | required | Client ID for the MAL API. Secret. |
| `LISTEN_ADDR` | `:8080` | Address and port to listen on |
| `DATABASE_PATH` | `catalogue.db`, or `/data/catalogue.db` in the container | SQLite file, created if missing |

The first start loads the catalogue in about 10 minutes and then the relations between anime in about 2 days. `/health/data` says when the data is missing or old.

Run every check with `scripts/check`; it needs Go, npm and [uv](https://docs.astral.sh/uv/). [training/README.md](training/README.md) says how to train the recommendation model. [docs/DEPLOY.md](docs/DEPLOY.md) says how to deploy.

This is a from-scratch rewrite of [MyAnimeList-Assistant](https://github.com/Adve1s/MyAnimeList-Assistant), which stays available for reference.
