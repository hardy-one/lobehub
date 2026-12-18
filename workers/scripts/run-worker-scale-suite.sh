#!/usr/bin/env bash
# Reproducible Layer 2A exit suite for lobe-parse / lobe-worker:
#   1. deterministic corrupted-input corpus across all supported formats
#   2. corrupted inputs through the real worker gRPC surface
#   3. >= 100 MiB deterministic PDF through the real lobe-worker binary with
#      peak RSS (VmHWM) and latency budget assertions
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT/workers"

echo "[scale-suite] run=corrupt_fuzz_corpus"
cargo test --release -p lobe-parse --test corrupt_fuzz -- --nocapture --test-threads=1

echo "[scale-suite] run=corrupt_worker_grpc"
cargo test --release -p lobe-worker --test corrupt_grpc -- --nocapture --test-threads=1

echo "[scale-suite] run=hundred_mib_pdf_scale"
cargo test --release -p lobe-worker --features scale-tests --test scale_pdf -- --nocapture --test-threads=1

echo "[scale-suite] all tests passed"
