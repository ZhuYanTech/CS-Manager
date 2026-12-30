#!/usr/bin/env bash
set -euo pipefail

: "${GITHUB_REPOSITORY:?}" "${GITHUB_OUTPUT:?}" "${TAG:?}"
[[ "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 1
version=${TAG#v}
archive="zhuyan-tech-cs-manager-$version.tgz"
[[ "$1" == /*/"$archive" ]] || exit 1
notes=(--generate-notes)
if [[ -s "docs/releases/$version.md" ]]; then notes=(--notes-file "$PWD/docs/releases/$version.md"); fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
cp "$1" "$archive"
tar -xOzf "$archive" package/package.json | jq -se --arg version "$version" '
  length == 1 and (.[0] | .name == "@zhuyan-tech/cs-manager" and .version == $version
    and .repository.url == "git+https://github.com/ZhuYanTech/CS-Manager.git")' >/dev/null
platforms=(CS-Manager-darwin-arm64.zip cs-manager-linux-x64 cs-manager-win32-x64.exe)
for file in "${platforms[@]}"; do
  tar -xOzf "$archive" "package/assets/$file" > "$file"
  test -s "$file"
done
sha256sum "${platforms[@]}" "$archive" > SHA256SUMS
sha256sum SHA256SUMS | cat SHA256SUMS - > expected

# The tag endpoint cannot reliably distinguish a draft from a missing release.
# A failed request must never fall through to creation.
endpoint="repos/$GITHUB_REPOSITORY/releases"
find_release() {
  gh api --paginate "$endpoint?per_page=100" | jq -sce --arg tag "$TAG" '
    if length == 0 or any(.[]; type != "array") then error("Invalid release list") else . end |
    [.[][] | select(.tag_name == $tag)] |
    if length > 1 then error("Ambiguous release tag") else .[0] // {} end'
}

release=$(find_release)
if [[ "$release" == '{}' ]]; then
  gh release create "$TAG" --repo "$GITHUB_REPOSITORY" --draft --verify-tag --title "$TAG" "${notes[@]}"
  # The releases list can still contain the pre-create snapshot. Retry only
  # the read, never the creation or an upload with an unknown outcome.
  for delay in 0 1 2 4 8 15; do
    if (( delay )); then sleep "$delay"; fi
    release=$(find_release)
    if [[ "$release" != '{}' ]]; then break; fi
  done
  if [[ "$release" == '{}' ]]; then
    echo "Created draft $TAG is not visible yet. Re-run failed jobs to resume." >&2
    exit 1
  fi
fi

check_assets() {
  jq -e --arg tag "$TAG" '.tag_name == $tag and .name == $tag and
    (.id | type == "number") and (.draft | type == "boolean") and (.assets | type == "array")' \
    <<< "$release" >/dev/null
  missing=()
  local digest file remote
  while read -r digest file; do
    remote=$(jq -r --arg file "$file" '
      [.assets[] | select(.name == $file)] |
      if length == 0 then "missing" elif length == 1 then .[0].digest else "duplicate" end' <<< "$release")
    if [[ "$remote" == missing ]]; then
      missing+=("$file")
    elif [[ "$remote" != "sha256:$digest" ]]; then
      echo "Refusing to replace unverified or conflicting asset $file" >&2
      exit 1
    fi
  done < expected
}

check_assets
if (( ${#missing[@]} )); then
  gh release upload "$TAG" --repo "$GITHUB_REPOSITORY" "${missing[@]}"
  release=$(gh api "$endpoint/$(jq -r .id <<< "$release")")
  check_assets
  (( ${#missing[@]} == 0 )) || { echo "Incomplete release upload" >&2; exit 1; }
fi
if jq -e '.draft' <<< "$release" >/dev/null; then
  # Never publish a draft containing unrelated assets.
  jq -e '.assets | length == 5' <<< "$release" >/dev/null
  release=$(gh api --method PATCH "$endpoint/$(jq -r .id <<< "$release")" -F draft=false)
  check_assets
  (( ${#missing[@]} == 0 )) || exit 1
  jq -e '.draft == false' <<< "$release" >/dev/null
fi
awk -v archive="$archive" '$2 == archive {print "sha256=" $1}' SHA256SUMS >> "$GITHUB_OUTPUT"
