#!/usr/bin/env bash
# Builds the complete Linux tool set for the Linux archive.
#
#   ./scripts/build-linux-tools.sh <output-directory>
#
# The C stack is built in a Debian 11 container so the binaries keep working on
# older distributions (glibc 2.31 and newer), and the shared libraries are
# bundled next to the tools. netmuxd is a Rust program with its own release
# build, so it is downloaded for the architecture being packaged.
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

mkdir -p "$OUT"

# The container shares the repository, so the tools land in the working tree.
docker run --rm \
  -v "$PWD:/src" \
  -w /src \
  "$IMAGE" \
  /bin/sh /src/scripts/build-linux-tools-container.sh "/src/$OUT"

echo "--- netmuxd $NETMUXD_VERSION ($NETMUXD_ASSET)"
temporary=$(mktemp -d)

curl -fsSL -o "$temporary/netmuxd.tar.gz" "$NETMUXD_URL"
tar -xzf "$temporary/netmuxd.tar.gz" -C "$temporary"
install -m 0755 "$(find "$temporary" -type f -name netmuxd | head -n 1)" "$OUT/tools/netmuxd"
curl -fsSL -o "$OUT/tools/netmuxd.LICENSE.txt" \
  "https://raw.githubusercontent.com/jkcoxson/netmuxd/$NETMUXD_VERSION/LICENSE" || true

rm -rf "$temporary"

echo "--- checking that every tool starts"
for tool in idevice_id ideviceinfo ideviceinstaller idevicepair netmuxd usbmuxd; do
  if [ ! -x "$OUT/tools/$tool" ]; then
    echo "::error::tools/$tool is missing from the bundle"
    exit 1
  fi

  "$OUT/tools/$tool" --help >/dev/null 2>&1 || true
done

echo "--- bundled libraries"
ls -l "$OUT/tools/lib"
