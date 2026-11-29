#!/bin/sh
set -eu
volume="fuse-lab-check-$(date +%s)-$$"
docker volume create "$volume" >/dev/null
trap 'docker volume rm "$volume" >/dev/null' EXIT
docker compose run --rm --no-deps -v "$volume:/data" sqlitefs check-mount write
docker compose run --rm --no-deps -v "$volume:/data" sqlitefs check-mount read
