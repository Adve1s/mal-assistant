# MAL Assistant

Personal anime recommendations based on your [MyAnimeList](https://myanimelist.net) list.

**Status:** in development. The website is complete except for the privacy policy and abuse contact. The API is described in [docs/SPEC.md](docs/SPEC.md#api).

## Run

```sh
export MAL_CLIENT_ID=...   # from https://myanimelist.net/apiconfig
cd server && go run .      # http://localhost:8080, with a placeholder page
```

The website, in another terminal, from the repo root:

```sh
cd web && npm ci
npm run dev                # http://localhost:5173, uses the server above
```

Or both in a container, with the real website in the server:

```sh
docker build -f deploy/Dockerfile -t mal-assistant .
docker run --rm -p 127.0.0.1:8080:8080 -e MAL_CLIENT_ID -v mal-assistant-data:/data mal-assistant
```

| Variable | Default | What |
|---|---|---|
| `MAL_CLIENT_ID` | required | Client ID for the MAL API. Secret. |
| `MAL_BASE_URL` | the real API | For the fake MAL below |
| `LISTEN_ADDR` | `:8080` | Address and port to listen on |
| `DATABASE_PATH` | `catalogue.db`, or `/data/catalogue.db` in the container | SQLite file, created if missing |

The first start loads the catalogue in about 10 minutes and then the relations between anime in about 2 days. `/health/data` says when the data is missing or old.

### Without MAL

A fake MAL shows every state of the website. It has no catalogue, and without one the server has no picks. Set `DATABASE_PATH` to a copy of a filled `catalogue.db` to see them:

```sh
cd server
go run ./internal/mal/maltest/fakemal   # in its own terminal
MAL_CLIENT_ID=test-client-id MAL_BASE_URL=http://127.0.0.1:8081 DATABASE_PATH=/tmp/catalogue.db go run .
```

| Username | Result |
|---|---|
| `many`, `demo`, `few` | Personal picks, personal picks with a note that more ratings help, or popular anime. `many` also has planned anime. |
| `slow` | The same as `demo` after 12 seconds. In three tabs at once, the third gets "busy". |
| `private`, `empty`, or any unknown name | The message for it |
| `broken` | MAL unavailable |
| `blocked` | MAL unavailable, for every name, until the server has tried again after a minute |

To see that a saved list can't be loaded again, stop the fake MAL and press "Reload".

More than 10 tries in a row give "too many requests". For the message without a connection, stop `npm run dev` or go offline in the browser's developer tools.

## Checks

Run every check with `scripts/check`, after `npm ci` in `web`; it needs Go, npm and [uv](https://docs.astral.sh/uv/). [training/README.md](training/README.md) says how to train the recommendation model. [docs/DEPLOY.md](docs/DEPLOY.md) says how to deploy.

This is a from-scratch rewrite of [MyAnimeList-Assistant](https://github.com/Adve1s/MyAnimeList-Assistant), which stays available for reference.
