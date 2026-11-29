#!/bin/sh
set -eu
test -c /dev/fuse || { echo "Linux host must expose /dev/fuse" >&2; exit 1; }
sqlitefs /mnt/sqlite -f -s &
pid=$!
trap 'fusermount3 -u /mnt/sqlite 2>/dev/null || true; kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true' EXIT
i=0
until grep -q ' /mnt/sqlite ' /proc/mounts; do
  kill -0 "$pid" || exit 1
  i=$((i+1))
  test "$i" -lt 50 || exit 1
  sleep 0.1
done
case "${1:-}" in
  write)
    mkdir /mnt/sqlite/docs
    (umask 0777; touch /mnt/sqlite/docs/zero)
    test "$(stat -c %a /mnt/sqlite/docs/zero)" = 0
    rm /mnt/sqlite/docs/zero
    touch /mnt/sqlite/docs/check
    printf abc >/mnt/sqlite/docs/check
    printf d >>/mnt/sqlite/docs/check
    test "$(cat /mnt/sqlite/docs/check)" = abcd
    if rmdir /mnt/sqlite/docs; then exit 1; fi
    printf z | dd of=/mnt/sqlite/docs/check bs=1 seek=6 conv=notrunc 2>/dev/null
    test "$(od -An -v -tx1 /mnt/sqlite/docs/check | tr -d ' \n')" = 6162636400007a
    : >/mnt/sqlite/docs/check
    test ! -s /mnt/sqlite/docs/check
    rm /mnt/sqlite/docs/check
    rmdir /mnt/sqlite/docs
    printf persistent >/mnt/sqlite/saved
    ;;
  read)
    test "$(cat /mnt/sqlite/saved)" = persistent
    rm /mnt/sqlite/saved
    ;;
  *) exit 2 ;;
esac
fusermount3 -u /mnt/sqlite
wait "$pid"
trap - EXIT
echo "FUSE check passed: $1"
