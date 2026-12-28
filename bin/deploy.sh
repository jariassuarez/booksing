#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
(cd web && bun install --frozen-lockfile && bun run typecheck && bun run generate)
go test ./...
skaffold build
