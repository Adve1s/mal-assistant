# Deploying

`https://tsugimi.adveis.dev` runs on the owner's Linode, `172.104.146.58`, as the Compose project `mal-assistant` in `/opt/mal-assistant`. The host, and the Caddy in front of every app, belong to the private `server` repo.

Each block says where to run it: **on your computer** (from the repo root) or **on the host** (`ssh root@172.104.146.58`).

## First-time setup

DNS: an `A` record from `tsugimi` to `172.104.146.58`, set to "DNS only". Behind Cloudflare's proxy, visitors would share its IP addresses and the per-IP limit.

**On the host**, store the MAL Client ID. It isn't shown while you paste it:
```bash
mkdir -p /opt/mal-assistant && cd /opt/mal-assistant
read -rsp 'MAL Client ID: ' id && (umask 077 && echo "MAL_CLIENT_ID=$id" > .env); unset id
grep -c '^MAL_CLIENT_ID=.' .env
```
Success: the last command prints `1`. Then deploy. To replace the ID later, do the same, including the deploy.

## Deploy

**On your computer:**
```bash
git switch main && git pull
deploy/deploy.sh root@172.104.146.58
```
Success: it ends with `ok` and `deployed <commit>`. The site is down for a few seconds. Jobs go on where they stopped.

After the first deploy, `/health/data` says that the catalogue has never been loaded for about 10 minutes. The relations then take about 2 days.

## Check

**On your computer:**
```bash
curl -sS -w '%{http_code}\n' https://tsugimi.adveis.dev/health/data
curl -sS -o /dev/null -w '%{http_code}\n' https://tsugimi.adveis.dev/
```
Success: `ok` and `200`, then `200`.

**On the host**, count the anime whose relations are known:
```bash
python3 -c "import sqlite3; print(sqlite3.connect('file:$(docker volume inspect -f '{{.Mountpoint}}' mal-assistant_data)/catalogue.db?mode=ro', uri=True).execute('SELECT count(fetched_at) FROM relation_fetches').fetchone()[0])"
```
Success: it grows by about 6 a minute, up to about 17,000.

## Monitoring

UptimeRobot, free plan (5-minute checks, email alerts), with two **HTTP(s)** monitors:

| Monitor | URL | Down means |
|---|---|---|
| Tsugimi host | `https://tsugimi.adveis.dev/health` | The host, Docker, Caddy or the app is down, or DNS or the certificate is broken. |
| Tsugimi data | `https://tsugimi.adveis.dev/health/data` | The catalogue is over 3 days old or MAL calls have been failing for 6 hours. Open the URL for the reason. |

When both are down, see "When something is wrong". When only the data is, look for warnings in the app's log.

## Rollback

Earlier images stay on the host. **On the host:**
```bash
cd /opt/mal-assistant
grep '^IMAGE_TAG=' .env
docker images localhost/mal-assistant
```
The first line is the running version. Put an earlier tag in place of `<tag>`:
```bash
sed -i 's/^IMAGE_TAG=.*/IMAGE_TAG=<tag>/' .env
docker compose up -d --wait
curl -fsS https://tsugimi.adveis.dev/health
```
Success: `ok`. This doesn't bring back an earlier `compose.yaml` or site file. For those, run `git switch --detach <tag>` on your computer and deploy from there. Always do that for `677f021` and older: they have no privacy policy, and their site file puts the site behind a password.

## When something is wrong

- **The app:** `cd /opt/mal-assistant && docker compose ps -a && docker compose logs --tail 50`.
- **A 502 or a certificate error:** see "When something is wrong" in the `server` repo's README.
- **`add-site` failed:** the new version is running with the previous site file. Fix `deploy/mal-assistant.caddy` and deploy again.
- **Never run `docker compose down -v`:** it deletes the relations.
