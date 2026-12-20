#!/bin/sh
# Builds the libimobiledevice tool set for Linux inside a Debian container.
#
# Run through scripts/build-linux-tools.sh, not directly: that script mounts the
# repository and passes the directory the finished tools go to.
#
# The builds are deliberately old-based: Debian 11 carries glibc 2.31, so the
# binaries also start on Debian 11+, Ubuntu 20.04+, RHEL 9 and anything newer.
# Every shared library the tools need is copied into tools/lib and the binaries
# get an RPATH of $ORIGIN/lib, so the archive neither depends on the
# distribution packages nor needs LD_LIBRARY_PATH.
set -eu

OUT="$1"

LIBPLIST_VERSION="${LIBPLIST_VERSION:-2.6.0}"
GLUE_VERSION="${GLUE_VERSION:-1.3.0}"
LIBMUXD_VERSION="${LIBMUXD_VERSION:-2.1.0}"
LIBTATSU_VERSION="${LIBTATSU_VERSION:-1.0.4}"
IMOBILEDEVICE_VERSION="${IMOBILEDEVICE_VERSION:-1.4.0}"
IDEVICEINSTALLER_VERSION="${IDEVICEINSTALLER_VERSION:-1.2.0}"
# usbmuxd 1.1.1 still declares plist_format_t itself, which collides with
# libplist 2.6, so the daemon is taken from the upstream commit that fixed it.
USBMUXD_REF="${USBMUXD_REF:-78a75a31a6c016782a7aeb82cc14b331a7adbc83}"

# Where the GUI installs usbmuxd and its systemd unit, so the udev rules that
# ship in the archive point at the right place.
INSTALL_PREFIX="/usr/local/lib/ipatool-webgui"
UNIT_NAME="ipatool-webgui-usbmuxd.service"

echo "Building the Linux tool set for $OUT"

# Debian 11 is the oldest base whose glibc (2.31) still covers Ubuntu 20.04,
# Debian 11, RHEL 9 and everything newer. Its packages have left the regular
# mirrors for the archive, which keeps the same release and needs no signature
# refresh beyond the expired Release file.
if grep -q '^11\.' /etc/debian_version 2>/dev/null; then
  cat > /etc/apt/sources.list <<'ARCHIVE'
deb http://archive.debian.org/debian bullseye main
deb http://archive.debian.org/debian-security bullseye-security main
ARCHIVE
  apt-get -o Acquire::Check-Valid-Until=false -o Acquire::Retries=3 update -qq
else
  apt-get update -qq
fi

DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends \
  build-essential autoconf automake libtool pkg-config make git ca-certificates \
  gettext autopoint libusb-1.0-0-dev libudev-dev libzip-dev libssl-dev \
  libcurl4-openssl-dev zlib1g-dev patchelf >/dev/null

work=$(mktemp -d)
prefix="$work/prefix"
trap 'rm -rf "$work"' EXIT

# Each project is installed into $prefix and the next one has to find it there,
# which pkg-config and the compiler only do when told about that prefix.
export PKG_CONFIG_PATH="$prefix/lib/pkgconfig:$prefix/share/pkgconfig"
export CPPFLAGS="-I$prefix/include"
export LDFLAGS="-L$prefix/lib"

cd "$work"

clone() {
  name="$1"
  version="$2"
  git clone --quiet --depth 1 --branch "$version" "https://github.com/libimobiledevice/$name.git" "$name"
}

clone libplist "$LIBPLIST_VERSION"
clone libimobiledevice-glue "$GLUE_VERSION"
clone libusbmuxd "$LIBMUXD_VERSION"
clone libtatsu "$LIBTATSU_VERSION"
clone libimobiledevice "$IMOBILEDEVICE_VERSION"
clone ideviceinstaller "$IDEVICEINSTALLER_VERSION"

git clone --quiet https://github.com/libimobiledevice/usbmuxd.git usbmuxd
git -C usbmuxd checkout --quiet --detach "$USBMUXD_REF"

# A failing build is far away from the line that caused it, and only a handful of
# log lines survive into the job annotations, so each stage reports its own tail.
fail() {
  stage="$1"
  logfile="$2"
  echo "::error::$current_project failed at $stage"
  # The annotations GitHub keeps are few, so the diagnostic lines come first and
  # only a couple of trailing make lines follow.
  grep -i -m 6 -E 'error:|error [0-9]|undefined reference|No such file' "$logfile" 2>/dev/null | while IFS= read -r line; do
    echo "::error::$current_project $stage: $line"
  done
  tail -n 3 "$logfile" | while IFS= read -r line; do
    echo "::error::$current_project $stage end: $line"
  done
  exit 1
}

# The dependency order matters: every project links against the previous ones.
build() {
  current_project="$1"
  shift
  echo "--- building $current_project"
  (
    cd "$current_project"
    ./autogen.sh --prefix="$prefix" "$@" >"$work/$current_project.configure.log" 2>&1 ||
      fail configure "$work/$current_project.configure.log"
    make -j"$(nproc)" >"$work/$current_project.build.log" 2>&1 ||
      fail make "$work/$current_project.build.log"
    make install >"$work/$current_project.install.log" 2>&1 ||
      fail install "$work/$current_project.install.log"
  )
}

build libplist --without-cython
build libimobiledevice-glue
build libusbmuxd
build libtatsu
build libimobiledevice --without-cython
build ideviceinstaller
build usbmuxd --without-systemd

mkdir -p "$OUT/tools/lib" "$OUT/tools/udev"

for tool in idevice_id ideviceinfo ideviceinstaller idevicepair usbmuxd; do
  # usbmuxd installs itself into sbin, the client tools into bin.
  source_path=""
  for candidate in "$prefix/bin/$tool" "$prefix/sbin/$tool"; do
    if [ -x "$candidate" ]; then
      source_path="$candidate"
      break
    fi
  done

  if [ -z "$source_path" ]; then
    echo "::error::$tool was not built"
    exit 1
  fi

  cp "$source_path" "$OUT/tools/$tool"
  # $ORIGIN/lib keeps the bundle relocatable: the archive can be unpacked
  # anywhere and the tools still find their own libraries.
  patchelf --set-rpath '$ORIGIN/lib' "$OUT/tools/$tool"
done

for library in "$prefix"/lib/libplist*.so* "$prefix"/lib/libimobiledevice*.so* \
                 "$prefix"/lib/libusbmuxd*.so* "$prefix"/lib/libtatsu*.so*; do
  [ -e "$library" ] || continue
  # -P keeps the versioned names and their symlinks; the destination is removed
  # first so an existing link that points back at the source cannot make cp
  # stop with "same file".
  name=$(basename "$library")
  rm -f "$OUT/tools/lib/$name"
  cp -P "$library" "$OUT/tools/lib/$name"
done

# Libraries that were linked from the distribution (libusb, libudev, libcurl
# and their own dependencies) have to travel too, otherwise the tools need
# packages that the archive is supposed to replace. glibc itself is left alone:
# the container's glibc is the floor, not part of the bundle.
collect_runtime_libraries() {
  out_dir=$(cd "$OUT/tools" && pwd -P)
  pending=$(ls -1 "$OUT/tools"/* "$OUT/tools"/lib/* 2>/dev/null)
  seen=""

  while [ -n "$pending" ]; do
    next=""
    for file in $pending; do
      [ -f "$file" ] || continue
      for dependency in $(ldd "$file" 2>/dev/null | awk '/=>/ {print $3}'); do
        case "$(basename "$dependency")" in
          # glibc, the dynamic loader and the compiler runtime are part of every
          # supported distribution and must never be shadowed.
          libc.so.6 | libm.so.6 | libpthread.so.0 | libdl.so.2 | librt.so.1 | \
            libresolv.so.2 | libanl.so.1 | libutil.so.1 | libnsl.so.1 | \
            libgcc_s.so.1 | ld-linux*.so* | linux-vdso.so.1) continue ;;
        esac

        # ldd reports dependencies through the RPATH, so the ones that are
        # already in the bundle resolve into the bundle itself.
        case "$dependency" in "$out_dir"/*) continue ;; esac

        case " $seen " in
          *" $dependency "*) continue ;;
        esac

        seen="$seen $dependency"

        # ldd names the soname, which is usually a symlink to the real file, so
        # the file itself is copied under its own name and the soname is
        # recreated as a link: copying only the link leaves it dangling.
        real=$(readlink -f "$dependency")
        real_name=$(basename "$real")
        soname=$(basename "$dependency")

        rm -f "$OUT/tools/lib/$real_name" "$OUT/tools/lib/$soname"
        cp -P "$real" "$OUT/tools/lib/$real_name"
        if [ "$soname" != "$real_name" ]; then
          ln -s "$real_name" "$OUT/tools/lib/$soname"
        fi
        next="$next $OUT/tools/lib/$(basename "$dependency")"
      done
    done
    pending="$next"
  done
}

collect_runtime_libraries

for library in "$OUT/tools/lib"/*; do
  # A versioned name may be a link to a file that was copied under its own name
  # already; patchelf follows the link, so only the real files are rewritten.
  if [ -L "$library" ]; then
    continue
  fi

  patchelf --set-rpath '$ORIGIN' "$library"
done

# The rules come with @sbindir@ placeholders: fill in where the GUI installs
# usbmuxd and let a plugged-in device pull the bundled service in.
sed -e "s|@sbindir@|$INSTALL_PREFIX|g" \
    -e "s|@udev_activation_rule@|TAG+=\"systemd\", ENV{SYSTEMD_WANTS}=\"$UNIT_NAME\"|g" \
    -e 's|OWNER="usbmux", ||' \
    usbmuxd/udev/39-usbmuxd.rules.in > "$OUT/tools/udev/39-usbmuxd.rules"

if grep -q '@' "$OUT/tools/udev/39-usbmuxd.rules"; then
  echo "::error::the udev rules still contain unresolved placeholders:"
  cat "$OUT/tools/udev/39-usbmuxd.rules"
  exit 1
fi

# The licence texts travel with the bundle: the libraries are LGPL and the
# archive may be redistributed as is.
for project in libplist libimobiledevice-glue libusbmuxd libtatsu libimobiledevice ideviceinstaller usbmuxd; do
  for candidate in "$project/COPYING" "$project/COPYING.LESSER" "$project/LICENSE"; do
    if [ -f "$candidate" ]; then
      cp "$candidate" "$OUT/tools/LICENSES-$project-$(basename "$candidate")"
    fi
  done
done

echo "Tool set ready:"
ls -l "$OUT/tools" "$OUT/tools/lib"
