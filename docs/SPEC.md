# First version

Goals, constraints, MAL API facts and the ratings dataset are in [IDEA.md](IDEA.md).
Numbers marked *start* are starting values to tune.

## Included

- Enter a MAL username and get up to 20 picks, each with a reason naming up to two anime the visitor liked.
- A separate "New" section: up to 10 anime released after the ratings data ends.
- Filters: genre, length, popularity, hide planned.
- "Not interested", kept in the browser.
- Messages for: user not found, private list, empty list, MAL unavailable, site busy, too many requests.
- Privacy policy, abuse contact, MAL credit.

## Left out

- "Next season" recommendations. Any franchise the visitor has started is skipped.
- Choosing favourites on the site, light theme, title language setting, languages other than English.
- Accounts, analytics, Android app, automatic deploys, automatic model retraining.

## Product rules

**What counts as evidence**
- `bias(anime) = 0.8 × (its MAL score − average MAL score of the model's anime)`.
- A scored entry is liked when `score − visitor's average score − bias > −0.25`.
- An unscored entry is liked when it is completed or being watched.
- Plan-to-watch entries are never evidence.

**What can be recommended**
- Types: TV, ONA, OVA, movie, special, TV special. It must have started airing.
- Never: rating `rx`, or the genres Hentai or Erotica. The API's `nsfw` field is not enough: 2 `rx` titles in the model are marked `white`.
- Not if any entry in its franchise is on the list with a status other than plan-to-watch.
- Not if it has a prequel, parent story or full story. The visitor hasn't seen it, because the previous rule removed every franchise they started.
- One entry per franchise: the highest-scoring one.
- Not if its relations haven't been fetched yet.

A franchise is every anime connected by these relations: sequel, prequel, side story, parent story, summary, full story, alternative version. Ignore other relation types.

**Short lists** (entries that are liked and known to the model)

| Entries | Shown |
|---|---|
| 0-4 | Popular, well-rated anime, labelled as not personal. No "because you liked" reasons. |
| 5-19 | Personal picks, with a note that more ratings improve them. |
| 20+ | Personal picks. |

With 3 liked anime the model is no better than a popularity list (22% vs 23%). With 5 it finds 26%, with 10 32%.

**New section**
- Candidates: started after the model's data ends, at least 10,000 list users (*start*; 453 in the December 2026 snapshot).
- Rank by `z(log list users) + 0.5 × z(MAL score) + 0.5 × z(genre, studio, source and era similarity to liked anime)`, where `z` is standardised over the candidates.
- The reason names shared genres. It must not claim that similar users liked it.
- On anime hidden from the model this found 45% of favourites, against 42% for popularity and 23% for similarity alone. Outside the 500 most popular: 29%, 22% and 11%. This is a small test (242 users), so treat the weights as a start.

**Filters**
- Genre: any of the selected ones.
- Length: movie; up to 14 episodes; 15 or more. An unknown episode count matches only "any".
- Popularity by MAL rank: well-known 1-500, lesser-known 501-2,000, hidden gems 2,001+ (*start*).
- Filters apply to both sections before the top picks are chosen, so a filtered list is still full when enough anime match.

**Not interested** hides the anime's whole franchise and lowers similar anime. Subtract 0.25 (*start*) of its model weights. In tests, subtracting 0.25 of disliked anime lowered hits from 41% to 38%, and 1.0 lowered them to 29%.

**Display**
- English title first with MAL's title below, or MAL's title alone when there is no English one.
- Planned anime get an "On your plan-to-watch list" badge.
- Each pick links to its MAL page.

## Technical decisions

### Layout

| Path | What |
|---|---|
| `server/` | Go module: API, MAL client, jobs, scoring, embedded website |
| `web/` | SvelteKit site, static build |
| `training/` | Python with uv; writes the model file |
| `deploy/` | Dockerfile, compose file, Caddy site file, deploy script |

One Go process does everything. The only Go dependency is `modernc.org/sqlite`; routing, logging and tests use the standard library. The website uses SvelteKit, `@sveltejs/adapter-static`, Vite, TypeScript, Vitest, svelte-check, ESLint and Prettier. Ask before adding anything else.

The website build is embedded in the Go binary. Keep a committed placeholder in the embedded directory, because Go fails to compile without it and `scripts/check` doesn't build the site first. The Dockerfile copies the real build over it.

### API

All under `/api/v1`, JSON, usable by a future Android app.

| Endpoint | Does |
|---|---|
| `POST /list` | `{username}` → the list as `{id, status, score}` entries. Calls MAL. |
| `POST /recommendations` | `{entries, notInterested, filters}` → picks, new picks, and which row of the short-list table applied. Never calls MAL. |
| `GET /genres` | Genres for the filter. |

- Changing a filter or pressing "Not interested" only calls `/recommendations`, so it costs no MAL request.
- Errors: `{"error": {"code", "message", "retryAfterSeconds"}}`. Codes: `user_not_found`, `list_private`, `list_empty`, `mal_unavailable`, `busy`, `rate_limited`, `bad_request`.
- `GET /health`: the process answers. `GET /health/data`: 503 with a reason when the catalogue is over 3 days old or MAL has been unreachable for 6 hours.

### Privacy

- Lists exist on the server only in memory during a request. Usernames and list contents never reach a log, an error message, a metric or SQLite.
- Usernames travel only in a POST body, never in a URL, because Caddy's error log includes the path. The site's own URLs must not contain them either.
- Log the route pattern, status and duration. No IP addresses.
- Per-IP rate limit counters live in memory and are dropped after 10 minutes without use.
- The browser keeps the username, list and "Not interested" choices for 30 days after the last refresh. "Forget me" deletes them at once.
- Next to the button: "By continuing, you agree to the privacy policy", with a link. Nothing is fetched before the button is pressed.
- Cover images load from MAL's CDN, so MAL sees visitors' IP addresses. The privacy policy must say so.

### MAL requests

- Every MAL call goes through one client that sends one request at a time. Visitors go ahead of background jobs.
- Spacing (*start*): 1 second for visitors, 10 seconds for background jobs.
- On 429, a "DoS detected" 403 or repeated timeouts: stop all calls, then try one at growing intervals up to 10 minutes. Meanwhile visitors immediately get `mal_unavailable` with a retry time.
- MAL also uses 403 for other refusals, so tell a private list from a block by the response body. Record both real responses before relying on this.
- A visitor who would wait over 20 seconds gets `busy`. The site shows progress while waiting.
- Request lists with `nsfw=true`; otherwise seen anime go missing. Lists over 1,000 entries need more than one request.
- The Client ID comes from the environment and is never logged.

### Catalogue

- SQLite holds the catalogue, relations and job progress, all of which can be fetched again from MAL. No backups.
- Requests are served from an in-memory copy, swapped in whole after each refresh.
- Catalogue refresh: daily, about 62 requests.
- Relations: one request per anime, most popular first, for the recommendable types with a MAL score (about 17,000, so 2 days at 10 seconds each). Then new anime first, unfinished ones weekly and the rest about every 90 days.
- Jobs continue where they stopped after a restart. A failed or partial refresh keeps the previous data.

### Model

- Item-item collaborative filtering (EASE), as in `~/Projects/mal-assistant-research/probe/train.py`. A candidate's score is the sum of its weights from each liked anime, and the largest contributions give the reason.
- Keep the 100 strongest weights per anime as 8-bit values. On the same 1,019 users:

| Weights kept | Size | All anime | Outside the 500 most popular |
|---|---|---|---|
| All | 252 MB | 41.6% | 36.0% |
| 200 | 4.8 MB | 41.3% | 35.0% |
| 100 | 2.4 MB | 40.8% | 34.4% |

- The blend with content similarity in the research (`ev.py`) scored about the same as the plain model.
- The model file is committed and embedded in the binary. It contains MAL IDs, weights, biases and the date the data ends.
- Training can be repeated from the documented dataset with one command on the owner's PC (8 GB RAM).
- Dataset titles that differ only in punctuation, such as "K-On!" and "K-On!!", are merged by the current title matching.

### Hosting

- Container limits: 200 MB memory, with `GOMEMLIMIT` at 150 MiB, and a lower CPU share than `our-players`.
- Caddy belongs to the `our-players` repo, whose deploy overwrites its Caddyfile. That repo gets one change: join a shared Docker network and import site files from a host folder that this project owns.
- A broken site file here would stop Caddy from reloading for `our-players` too. The deploy script validates the full Caddy config before reloading and restores the previous site file if that fails.
- The `our-players` Caddyfile notes that a POST cut off mid-body logs the client's address. This site uses POST, so that has to be fixed in the same change.
- The owner deploys with a script: build on the PC, send over SSH, restart, check health.
- Until launch, Caddy asks for a password on everything except the health endpoints.

### Look

Dark and poster-led: cover art carries the colour on a quiet background. Designed for phones first. It must not look like MAL or suggest that MAL endorses it.

## How we know it works

| Part | Check |
|---|---|
| Model | The evaluation script reports at least 40% and 34% on the 1,019 users above, and beats popularity (23% and 3%). |
| Scoring in Go | Matches the training script's output for made-up lists stored as test fixtures. |
| Product rules | One table-driven test per rule. On the owner's three private lists, run locally: no started franchise, no sequel, no explicit title, one entry per franchise. |
| MAL client | Tests against a fake MAL server: spacing, visitor priority, block and recovery, private, missing, empty and 1,000+ entry lists. |
| Jobs | Tests: resume after a restart, keep old data after a failure. On the Linode: three daily refreshes in a row without help. |
| Privacy | A test sends a marker username through every success and error path and finds it in no log or database. On the Linode: a POST cut off mid-body leaves no IP or username in Caddy's or the app's log. |
| Load | 20 visitors at once against the fake MAL server on the Linode: every one gets picks or a clear message, `/recommendations` p95 under 300 ms, memory under 200 MB, and `our-players` health checks stay up. |
| Website | Vitest for storage, expiry, errors and filters. By hand on a phone and a desktop: every message, keyboard use, and Lighthouse accessibility of at least 95. |

Tests never call MAL. Fixtures contain no real user's list.

## Pull requests

Hosting and the MAL jobs come early: the relations take days to fetch, and MAL's limits are the biggest unknown.

1. **Server skeleton.** Go module, config, logging without personal data, `/health`, embedded placeholder page, Dockerfile. *Done when* the container answers `/health` and `scripts/check` passes.
2. **MAL client.** Request queue, priorities, block handling, typed errors, fake MAL server. *Done when* the MAL client tests pass and the real private-list response is recorded.
3. **Catalogue.** SQLite, daily refresh, relations job, in-memory copy, `/health/data`. *Done when* the job tests pass and a real local refresh loads about 31,000 anime.
4. **Shared Caddy** (in `our-players`). *Done when* `our-players` works as before, an example site file is served, and a cut-off POST logs no address.
5. **Deploy.** Compose file, limits, site file behind a password, script, short runbook with rollback. *Done when* the site answers on its subdomain and the relations job is running on the Linode.
6. **Training.** Script, evaluation, model file, test fixtures. *Done when* the model check passes from a clean run.
7. **Scoring.** Load the model, find liked anime, score, give reasons. *Done when* Go matches the fixtures.
8. **Selection rules.** Franchises, exclusions, planned, filters, not interested. *Done when* the product rule tests and the check on the private lists pass.
9. **New section and short lists.** *Done when* tests cover each row of the short-list table and the owner finds both sections sensible for the three lists.
10. **API.** The three endpoints, validation, size limits, per-IP limits. *Done when* the privacy test passes and picks for a real username come back from the Linode.
11. **Design.** Mock-ups of home, loading, results and error screens for phone and desktop. *Done when* the owner approves them.
12. **Website: getting a list.** SvelteKit setup, home, consent, loading, every message, browser storage, "Forget me". *Done when* every error can be shown using the fake MAL server.
13. **Website: results.** Picks, reasons, badges, New section, short-list notes. *Done when* it matches the approved design on a phone and a desktop.
14. **Website: filters and "Not interested".** *Done when* both work without another MAL request and survive a reload.
15. **Launch.** Privacy policy, abuse contact, MAL credit, load test, uptime monitors for both health endpoints. *Done when* every check above passes. Then remove the password and notify MAL through its support form.

PRs 6 and 11 don't depend on earlier ones and can be done at any time before 7 and 12.

## Owner's tasks

| Before PR | Task |
|---|---|
| 2 | Provide a Client ID, and a test account whose list can be switched to private. |
| 5 | Choose the public name and subdomain, without "MAL" or "MyAnimeList" in either (API agreement, section 17). Add the DNS record. |
| 15 | Set up forwarding for a contact address at `adveis.dev`. Approve the privacy policy. |

## Open risks

- The API agreement forbids processing users' personal information on the server (3(c)) and combining the API with materials MAL hasn't authorised in writing (3(a)(vii)). In-memory scoring and the ratings dataset could be read as breaking these. MAL may review the site after launch and can revoke the Client ID.
- Relation types aren't fully documented. Check how spin-offs and crossovers are marked once real data is in, before finishing PR 8.
