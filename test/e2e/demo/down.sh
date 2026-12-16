#!/bin/sh
# Remove only the uniquely named demo stack recorded in the private state file.
set -eu
state=${1:?missing demo state file}
if [ ! -f "$state" ]; then
  echo "No retained Echo demo."
  exit 0
fi
project=$(sed -n 's/^COMPOSE_PROJECT_NAME=//p' "$state")
image=$(sed -n 's/^ECHO_PLAYWRIGHT_IMAGE=//p' "$state")
case "$project" in
echo-playwright-????????????) ;;
*)
  echo "Invalid demo project" >&2; exit 1
  ;;
esac
case "$image" in
echo-playwright:????????????????) ;;
*)
  echo "Invalid demo image" >&2; exit 1
  ;;
esac
# Reject non-hex suffixes rather than allowing arbitrary Docker names.
case "${project#echo-playwright-}${image#echo-playwright:}" in
*[!0-9a-f]*)
  echo "Invalid demo state" >&2; exit 1
  ;;
esac
ECHO_PLAYWRIGHT_IMAGE="$image" docker compose --env-file "$state" \
  -f test/e2e/compose/compose.yaml -p "$project" down --volumes --remove-orphans
if docker image inspect "$image" >/dev/null 2>&1; then
  docker image rm "$image"
fi
rm -f "$state"
