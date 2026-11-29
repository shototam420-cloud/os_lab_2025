#!/bin/sh
set -eu
mkdir -p /out
profile=${BENCH_PROFILE:-full}
case "$profile" in full|smoke) ;; *) echo "Invalid BENCH_PROFILE" >&2; exit 2 ;; esac
dest="/out/$profile-$(date -u +%Y%m%dT%H%M%S)-$$"
mkdir "$dest"
{
  date -u
  uname -a
  s3fs --version
  goofys --version
  printf 'endpoint=%s\n' "$S3_ENDPOINT"
  printf 'client=Go, direct HTTP SigV4\n'
  printf 'profile=%s\n' "$profile"
} >"$dest/versions.txt" 2>&1
trap 'for tool in goofys s3fs; do sh /usr/local/share/lab/mount-s3.sh stop "$tool" "/mnt/$tool" || true; done' EXIT
rc=0
s3bench -profile "$profile" -csv "$dest/raw.csv" >"$dest/run.log" 2>&1 || rc=$?
cat "$dest/run.log"
if [ -s "$dest/raw.csv" ]; then
  python3 /usr/local/share/lab/charts.py "$dest/raw.csv"
fi
printf 'Results: %s\n' "$dest"
exit "$rc"
