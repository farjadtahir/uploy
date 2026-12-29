package deploy

import (
	"fmt"

	"github.com/farjadtahir/uploy/internal/project"
)

// nodePackages installs what package-lock.json lists, for a site that is not a
// Node app but runs Node programs. Each lock file gets its own folder, so a
// deploy never changes packages that the live release is using, an unchanged
// lock file costs nothing, and a rollback finds the packages it had.
func (s *Session) nodePackages() Command {
	return Command{Run: "npm ci --omit=dev", Source: "recipe", script: `set -e
command -v npm >/dev/null 2>&1 || { echo 'npm was not found on the server. Install Node.js there, or make it available to commands run over ssh.' >&2; exit 1; }
key=$({ node -v; cat package-lock.json; if [ -f .npmrc ]; then cat .npmrc; fi; } | sha256sum | cut -c1-16)
dir=` + s.at(".uploy", "node") + `/$key
if [ ! -f "$dir/.ready" ]; then
  rm -rf "$dir"
  mkdir -p "$dir"
  cp package.json package-lock.json "$dir/"
  if [ -f .npmrc ]; then cp .npmrc "$dir/"; fi
  (cd "$dir" && npm ci --omit=dev --no-audit --no-fund) >&2
  mkdir -p "$dir/node_modules"
  : > "$dir/.ready"
fi
rm -rf node_modules
ln -s "../../.uploy/node/$key/node_modules" node_modules`}
}

// pruneNode removes package folders that no release links to any more.
func (s *Session) pruneNode() string {
	return `for d in ` + s.at(".uploy", "node") + `/*/; do
[ -d "$d" ] || continue
want="../../.uploy/node/$(basename "$d")/node_modules"
used=
for r in ` + s.at("releases") + `/*; do if [ "$(readlink "$r/node_modules")" = "$want" ]; then used=1; fi; done
if [ -z "$used" ]; then rm -rf "$d"; fi
done
`
}

func needNodeFiles(files project.Manifest) error {
	for _, name := range []string{"package.json", "package-lock.json"} {
		if _, ok := files[name]; !ok {
			return fmt.Errorf("node_modules: true needs %s in the project folder, and it is missing or excluded", name)
		}
	}
	return nil
}
