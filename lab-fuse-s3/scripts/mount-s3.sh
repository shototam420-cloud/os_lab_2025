#!/bin/sh
set -eu
action=$1 tool=$2 target=$3
case "$tool:$target" in s3fs:/mnt/s3fs|goofys:/mnt/goofys) ;; *) exit 2 ;; esac
mounted() { grep -q " $target " /proc/mounts; }
if [ "$action" = stop ] || [ "$action" = cold ]; then
  if mounted; then fusermount -u "$target"; fi
  if [ "$action" = stop ]; then exit 0; fi
fi
test -c /dev/fuse || { echo "/dev/fuse not available" >&2; exit 1; }
mkdir -p "$target"
if [ "$tool" = s3fs ]; then
  umask 077
  printf '%s:%s\n' "$AWS_ACCESS_KEY_ID" "$AWS_SECRET_ACCESS_KEY" >/tmp/lab-s3fs-password
  # Root is fixed inside this disposable bench container.
  mkdir -p /cache/s3fs
  find /cache/s3fs -mindepth 1 -delete
  s3fs lab-bucket "$target" -o passwd_file=/tmp/lab-s3fs-password \
    -o url="$S3_ENDPOINT" -o endpoint="$AWS_REGION" -o use_path_request_style \
    -o use_cache=/cache/s3fs
else
  goofys --endpoint "$S3_ENDPOINT" --region "$AWS_REGION" lab-bucket "$target"
fi
mounted || { echo "Mount failed: $tool" >&2; exit 1; }
