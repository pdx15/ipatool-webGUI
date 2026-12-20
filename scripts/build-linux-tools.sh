#!/usr/bin/env bash
# Builds the complete Linux tool set for the Linux archive.
#
#   ./scripts/build-linux-tools.sh <output-directory>
#
# The output directory is created if needed and may be given relative to the
# current directory; it has to live inside the repository, because the container
# builds only see the repository that is mounted into it.
#
# The C stack is built in a Debian 11 container so the binaries keep working on
# older distributions (glibc 2.31 and newer), and every shared library they need
# is bundled next to them. netmuxd is a Rust program with its own release build,
# so it is downloaded for the architecture being packaged.
#
# Everything the GUI needs at run time ends up in <output-directory>/tools, which
# is exactly the layout findToolInAppBundle() expects.
set -euo pipefail

OUT="${1:-tools}"
ARCH="${ARCH:-$(uname -m)}"
IMAGE="${IMAGE:-debian:11}"

case "$ARCH" in
  x86_64 | amd64) NETMUXD_ASSET="netmuxd-x86_64-unknown-linux-gnu.tar.gz" ;;
  aarch64 | arm64) NETMUXD_ASSET="netmuxd-aarch64-unknown-linux-gnu.tar.gz" ;;
  *)
    echo "::error::unsupported architecture: $ARCH"
    exit 1
    ;;
esac

NETMUXD_VERSION="${NETMUXD_VERSION:-v0.4.4}"
NETMUXD_URL="${NETMUXD_URL:-https://github.com/jkcoxson/netmuxd/releases/download/$NETMUXD_VERSION/$NETMUXD_ASSET}"

if ! command -v docker >/dev/null 2>&1; then
  echo "::error::docker is required to build the Linux tool set"
  exit 1
fi

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(dirname "$script_dir")

mkdir -p "$OUT"
out_abs=$(cd "$OUT" && pwd)

case "$out_abs" in
  "$repo_root"/*) container_out="/src/${out_abs#"$repo_root"/}" ;;
  *)
    echo "::error::$out_abs is outside the repository ($repo_root); the container cannot write there"
    exit 1
    ;;
esac

# The container shares the repository, so the tools land in the working tree.
docker run --rm \
  -v "$repo_root:/src" \
  -w /src \
  "$IMAGE" \
  /bin/sh /src/scripts/build-linux-tools-container.sh "$container_out"

# The container writes as root, so the rest of the script (and the checkout it
# leaves behind) has to take the files over.
if [ "$(id -u)" -ne 0 ] && command -v sudo >/dev/null 2>&1; then
  sudo chown -R "$(id -u):$(id -g)" "$out_abs"
fi

echo "--- netmuxd $NETMUXD_VERSION ($NETMUXD_ASSET)"
temporary=$(mktemp -d)

curl -fsSL -o "$temporary/netmuxd.tar.gz" "$NETMUXD_URL"
tar -xzf "$temporary/netmuxd.tar.gz" -C "$temporary"
install -m 0755 "$(find "$temporary" -type f -name netmuxd | head -n 1)" "$out_abs/tools/netmuxd"
curl -fsSL -o "$out_abs/tools/netmuxd.LICENSE.txt" \
  "https://raw.githubusercontent.com/jkcoxson/netmuxd/$NETMUXD_VERSION/LICENSE" || true

rm -rf "$temporary"

echo "--- checking that every tool is in place"
for tool in idevice_id ideviceinfo ideviceinstaller idevicepair netmuxd usbmuxd; do
  if [ ! -x "$out_abs/tools/$tool" ]; then
    echo "::error::tools/$tool is missing from the bundle"
    exit 1
  fi
done

if [ ! -f "$out_abs/tools/udev/39-usbmuxd.rules" ]; then
  echo "::error::tools/udev/39-usbmuxd.rules is missing from the bundle"
  exit 1
fi

echo "--- bundled libraries"
ls -l "$out_abs/tools/lib"
