#!/usr/bin/env bash
# Install a released Pandora on a GitHub Actions runner (see action.yml).
# Nothing is unpacked or run before the archive passes both checks.
set -euo pipefail

repo=RafaSG13/Pandora

fail() {
  echo "::error::setup-pandora: $1"
  exit 1
}

version="${VERSION#v}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] ||
  fail "set the input 'version' to a release, for example 1.2.0"

case "$RUNNER_OS" in
  Linux) os=linux ext=tar.gz ;;
  macOS) os=darwin ext=tar.gz ;;
  Windows) os=windows ext=zip ;;
  *) fail "unsupported system $RUNNER_OS" ;;
esac
case "$RUNNER_ARCH" in
  X64) arch=amd64 ;;
  ARM64) arch=arm64 ;;
  *) fail "unsupported CPU $RUNNER_ARCH" ;;
esac

archive="pandora_${version}_${os}_${arch}.${ext}"
dir="$RUNNER_TEMP/pandora-$version"
mkdir -p "$dir/bin"
cd "$dir"

# Git Bash on Windows has no shasum; older macOS has no sha256sum.
sha256=(sha256sum)
command -v sha256sum > /dev/null || sha256=(shasum -a 256)

gh release download "v$version" --repo "$repo" --pattern "$archive" --pattern checksums.txt --clobber
grep -F "  $archive" checksums.txt | "${sha256[@]}" -c -
# The signer and the tag are fixed too, so an archive of another workflow or release is refused.
gh attestation verify "$archive" --repo "$repo" \
  --signer-workflow "$repo/.github/workflows/release.yml" --source-ref "refs/tags/v$version"

if [[ "$ext" == zip ]]; then
  # Windows' own tar reads zip files; Git Bash has no unzip and its tar cannot.
  "$SYSTEMROOT/System32/tar.exe" -xf "$archive" -C bin pandora.exe
else
  tar -xzf "$archive" -C bin pandora
fi
bin/pandora --version
echo "$dir/bin" >> "$GITHUB_PATH"
