#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'EOF'
usage: scripts/package-linux.sh [--version X.Y.Z] [--output-dir DIR] [--binary FILE] [--signing-key-file FILE] [--skip-pinned-key-verify]

Build BluntCode-X.Y.Z-linux-amd64.tar.gz, its .sha256 checksum, and optionally
sign that checksum with cmd/releasesign. --binary uses a prebuilt Linux amd64
bluntcode executable; without it the script builds one with CGO_ENABLED=0.
--skip-pinned-key-verify is for CI's disposable test key; release packaging
must keep the default pinned-key verification.
EOF
}

fail() {
  echo "package-linux: $*" >&2
  exit 1
}

version=""
output_dir=""
binary=""
signing_key_file=""
skip_pinned_key_verify=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --version)
      [ "$#" -ge 2 ] || fail "--version requires a value"
      version=$2
      shift 2
      ;;
    --output-dir)
      [ "$#" -ge 2 ] || fail "--output-dir requires a value"
      output_dir=$2
      shift 2
      ;;
    --binary)
      [ "$#" -ge 2 ] || fail "--binary requires a value"
      binary=$2
      shift 2
      ;;
    --signing-key-file)
      [ "$#" -ge 2 ] || fail "--signing-key-file requires a value"
      signing_key_file=$2
      shift 2
      ;;
    --skip-pinned-key-verify)
      skip_pinned_key_verify=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      fail "unknown argument: $1"
      ;;
  esac
done

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
root=$(cd -- "$script_dir/.." && pwd -P)

if [ -z "$version" ]; then
  version=$(tr -d '\r' < "$root/internal/build/version.go" | sed -n 's/^const Version = "\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)"$/\1/p')
fi
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "version must be X.Y.Z (got '$version')"

if [ -z "$output_dir" ]; then
  output_dir="$root/dist"
fi
mkdir -p -- "$output_dir"
output_dir=$(cd -- "$output_dir" && pwd -P)

staging=$(mktemp -d "$output_dir/.package-linux.XXXXXX")
trap 'rm -rf -- "$staging"' EXIT

if [ -z "$binary" ]; then
  binary="$staging/bluntcode"
  (
    cd -- "$root"
    GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o "$binary" ./cmd/bluntcode
  )
fi
[ -f "$binary" ] || fail "Linux binary not found: $binary"

if ! reported=$("$binary" --version 2>/dev/null | head -n 1); then
  fail "cannot run $binary; package on linux/amd64 or pass a runnable Linux binary with --binary"
fi
if [ "$reported" != "$version" ]; then
  fail "version mismatch: binary reports '$reported' but packaging '$version'"
fi

size_bytes=$(wc -c < "$binary" | tr -d '[:space:]')
if [ "$size_bytes" -gt $((20 * 1024 * 1024)) ]; then
  fail "binary size budget exceeded: $size_bytes bytes (budget <= 20 MiB); rebuild stripped"
fi

if [ -n "$signing_key_file" ]; then
  [ -f "$signing_key_file" ] || fail "signing key not found: $signing_key_file"
  signing_key_file=$(cd -- "$(dirname -- "$signing_key_file")" && pwd -P)/$(basename -- "$signing_key_file")
fi

release_name="BluntCode-$version-linux-amd64"
archive_name="$release_name.tar.gz"
payload="$staging/$release_name"
mkdir -p -- "$payload"
install -m 0755 -- "$binary" "$payload/bluntcode"
install -m 0644 -- "$root/README.md" "$payload/README.md"
mkdir -p -- "$payload/docs"
install -m 0644 -- "$root"/docs/*.md "$payload/docs/"
install -m 0644 -- "$root/LICENSE" "$payload/LICENSE"
install -m 0644 -- "$root/THIRD_PARTY_NOTICES.md" "$payload/THIRD_PARTY_NOTICES.md"

tar -C "$staging" -czf "$staging/$archive_name" "$release_name"
hash=$(sha256sum "$staging/$archive_name")
hash=${hash%% *}
printf '%s  %s' "$hash" "$archive_name" > "$staging/$archive_name.sha256"

pinned_key=$(sed -n 's/^[[:space:]]*var[[:space:]]\+ReleaseSigningKey[[:space:]]*=[[:space:]]*"\([^"]*\)".*$/\1/p' "$root/internal/selfupdate/signing_key.go" | head -n 1)
signed=0
if [ -n "$signing_key_file" ]; then
  (
    cd -- "$root"
    go run ./cmd/releasesign sign -key "$signing_key_file" -in "$staging/$archive_name.sha256" -out "$staging/$archive_name.sha256.sig"
    if [ -n "$pinned_key" ] && [ "$skip_pinned_key_verify" -eq 0 ]; then
      go run ./cmd/releasesign verify -pub "$pinned_key" -in "$staging/$archive_name.sha256" -sig "$staging/$archive_name.sha256.sig"
    fi
  )
  signed=1
elif [ -n "$pinned_key" ]; then
  fail "internal/selfupdate/signing_key.go pins a release signing key; pass --signing-key-file"
fi

mv -f -- "$staging/$archive_name" "$output_dir/$archive_name"
mv -f -- "$staging/$archive_name.sha256" "$output_dir/$archive_name.sha256"
if [ "$signed" -eq 1 ]; then
  mv -f -- "$staging/$archive_name.sha256.sig" "$output_dir/$archive_name.sha256.sig"
  echo "Signature: $output_dir/$archive_name.sha256.sig"
else
  rm -f -- "$output_dir/$archive_name.sha256.sig"
fi

echo "Package: $output_dir/$archive_name"
echo "SHA256:  $hash"
