#!/bin/sh
# Benchmark harness (perf plan P6.3): runs the Go benchmark
# suite for the hot paths — JSON marshaling of a 500-chapter
# series detail and imgproxy downscales. CI runs this warn-only
# for the first month (see .github/workflows/ci.yml); locally it
# is the before/after evidence for perf changes.
set -e
cd "$(dirname "$0")/../backend"
GO=${GO:-go}
$GO test -run '^$' -bench . -benchmem ./internal/httpapi/ ./internal/imgproxy/
