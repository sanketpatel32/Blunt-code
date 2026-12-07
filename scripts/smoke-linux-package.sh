#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "usage: scripts/smoke-linux-package.sh BluntCode-X.Y.Z-linux-amd64.tar.gz [ed25519-public-key]" >&2
}

fail() {
  echo "smoke-linux-package: $*" >&2
  exit 1
}

[ "$#" -ge 1 ] && [ "$#" -le 2 ] || { usage; exit 2; }
archive=$1
public_key=${2:-}
[ -f "$archive" ] || fail "archive not found: $archive"

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
root=$(cd -- "$script_dir/.." && pwd -P)
archive_dir=$(cd -- "$(dirname -- "$archive")" && pwd -P)
archive_base=$(basename -- "$archive")
archive="$archive_dir/$archive_base"

case "$archive_base" in
  BluntCode-*-linux-amd64.tar.gz) ;;
  *) fail "unexpected archive name: $archive_base" ;;
esac
release_name=${archive_base%.tar.gz}
version=${release_name#BluntCode-}
version=${version%-linux-amd64}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "cannot parse version from $archive_base"
[ -f "$archive.sha256" ] || fail "missing checksum sidecar: $archive.sha256"

scratch=$(mktemp -d "${TMPDIR:-/tmp}/bluntcode-linux-smoke.XXXXXX")
trap 'rm -rf -- "$scratch"' EXIT

(
  cd -- "$archive_dir"
  sha256sum --check "$archive_base.sha256"
)

if [ -f "$archive.sha256.sig" ]; then
  [ -n "$public_key" ] || fail "signature exists but no public key was supplied"
  (
    cd -- "$root"
    go run ./cmd/releasesign verify -pub "$public_key" -in "$archive.sha256" -sig "$archive.sha256.sig"
  )
elif [ -n "$public_key" ]; then
  fail "missing signature sidecar: $archive.sha256.sig"
else
  echo "signature: not present (unsigned development package)"
fi

entries="$scratch/archive.entries"
tar -tzf "$archive" > "$entries"
if grep -E '(^/|(^|/)\.\.(/|$))' "$entries" >/dev/null; then
  fail "archive contains an absolute or traversing path"
fi
first_top=$(cut -d/ -f1 "$entries" | sort -u)
if [ "$first_top" != "$release_name" ]; then
  fail "archive does not contain exactly the expected top-level directory $release_name"
fi

mkdir -p -- "$scratch/extract"
tar -xzf "$archive" -C "$scratch/extract"
packaged_bin="$scratch/extract/$release_name/bluntcode"
[ -x "$packaged_bin" ] || fail "packaged bluntcode is missing or not executable"
reported=$("$packaged_bin" --version | head -n 1)
[ "$reported" = "$version" ] || fail "packaged binary reports '$reported', expected '$version'"

ldd_output="$scratch/ldd.out"
if ldd "$packaged_bin" >"$ldd_output" 2>&1; then
  cat "$ldd_output" >&2
  fail "packaged binary is dynamically linked; expected a static CGO_ENABLED=0 binary"
fi
if ! grep -Eiq 'not a dynamic executable|statically linked' "$ldd_output"; then
  cat "$ldd_output" >&2
  fail "could not confirm the packaged binary is static"
fi

fixture="$scratch/fixture"
mkdir -p -- "$fixture"
git -C "$fixture" init -q
git -C "$fixture" config user.email "blunt-ci@example.invalid"
git -C "$fixture" config user.name "Blunt CI"
printf 'print("base")\n' > "$fixture/main.py"
git -C "$fixture" add main.py
git -C "$fixture" commit -qm "base"
base_sha=$(git -C "$fixture" rev-parse HEAD)
printf 'print("base")\nprint(undefined_name)\n' > "$fixture/main.py"
git -C "$fixture" add main.py
git -C "$fixture" commit -qm "introduce undefined name"
head_sha=$(git -C "$fixture" rev-parse HEAD)

scan_stdout="$scratch/scan.stdout"
scan_stderr="$scratch/scan.stderr"
set +e
XDG_DATA_HOME="$scratch/xdg" "$packaged_bin" scan "$fixture" --diff "$base_sha" --head "$head_sha" --profile quick --fail-on medium+ --quiet >"$scan_stdout" 2>"$scan_stderr"
scan_status=$?
set -e
cat "$scan_stdout"
cat "$scan_stderr" >&2

[ "$scan_status" -eq 1 ] || fail "scan --diff exit=$scan_status, expected 1 for an introduced medium finding"
grep -Fqx 'introduced 1 · related 0 · fixed 0 · block' "$scan_stdout" || fail "scan --diff did not print the expected introduced/block summary"

echo "smoke: package extraction, checksum/signature, static binary, and scan --diff passed"
