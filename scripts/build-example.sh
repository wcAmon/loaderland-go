#!/bin/sh
set -eu

if [ "$#" -ne 1 ] || [ -z "$1" ]; then
  echo "usage: $0 OUTPUT_DIR" >&2
  exit 2
fi

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_dir=$(CDPATH= cd -- "$script_dir/.." && pwd)
output_dir=$1

mkdir -p -- "$output_dir"
output_dir=$(CDPATH= cd -- "$output_dir" && pwd)
(
  cd -- "$repo_dir"
  CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -trimpath -ldflags='-s -w' -o "$output_dir/main.wasm" ./examples/hello
)
cp -- "$repo_dir/examples/hello/index.html" "$output_dir/index.html"
cp -- "$repo_dir/examples/hello/loader.json" "$output_dir/loader.json"
