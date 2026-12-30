#!/usr/bin/env bash
set -euo pipefail

# Only the operator's independently computed digest authorizes a draft build.
# Never run the uploaded launcher in this job or in the release writer.
: "${GITHUB_REPOSITORY:?}" "${RUNNER_TEMP:?}" "${TAG:?}" "${SHA256:?}"
[[ "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && "$SHA256" =~ ^[0-9a-f]{64}$ ]]
commit=$(git rev-parse --verify "refs/tags/$TAG^{commit}")
[[ "$commit" == "$1" ]]
name="zhuyan-tech-cs-manager-${TAG#v}.tgz"
endpoint="repos/$GITHUB_REPOSITORY/releases"
asset=$(gh api --paginate "$endpoint?per_page=100" |
  jq -ser --arg tag "$TAG" --arg name "$name" --arg digest "sha256:$SHA256" '
    [.[][] | select(.tag_name == $tag)] |
    select(length == 1) | .[0] | select(.draft and .name == $tag) |
    [.assets[] | select(.name == $name and .digest == $digest and .state == "uploaded")] |
    select(length == 1) | .[0].id | numbers') || {
  echo "Expected a unique $TAG draft with a matching $name digest" >&2
  exit 1
}
[[ "$asset" =~ ^[0-9]+$ ]]
mkdir -p "$RUNNER_TEMP/recovery"
file="$RUNNER_TEMP/recovery/$name"
gh api -H 'Accept: application/octet-stream' "$endpoint/assets/$asset" > "$file"
echo "$SHA256  $file" | sha256sum -c -
for path in package.json README.md bin/cs-manager.js; do
  git show "$commit:npm/$path" > "$RUNNER_TEMP/tag-file"
  tar -xOzf "$file" "package/$path" | cmp "$RUNNER_TEMP/tag-file" -
done
