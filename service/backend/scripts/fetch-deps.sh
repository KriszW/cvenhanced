#!/bin/sh
# Downloads the Go modules of the module in the current directory (go.mod/go.sum).
# Run from the Go module's folder: scripts/fetch-deps.sh
set -eu
exec go mod download
