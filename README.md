# MAL Assistant

Personal anime recommendations based on your [MyAnimeList](https://myanimelist.net) list.

**Status:** in development. The server only has a health check and a placeholder page.

## Run

```sh
cd server && go run .   # http://localhost:8080
```

Or in a container:

```sh
docker build -f deploy/Dockerfile -t mal-assistant .
docker run --rm -p 127.0.0.1:8080:8080 mal-assistant
```

| Variable | Default | What |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | Address and port to listen on |

Run every check with `scripts/check`.

This is a from-scratch rewrite of [MyAnimeList-Assistant](https://github.com/Adve1s/MyAnimeList-Assistant), which stays available for reference.
