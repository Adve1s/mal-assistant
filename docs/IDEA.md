# MAL Assistant

A website where anyone enters a MyAnimeList (MAL) username and gets anime recommendations that fit their taste.

## Goals

1. Recommendations that are personal, not just a list of popular anime.
2. Reliable under MAL's rate limits, with several people using it at once.
3. Looks and feels like a real product.
4. Runs itself, with no manual upkeep.

## Features

- Recommendations from a MAL username, each with a short reason.
- Filters: genre, length (movie, ~12 episodes, long series), well-known to hidden gems.
- "Not interested" on a pick: hides it and steers away from similar anime.
- No sequels to something the visitor hasn't seen, one entry per franchise, no explicit titles.
- Clear messages when a list is private, empty or not found, or MAL is down.

Out of scope: accounts, desktop app. An Android app with its own UI may come later and would use the same API.

## Constraints

- Stack: Go server, SQLite, Svelte + TypeScript website. Python for any model training, run on the owner's PC.
- Anime and user data come only from the official MAL API.
- Visitors' lists are never stored or logged on the server; keep them in the browser. IP addresses only briefly, for rate limiting.
- Hosting: a Linode with 1 CPU and 1 GB RAM (~480 MB available), shared with `our-players`, which must not be affected. Caddy, from the private `server` repo (`~/Projects/server`), holds ports 80 and 443 for every app.
- Public name: Tsugimi, at `tsugimi.adveis.dev`. The API agreement (section 17) forbids "MAL" and "MyAnimeList" in either.
- The [MAL API agreement](https://myanimelist.net/static/apiagreement.html) requires crediting MAL, a secret Client ID, a privacy policy with consent, a way to report abuse, no scraping, and notifying MAL at launch and of major new features. The owner does the last through MAL's [support form](https://help.myanimelist.net/hc/en-us/requests/new) (inquiry type "Etc.") and keeps the app's info in the [API settings](https://myanimelist.net/apiconfig) up to date.
- The owner reviews the code, knows C# well and is new to Go.

## MAL API facts

Not in the [official docs](https://myanimelist.net/apiconfig/references/api/v2), or easy to miss:

- A Client ID header is enough to read public lists.
- `/anime/ranking?ranking_type=bypopularity` with `fields` returns full details for 500 anime per request. About 62 requests cover all ~31,000.
- `recommendations` and `related_anime` are ignored in bulk requests; they need one request per anime.
- User lists return up to 1,000 entries per request. An unknown user returns 404.
- A private list returns 403 with `{"message":"Access to this list has been restricted by the owner.","error":"not_permitted"}`. MAL documents 403 as "DoS detected", so a block can have the same status. Its body is unknown.
- Rate limits are undocumented and inconsistent. 46 requests at about 1 per second went through fine in December 2026, but in the past blocks of 3-8 minutes came after a few minutes of requests, even at one every 5 seconds.

## Recommendation data

[AnimeRatings](https://www.kaggle.com/datasets/ramazanturann/animeratings-mini-54m): 53 million anonymous ratings from MAL, AniList and Kitsu, up to July 2025, MIT licence. It uses its own anime IDs; matching by title to MAL works for over 99%.

Baselines to beat: share of a user's hidden favourites found in the top 20, for about 1,000 users, excluding franchises they had already rated.

| Method | All anime | Outside the 500 most popular |
|---|---|---|
| Highest MAL score | 6% | 1% |
| Most popular | 23% | 3% |
| Similar content | 11% | 10% |
| Item-item collaborative filtering (EASE) | 40% | 38% |

The dataset, a catalogue snapshot and three real lists for testing are in `~/Projects/research-mal-assistant`. The lists are private: keep them out of this repo.
