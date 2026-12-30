#!/bin/sh
# Develop in a container (.devcontainer/Containerfile) so Go and Node stay off the host.
#   ./dev.sh check   type-check the UI
#   ./dev.sh test    UI tests, go vet and Go tests
#   ./dev.sh build   build the UI and the daemon into build/
#   ./dev.sh shell   a shell in the container
# The image is built on first use and rebuilt when the Containerfile changes.
# Deploying (make deploy) needs your SSH keys, so run that on the host.
set -eu
image=localhost/picouch-dev
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)

run() {
  podman build -q -t "$image" "$here/.devcontainer" >/dev/null
  # label=disable: SELinux would otherwise block the project mount
  podman run --rm --userns=keep-id:uid=1000,gid=1000 --security-opt=label=disable \
    -v "$here:/workspace" -w /workspace "$@"
}

case ${1:-} in
  check) run "$image" sh -c 'cd ui && npm ci --silent && npm run check' ;;
  test) run "$image" make test ;;
  build) run "$image" make daemon ;;
  shell) run -it "$image" bash ;;
  *)
    echo "usage: $0 check|test|build|shell" >&2
    exit 2
    ;;
esac
