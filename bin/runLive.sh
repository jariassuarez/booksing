#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
workingdir=$(mktemp -d)
container=""
frontend=""
cleanup_booksing_dev() {
    if [[ -n "$frontend" ]]; then kill "$frontend" 2>/dev/null || true; fi
    if [[ -n "$container" ]]; then docker stop "$container" >/dev/null || true; fi
    echo "Development data retained at $workingdir"
}
trap cleanup_booksing_dev EXIT

container=$(docker run --rm -d -p 127.0.0.1::7700 -e MEILI_NO_ANALYTICS=true getmeili/meilisearch:v1.6)
export BOOKSING_MEILIADDRESS="http://$(docker port "$container" 7700/tcp)"
curl --fail --silent --show-error --retry-connrefused --retry 8 "$BOOKSING_MEILIADDRESS/health"
cp -R testdata/import "$workingdir/import"
export BOOKSING_IMPORTDIR="$workingdir/import"
export BOOKSING_FAILDIR="$workingdir/failed"
export BOOKSING_BOOKDIR="$workingdir/books"
export BOOKSING_BINDADDRESS=127.0.0.1:7133
export BOOKSING_LOGLEVEL=debug
export NITRO_HOST=127.0.0.1
export NITRO_PORT=3000

(cd web && exec bun run dev) &
frontend=$!
air -c .air.conf
