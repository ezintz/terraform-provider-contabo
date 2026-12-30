#!/usr/bin/env bash
# Checks a release before it is published: every file is there, unchanged,
# signed by the release key, and attested by build.yml for this tag and commit.
# Prints a digest of all files to compare before publishing.
set -euo pipefail

fail() {
  echo "::error::$1" >&2
  exit 1
}

tag=$1 version=${1#v}
prefix="terraform-provider-contabo_${version}"
sums="${prefix}_SHA256SUMS"
here=$(cd "$(dirname "$0")" && pwd)

# Written out, because a list taken from the build would not show what the build left out.
built=$(
  for target in \
    darwin_amd64 darwin_arm64 \
    freebsd_386 freebsd_amd64 freebsd_arm freebsd_arm64 \
    linux_386 linux_amd64 linux_arm linux_arm64 \
    windows_386 windows_amd64 windows_arm64; do
    printf '%s\n' "${prefix}_${target}.zip"
  done
  printf '%s\n' "${prefix}_manifest.json"
)
files=$(printf '%s\n' "$built" "$sums" "${sums}.sig")
: "${COMMIT:?}"

same() {
  diff <(sort <<<"$2") <(sort <<<"$3") >&2 || fail "The $1 are not the expected ones (< expected, > found)"
}

gh release download "$tag" --repo "$GITHUB_REPOSITORY"
same 'files of the release' "$files" "$(ls)"
same 'files in SHA256SUMS' "$built" "$(awk '{print $2}' "$sums")"
sha256sum --check --strict --quiet "$sums" >&2 || fail 'A file does not match SHA256SUMS'

gnupghome=$(mktemp -d)
trap 'rm -rf "$gnupghome"' EXIT
chmod 700 "$gnupghome"
export GNUPGHOME=$gnupghome
gpg --batch --quiet --import "$here/release-key.asc"
gpg --batch --verify "${sums}.sig" "$sums" >&2 || fail 'The signature of SHA256SUMS is wrong'

attested() {
  gh attestation verify "$@" --repo "$GITHUB_REPOSITORY" \
    --signer-workflow "$GITHUB_REPOSITORY/.github/workflows/build.yml" \
    --source-ref "refs/tags/$tag" --source-digest "$COMMIT" --deny-self-hosted-runners >/dev/null ||
    fail "No valid attestation: $*"
}
while read -r file; do attested "$file"; done <<<"$built"

echo "$tag is complete: $(wc -l <<<"$files") files" >&2
sha256sum -- * | LC_ALL=C sort | sha256sum | cut -d' ' -f1
