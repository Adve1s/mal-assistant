#!/usr/bin/env bash
# Builds the image here, sends it to the host over SSH, restarts the app and checks its health. See docs/DEPLOY.md.
# Usage: deploy/deploy.sh <ssh-target>
set -euo pipefail

[[ $# -eq 1 && $1 != -* ]] || { echo "usage: deploy/deploy.sh <ssh-target>   (e.g. root@<server-ip>)" >&2; exit 2; }
target=$1
dir=/opt/mal-assistant

cd "$(dirname "$0")/.."

# The tag names a commit, so the build must be exactly that commit.
if [[ -n $(git status --porcelain) ]]; then
  echo "refusing to deploy: uncommitted or untracked changes (git status)" >&2
  exit 1
fi
branch=$(git rev-parse --abbrev-ref HEAD)
[[ $branch == main ]] || echo "warning: deploying from '$branch', not main" >&2
tag=$(git rev-parse --short HEAD)
image=localhost/mal-assistant:$tag

# Before the slow part.
ssh "$target" "grep -q '^MAL_CLIENT_ID=.' $dir/.env && test -x /opt/server/add-site && docker network inspect web-mal-assistant >/dev/null" || {
  echo "$target isn't set up: it needs MAL_CLIENT_ID in $dir/.env, and /opt/server with the network web-mal-assistant (docs/DEPLOY.md)" >&2
  exit 1
}

if docker info >/dev/null 2>&1; then tool=docker; else tool=podman; fi
echo "building $image with $tool"
"$tool" build -f deploy/Dockerfile -t "$image" .

echo "sending $image to $target"
"$tool" save "$image" | gzip | ssh "$target" "docker load"
scp deploy/compose.yaml "$target:$dir/"
# `$a\` ends the last line with a newline if an edit by hand left it without one.
ssh "$target" "cd $dir && sed -i -e '/^IMAGE_TAG=/d' -e '\$a\\' .env && echo 'IMAGE_TAG=$tag' >> .env && docker compose up -d --wait && docker compose ps"
ssh "$target" "/opt/server/add-site mal-assistant" < deploy/mal-assistant.caddy

# From outside, so it also covers DNS, the certificate and Caddy. The first certificate can take a minute.
curl -fsS --connect-timeout 5 --max-time 10 --retry 20 --retry-delay 3 --retry-all-errors https://tsugimi.adveis.dev/health || {
  echo "$tag is running but not healthy: see \"When something is wrong\" in docs/DEPLOY.md" >&2
  exit 1
}
echo "deployed $tag"
