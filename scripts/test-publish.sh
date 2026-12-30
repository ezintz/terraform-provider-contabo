#!/usr/bin/env bash
# Tests verify-release.sh with a stand-in for gh and real throwaway GPG keys.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
# gpg sockets fail on long paths, so keep GNUPGHOME short.
gpghome=$(mktemp -d /tmp/gpg.XXXXXX)
chmod 700 "$gpghome"
trap 'gpgconf --homedir "$gpghome" --kill all; rm -rf "$tmp" "$gpghome"' EXIT

export GNUPGHOME=$gpghome
gpg --batch --quiet --passphrase '' --quick-generate-key "Test Key 1 <test1@example.com>" default default never
gpg --batch --quiet --passphrase '' --quick-generate-key "Test Key 2 <test2@example.com>" default default never

mkdir "$tmp/scripts" "$tmp/bin"
cp "$here/verify-release.sh" "$tmp/scripts/verify-release.sh"
gpg --batch --quiet --armor --export test1@example.com >"$tmp/scripts/release-key.asc"

export STATE=$tmp/state GITHUB_REPOSITORY=example/app COMMIT=c0ffee
cat >"$tmp/bin/gh" <<'EOF'
#!/usr/bin/env bash
case "$1 $2" in
  "release download")
    cp "$STATE"/release/* . ;;
  "attestation verify")
    case " $* " in
      *" --repo example/app --signer-workflow example/app/.github/workflows/build.yml --source-ref refs/tags/v1.2.3 --source-digest c0ffee --deny-self-hosted-runners "*) ;;
      *) exit 1 ;;
    esac
    ! grep -qxF -- "$3" "$STATE/unattested" ;;
  *) exit 1 ;;
esac
EOF
command -v sha256sum >/dev/null || printf '#!/bin/sh\nexec shasum -a 256 "$@"\n' >"$tmp/bin/sha256sum"
chmod +x "$tmp/bin/"*
export PATH=$tmp/bin:$PATH

prefix="terraform-provider-contabo_1.2.3"
sums="${prefix}_SHA256SUMS"

fresh() {
  rm -rf "$STATE" "$tmp/empty"
  mkdir -p "$STATE/release" "$tmp/empty"
  : >"$STATE/unattested"
  cd "$STATE/release"
  local target
  for target in \
    darwin_amd64 darwin_arm64 \
    freebsd_386 freebsd_amd64 freebsd_arm freebsd_arm64 \
    linux_386 linux_amd64 linux_arm linux_arm64 \
    windows_386 windows_amd64 windows_arm64; do
    echo "$target" >"${prefix}_${target}.zip"
  done
  echo '{}' >"${prefix}_manifest.json"
  sha256sum -- * >"$tmp/sums"
  mv "$tmp/sums" "$sums"
  gpg --batch --yes --quiet --detach-sign --local-user test1@example.com --output "${sums}.sig" "$sums"
  cd "$tmp/empty"
}

failed=0
result() {
  if [ "$1" = true ]; then echo "ok    $2"; else
    echo "FAIL  $2" && sed 's/^/      /' "$tmp/out"
    failed=1
  fi
}
accepts() {
  local name=$1 ok=true && shift
  "$@" >"$tmp/out" 2>&1 || ok=false
  result "$ok" "$name"
}
refuses() {
  local name=$1 message=$2 ok=true && shift 2
  if "$@" >"$tmp/out" 2>&1; then ok=false; fi
  grep -qF -- "$message" "$tmp/out" || ok=false
  result "$ok" "$name"
}
verify=("$tmp/scripts/verify-release.sh" v1.2.3)

fresh && accepts 'a complete release' "${verify[@]}"
listed=$(for file in "$STATE"/release/*; do echo "$(sha256sum <"$file" | cut -d' ' -f1)  ${file##*/}"; done |
  LC_ALL=C sort | sha256sum | cut -d' ' -f1)
result "$([ "$(tail -n 1 "$tmp/out")" = "$listed" ] && echo true)" 'its last line is the expected digest'

fresh && rm "$STATE/release/${prefix}_linux_386.zip"
refuses 'a missing file' 'files of the release are not' "${verify[@]}"

fresh && touch "$STATE/release/extra"
refuses 'an extra file' 'files of the release are not' "${verify[@]}"

fresh && sed -i.bak /linux_386/d "$STATE/release/$sums" && rm "$STATE/release/${sums}.bak"
refuses 'a file without a checksum' 'files in SHA256SUMS are not' "${verify[@]}"

fresh && echo changed >"$STATE/release/${prefix}_linux_386.zip"
refuses 'a changed file' 'does not match SHA256SUMS' "${verify[@]}"

fresh && gpg --batch --yes --quiet --detach-sign --local-user test2@example.com \
  --output "$STATE/release/${sums}.sig" "$STATE/release/$sums"
refuses 'a signature by the other key' 'The signature of SHA256SUMS is wrong' "${verify[@]}"

fresh && rm "$STATE/release/${sums}.sig"
refuses 'a missing signature' 'files of the release are not' "${verify[@]}"

fresh && sort -r "$STATE/release/$sums" >"$tmp/rev" && mv "$tmp/rev" "$STATE/release/$sums"
refuses 'SHA256SUMS changed after signing' 'The signature of SHA256SUMS is wrong' "${verify[@]}"

fresh && echo "${prefix}_manifest.json" >"$STATE/unattested"
refuses 'a file without attestation' "No valid attestation: ${prefix}_manifest.json" "${verify[@]}"

fresh && COMMIT=other refuses 'attestations of another commit' 'No valid attestation' "${verify[@]}"

exit "$failed"
