# First version

Goals, constraints, MAL API facts and the ratings dataset are in [IDEA.md](IDEA.md).
Numbers marked *start* are starting values to tune.

## Included

- Enter a MAL username and get up to 20 picks, each with a reason naming up to two anime the visitor liked and counting the others behind it.
- A separate "New" tab: up to 10 recent anime the ratings model doesn't cover.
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
- A scored entry is liked when `score ≥ visitor's average score − 0.25`. Don't correct for the anime's MAL score: that threw out over half the 10s given by generous scorers.
- An unscored entry is liked when it is completed or being watched.
- Every entry that is scored, or liked without a score, goes into both models, low scores too: what someone chose to watch says something even when they didn't like it. Don't count low scores against similar anime: that finds fewer favourites. Only liked entries are named or counted in reasons.
- Plan-to-watch entries, and other unscored ones, are never evidence.

**What can be recommended**
- Types: TV, ONA, OVA, movie, special, TV special. It must have started airing.
- Never: rating `rx`, or the genres Hentai or Erotica. The API's `nsfw` field is not enough: 2 `rx` titles in the model are marked `white`.
- Not if any entry in its franchise is on the list with a status other than plan-to-watch.
- Not if anything reachable through its prequel, parent story and full story links started airing earlier. Follow the links all the way. The date matters because many famous series have a prequel made later: a plain "has a prequel" rule would block Attack on Titan and One Punch Man.
- Previews don't block, but what is behind them does. A preview is a promo, commercial or music video, or a single episode, not a movie, that aired at most 90 days before a series of more or unknown episodes and has less than half its list users. Without this, Assassination Classroom and Nichijou would be blocked.
- One entry per franchise: the highest-scoring one.
- Not if its relations haven't been fetched yet.

A franchise is every anime connected by these relations: sequel, prequel, side story, parent story, summary, full story, alternative version. Ignore other relation types. MAL marks spin-offs in two ways: with parent story on the spin-off, which puts it in the franchise, or with spin-off on both sides, which keeps them apart. A few crossovers join two franchises, such as Case Closed and Lupin III.

**Short lists** (entries that are liked and known to the model)

| Entries | Shown |
|---|---|
| 0-4 | Popular, well-rated anime, labelled as not personal. No reasons. |
| 5-19 | Personal picks, with a note that more ratings improve them. |
| 20+ | Personal picks. |

- With only 5 ratings, liked or not, the models find 50% of what they can and a popularity list 40%. With 10 it is 54% against 39%, with 20 55% against 36%. Measured as in the Models section, but with the rest of each list hidden, so don't compare with the numbers there.
- With 0-4 entries the popular list and the New section both use the New formula without its taste part, and the New section gives no reasons either. The popular list also leaves out the age. It ranks the candidates in the models, and only those above their average are picks.
- A list with no entries at all gets the `list_empty` message instead.

**New section**
- Candidates: not a candidate in the models, started on or after 1 January 2025, with a MAL score and at least 10,000 list users (*start*; 490 in the December 2026 catalogue). The models cover only about half of winter 2025 and nothing from spring 2025 on, although the dataset runs to July.
- Rank by `z(log(list users / age^0.75)) + 0.5 × z(MAL score) + 0.5 × z(taste)`. `z` is standardised over all candidates above, before the rules on relations and franchises, the visitor's exclusions and filters.
- Age is in days since the start, on the day of the catalogue refresh. Without it, anime from the current season are almost never picked, because they had less time to gather list users. Ages below 90 count as 90, so that all anime of the current season are treated alike and one that has just started, with a score from few votes, gets no extra boost. So fewer of them are picked in the first weeks of a season.
- Between two refreshes in December 2026, list users grew like age^0.25 for anime older than 3 months. The power is higher than that on purpose, to favour recent anime.
- Taste says how much more the visitor would like the anime than a typical visitor would. Both get the models' scores for all candidates in the models that have a MAL score, standardised. Taste is the average difference over the 50 of those that are most similar to the new anime. The typical visitor has completed the 30 most popular anime that the models know. Without a typical visitor the New sections of two visitors share more picks.
- Similarity between two anime is the cosine over genres (weight 0.5, rare genres count more), studios (0.2), source, type and age rating (0.15), and start year (0.1, fading over about 10 years).
- The reason names up to two genres shared with liked anime. It must not claim that similar users liked it.
- Measured on anime from 2023 and 2024 treated as new (1,262 users, 10 picks, hits about ± 1 point) and on the real candidates. Each table changes only one weight. The hits say little about the power of age: those anime are all 2 to 4 years old, while the real candidates are 1 month to 2 years old.

| Taste weight | Hits, all | Hits outside the 500 most popular | Picks shared with the unpersonalised top 10 | Picks shared by two users |
|---|---|---|---|---|
| 0 | 50% | 28% | 10 | 10 |
| 0.25 | 52% | 35% | about 8 | about 7 |
| 0.5 | 53% | 38% | about 6 | about 5 |
| 0.75 | 51% | 36% | about 5 | about 4 |
| 1 | 46% | 33% | about 4 | about 3 |

| Power of age | Hits, all | Hits outside the 500 most popular | Picks from the last 90 days | Users with one of them | Also without the most common one |
|---|---|---|---|---|---|
| 0 | 54% | 39% | 0.0 | 2% | 1% |
| 0.25 | 54% | 39% | 0.2 | 19% | 8% |
| 0.5 | 53% | 38% | 0.8 | 69% | 42% |
| 0.75 | 53% | 38% | 1.7 | 97% | 83% |
| 1 | 53% | 36% | 2.7 | 100% | 98% |

**Filters**
- Genre: any of the selected ones.
- Length: movie; up to 14 episodes; 15 to 30; 31 to 60; 61 or more. All but "movie" count the pick and its sequels together, so that a story that goes on for years isn't short. Movies match only "movie", and a pick with an unknown episode count matches only "any".
- Sequels are what the sequel links lead to, followed all the way, also when only the other side has the link as a prequel, and also when they aired before the pick.
  - Announced sequels count. Promos, commercials, music videos, explicit titles and recaps don't. Of several versions, such as a movie and the same story as a series, only the most popular one counts.
  - A movie counts as one episode unless MAL has more. When MAL doesn't know the episode count, a series or a sequel without a type yet counts as 12, and an OVA or special as one.
- Popularity, by the API's `popularity` field (its `rank` field is the score rank): well-known 1-500, lesser-known 501-2,000, hidden gems 2,001+ (*start*).
- Filters apply to both sections before the top picks are chosen, so a filtered list is as full as possible.
- "Hide planned" hides the whole franchise of a planned anime.
- Only anime that score above the visitor's average over all candidates in the models are picks. "Not interested" changes their order but not which these are. This limit doesn't apply to the New section. When fewer match than the tab can show, show those and say that the filters are narrow. Each tab shows how many picks it has, also when that is 0.

**Not interested** hides the anime's whole franchise and lowers similar anime:
- Main picks: subtract 4 (*start*) × the average similarity to all not-interested anime, which is the cosine between the two anime's rows of the net's `output`, after subtracting the average row. Anime outside the net only get hidden and don't count for the average. With up to three disliked anime this changes about 2 of 20 picks and costs 0.2 points of hits.
- New section and popular list: subtract 0.25 (*start*) × `z` of the average similarity to all not-interested anime, as defined for the New section. Use the average, not the sum: summed, about five clicks reverse the ranking.

**Display**
- English title first with MAL's title below, or MAL's title alone when there is no English one.
- A pick with sequels says how many and how long all of it is: "+ 3 sequels, 49 episodes in total", with "49+" when a sequel's episode count is unknown. When all sequels are movies it is "+ 2 sequel movies", and when the pick's own episode count is unknown, only "+ 3 sequels".
- Planned anime get a "Plan to watch" badge.
- Each pick links to its MAL page, in a new tab.

**Saved list**
- A saved list under a day old (*start*) is shown without calling MAL, both when the visitor comes back and when they enter the same username again, in any letter case.
- An older one is loaded again from MAL in both cases. "Reload" and another username always call MAL.
- When loading the same list again fails, the saved one stays, with a message.
- Filters and "Not interested" are saved with the list and stay when it is loaded again. Another username starts without them.
- "Not interested" can be undone right after, and for all hidden anime at once in the filters.

## Technical decisions

### Layout

| Path | What |
|---|---|
| `server/` | Go module: API, MAL client, jobs, scoring, embedded website |
| `web/` | SvelteKit site, static build |
| `training/` | Python with uv; writes the model files |
| `deploy/` | Dockerfile, compose file, Caddy site file, deploy script |

One Go process does everything. The only Go dependency is `modernc.org/sqlite`; routing, logging and tests use the standard library. The website uses SvelteKit, `@sveltejs/adapter-static`, Vite, TypeScript, Vitest, svelte-check, ESLint and Prettier. Ask before adding anything else.

The website build is embedded in the Go binary. Use `//go:embed all:<directory>`: without `all:`, Go silently skips SvelteKit's `_app` directory and the site loads without scripts. Keep a committed placeholder in the embedded directory, because Go fails to compile without it and `scripts/check` doesn't build the site first. The Dockerfile copies the real build over it.

In `web/`, `src/lib/visitor.svelte.ts` holds the visitor's list and picks, and all steps of loading them, and `src/lib/storage.ts` is the only code that touches the browser's storage. Raise its `version` when the stored shape changes. Pages are prerendered, so read the storage only after `visitor.ready`. The site's scripts are one bundle, so that opening a page never needs another download.

### API

All under `/api/v1`, JSON, usable by a future Android app.

| Endpoint | Does |
|---|---|
| `POST /list` | `{username}` → `{entries}`, each `{id, status, score}` with MAL's statuses and score 0 when there is none. Calls MAL. |
| `POST /recommendations` | `{entries, notInterested, filters}` → `{level, main, new}`. Never calls MAL. |
| `GET /genres` | `{genres}`, each `{id, name}`: those that a pick can have. |

- `filters` has `genres` (IDs), `length` (`movie`, `short`, `medium`, `long`, `very_long`), `popularity` (`well_known`, `lesser_known`, `hidden_gems`) and `hidePlanned`. All are optional, and so is `notInterested` (IDs).
- `level` is the row of the short-list table: `popular`, `basic` or `personal`. `main` and `new` are `{matching, picks}`, where `matching` counts the picks without the limit of 20 or 10.
- A pick is `{id, title, englishTitle, picture, type, episodes, year, airing, planned}`. With sequels it also has `sequels` (how many) and `sequelMovies` (how many of them are movies). `totalEpisodes` and `totalIsMinimum` are there unless all sequels are movies or its own episode count is unknown. Main picks add the reason as `because` (one or two anime, with titles) and `more` (how many others), new picks as `sharedGenres` (names). Unknown and empty fields are left out. So is an English title that is the same as the title.
- Repeated IDs, unknown fields and unknown values are a `bad_request`. `/list` never returns an anime twice.

- Changing a filter or pressing "Not interested" only calls `/recommendations`, so it costs no MAL request.
- Errors: `{"error": {"code", "message", "retryAfterSeconds"}}`. Codes: `user_not_found`, `list_private`, `list_empty`, `mal_unavailable`, `busy`, `rate_limited`, `bad_request`. `message` is for developers: clients show their own text for each code. `retryAfterSeconds` is only there when waiting helps.
- Limits per IP address, or per /64 network for IPv6 (*start*): 10 lists at once and then one every 6 seconds; 30 calls of `/recommendations` at once and then one a second.
- `GET /health`: the process answers. `GET /health/data`: 503 with a reason when the catalogue is over 3 days old or MAL calls have been failing for 6 hours. Having had no reason to call MAL is not a failure.

### Privacy

- Lists exist on the server only in memory during a request. Usernames and list contents never reach a log, an error message, a metric or SQLite.
- Usernames travel only in a POST body, never in a URL, because Caddy's error log includes the path. The site's own URLs must not contain them either.
- Log the route pattern, status and duration. No IP addresses.
- Take the visitor's IP from the `X-Forwarded-For` header Caddy sets. The connection itself always comes from Caddy, so using that address would put all visitors under one limit. Don't publish the app's port.
- Per-IP rate limit counters live in memory and are dropped after 10 minutes without use.
- The browser keeps the username, list, filters and "Not interested" choices for 30 days after the last refresh. "Clear saved list" deletes them at once.
- Next to the button: "By continuing you agree to the privacy policy", with a link. What is kept, where and for how long is explained in the policy, not on the home page. Nothing is fetched before the button is pressed.
- Cover images load from MAL's CDN, so MAL sees visitors' IP addresses. The privacy policy must say so.
- The policy is `web/src/routes/privacy/+page.svelte`. Change it, and its date, together with anything here that it describes. It must protect visitors at least as well as MAL's own policy. Keep it minimal. It has the contact address, also for abuse, and the footer links to it.

### MAL requests

- Every MAL call goes through one client that sends one request at a time. Visitors go ahead of background jobs.
- Spacing (*start*): 1 second for visitors, 10 seconds for background jobs.
- On 429, a blocking 403 or repeated timeouts: stop all calls, then try one catalogue request at growing intervals up to 10 minutes. Don't retry with the visitor's request, because one odd username could then block everyone. Meanwhile visitors immediately get `mal_unavailable` with a retry time.
- Match the private-list 403 (in [IDEA.md](IDEA.md)) exactly and treat every other 403 as a block. Don't provoke a block to record one.
- A visitor who would wait over 20 seconds gets `busy`. The site shows progress while waiting.
- Request lists with `nsfw=true`; otherwise seen anime go missing. Lists over 1,000 entries need more than one request.
- The Client ID comes from the environment and is never logged.

### Catalogue

- SQLite holds the catalogue, relations and job progress, all of which can be fetched again from MAL. No backups, but keep it on a named Docker volume: without the relations, which take 2 days to fetch, nothing can be recommended.
- Requests are served from an in-memory copy, swapped in whole after each refresh.
- Catalogue refresh: daily, about 62 requests, with `nsfw=true`; otherwise entries marked `gray` may be missing.
- Relations: one request per anime, most popular first, for the recommendable types with a MAL score (about 17,000, so 2 days at 10 seconds each). Then new anime first, unfinished ones weekly and the rest about every 90 days, spread out so that they don't come due together.
- Jobs continue where they stopped after a restart. A failed or partial refresh keeps the previous data.

### Models

Two models score every candidate: `score = net + 6 × linear`. The linear score grows with the length of the list, so the net decides more for short lists. Together they beat either one alone.

- **Linear model** (`training/model.py`): item-item collaborative filtering (EASE). Its score is the sum over the visitor's entries of the entry's weight for the candidate × what the entry counts for: `1 + 0.25 × (score − average score)` when liked, 1 when liked without a score, and 0.5 otherwise.
- An anime has no weight for its own franchise. The site never recommends from a started franchise, and without this rule the model leans on sequels and rates franchises the visitor hasn't started too low.
- For each anime it keeps the 800 largest weights by absolute value, only for anime that the product rules allow for some visitor. Negative weights matter for accuracy.
- **Neural net** (`training/net.py`): one hidden layer, trained to predict the favourites in hidden franchises from the rest of a list. The formula is in the `Net` docstring. It is worth most for short lists.
- **Reasons**: what a liked anime adds to a pick is how much the pick's score falls without it, with the average score unchanged. Name the two that add most, from different franchises, and count the others that add at least 0.01: "Because you liked A, B and 14 more", or "A and B" when there are no others. Skip a pick that no liked anime adds 0.01 to: every pick needs a reason. The net has to run again for each liked anime, so on long lists the reasons take most of the time. Ask for all picks in one call.
- Measured on about 8,800 users left out of training, with a quarter of each user's franchises hidden whole, because a visitor has seen no part of what the site recommends. Hiding single anime instead favours models that do worse on the site. Picks follow the product rules, with one for each franchise. A favourite is a hidden anime scored above the average of the visible ratings, and a top favourite one scored at least a standard deviation above it. A user's result is `favourites in the top 20 / min(20, favourites)`, counted in franchises; skip users with fewer than 2. The second column ranks and counts only anime outside the 500 most popular.

| | All anime | Outside the 500 most popular | Top favourites |
|---|---|---|---|
| Both models | 59% | 46% | 63% |
| Linear model only | 57% | 42% | 61% |
| Most popular | 34% | 6% | 35% |

- The model files `model.bin` (18 MB) and `net.bin` (20 MB) are committed and embedded in the binary. They contain MAL IDs and weights, and nothing about users.
- On the Linode, main picks take about 13 ms for a list of 300 entries, 33 ms for 1,000 and 85 ms for 3,000, and up to twice that when the host is busy. "Not interested" adds about 4 ms, however many anime it has. Requests share one CPU, so 20 at the same moment take 0.25-0.4 s with 300 entries and 0.6-0.8 s with 1,000. The first request after a start takes 0.1-0.4 s because the model files load from disk. The similar anime for the New section are found before the server starts to listen, and before a refreshed catalogue replaces the old one, so no visitor waits for them. That takes about 0.5 s on the Linode, and the log has the time as `recommendations prepared`.
- Together with the catalogue the app then uses 60-120 MB, about 40 MB of it for scoring. Keep the model files as strings: as slices they would take 38 MB of heap.
- One command on the owner's PC (8 GB RAM) repeats the training from the dataset and the SQLite catalogue. See [training/README.md](../training/README.md).

### Hosting

- Container limits: 200 MB memory, with `GOMEMLIMIT` at 150 MiB, and a lower CPU share than `our-players`.
- Caddy and the host setup belong to the `server` repo; its README says how to add an app. Nothing here touches `our-players`.
- Only this app's container joins the network `web-mal-assistant`, which `server` creates. Caddy is on every app's network, so give the container a unique name there, and use that name in the site file.
- The deploy script installs the site file with `/opt/server/add-site mal-assistant`, which checks the full Caddy config and puts the previous file back if Caddy rejects it.
- No `log` directive in the site file: it would bypass the filters that keep IP addresses out of Caddy's log.
- Caddy logs failed requests without the reason, so the app has to log its own errors.
- The owner deploys with a script: build on the PC, send over SSH, restart, check health. The steps, and how to roll back, are in [DEPLOY.md](DEPLOY.md).
- UptimeRobot checks both health endpoints. [DEPLOY.md](DEPLOY.md) has the monitors.

### Look

Dark and poster-led: cover art carries the colour on a quiet background. Designed for phones first. It must not look like MAL or suggest that MAL endorses it.

The mock-ups are in [design/](design/): open `design/index.html` in a browser to see every screen and message, phone and desktop. `style.css`, the fonts, the home page artwork and the message texts can be reused; the scripts only fake the states.

- Personal picks and New are two tabs that stay at the top while scrolling, so New is always one tap away. Filters apply to both.
- The "Not interested" button is labelled "Hide".
- The home page shows its own artwork, never MAL covers, because nothing is fetched before the button is pressed.
- Fonts are served by the site, not by Google. The files are cut down to Latin, common symbols and 次, "next"; other characters use the visitor's system font.

## How we know it works

| Part | Check |
|---|---|
| Model | The aim is the best result `compare.py` can find, not a fixed number. `train.py` refuses to write models below 58% and 43%, measured as in the Models section, because that means something broke. A list scored all 10s has liked anime. |
| Scoring in Go | Matches the training script's output for made-up lists stored as test fixtures. |
| New section in Go | Uses the same formula as `training/new_anime.py`. Change both together. |
| Product rules | One table-driven test per rule. On the owner's three private lists, run locally with `TestPrivateLists` in `server/internal/recommend`, which also prints the picks: no started franchise, no sequel, no explicit title, one entry per franchise. Attack on Titan and One Punch Man can be recommended. |
| MAL client | Tests against a fake MAL server: spacing, visitor priority, block and recovery, private, missing, empty and 1,000+ entry lists. |
| Jobs | Tests: resume after a restart, keep old data after a failure. On the Linode: three daily refreshes in a row without help. |
| Privacy | `TestPrivacy` sends a marker username, anime and IP address through every success and error path and finds them in no log or database. On the Linode: a POST cut off mid-body over HTTPS leaves no IP or username in Caddy's or the app's log. |
| Load | 20 visitors at once, with 300 entries each, against the fake MAL server on the Linode: at least 15 get picks and the rest a clear message (raise the per-IP limit for the test), `/recommendations` p95 under 300 ms, memory under 200 MB, and `our-players` health checks stay up. |
| Website | Vitest for storage, expiry, errors and filters. By hand on a phone and a desktop: every message, keyboard use, and Lighthouse accessibility of at least 95. |

Tests never call MAL. Fixtures contain no real user's list.

## Pull requests

Hosting and the MAL jobs come early: the relations take days to fetch, and MAL's limits are the biggest unknown.

1. **Server skeleton.** Go module, config, logging without personal data, `/health`, embedded placeholder page, Dockerfile. *Done when* the container answers `/health` and `scripts/check` passes.
2. **MAL client.** Request queue, priorities, block handling, typed errors, fake MAL server. *Done when* the MAL client tests pass and the real private-list response is recorded.
3. **Catalogue.** SQLite, daily refresh, relations job, in-memory copy, `/health/data`. *Done when* the job tests pass and a real local refresh loads about 31,000 anime. Also list which of the 200 most popular anime the prequel rule blocks, using real relations, for review before PR 8.
4. **Shared Caddy** (in `server` and `our-players`). Move Caddy out of `our-players` into its own project. *Done when* `our-players` works as before behind it, an example site file is served, and a POST cut off over HTTPS logs no address.
5. **Deploy.** Compose file, limits, site file behind a password, script, short runbook with rollback. *Done when* the site answers on its subdomain and the relations job is running on the Linode.
6. **Training.** Script, title matching fix, evaluation of the model, the "liked" rule and the New formula, model files, test fixtures. Uses the catalogue from PR 3. *Done when* the model check passes from a clean run.
7. **Scoring.** Load the models, find liked anime, score, give reasons. *Done when* Go matches the fixtures.
8. **Selection rules.** Franchises, exclusions, planned, filters, not interested. *Done when* the product rule tests and the check on the private lists pass.
9. **New section and short lists.** *Done when* tests cover each row of the short-list table, the New picks clearly differ between the three lists, and the owner finds both sections sensible for them.
10. **API.** The three endpoints, validation, size limits, per-IP limits. Scoring needs each anime only once and scores of 0-10; MAL can repeat an entry when a list changes between two pages. `notInterested` must not repeat an anime either. Find the similar anime for the New section right after the start and each catalogue refresh instead of in the first request, and measure on the Linode how long it takes. *Done when* the privacy test passes and picks for a real username come back from the Linode.
11. **Design.** Mock-ups of home, loading, results and error screens for phone and desktop. *Done when* the owner approves them.
12. **Website: getting a list.** SvelteKit setup, home, consent, loading, every message, browser storage, "Clear saved list". *Done when* every error can be shown using the fake MAL server, and the built container serves a file from `_app`.
13. **Website: results.** Picks, reasons, badges, New section, short-list notes, a button to refresh the list from MAL. *Done when* it matches the approved design on a phone and a desktop.
14. **Website: filters and "Not interested".** *Done when* both work without another MAL request and survive a reload.
15. **Launch.** Privacy policy, abuse contact, MAL credit, load test, uptime monitors for both health endpoints. *Done when* every check above passes. The deploy removes the password, so run the checks on the Linode before it. Then the owner notifies MAL.

PR 11 can be done at any time before 12, and PR 6 at any time between 3 and 7.

## Owner's tasks

| Before PR | Task |
|---|---|
| 2 | Provide a Client ID, and a test account whose list can be switched to private. |
| 15 | Set up forwarding for a contact address at `adveis.dev`. Approve the privacy policy. |

## Open risks

- The API agreement forbids processing users' personal information on the server (3(c)) and combining the API with materials MAL hasn't authorised in writing (3(a)(vii)). In-memory scoring and the ratings dataset could be read as breaking these. MAL may review the site after launch and can revoke the Client ID.
