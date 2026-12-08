#!/usr/bin/env bash
set -euo pipefail
umask 022
cd -- "$(dirname -- "$0")"

package=kde-blockbench-thumbnailer
target=${1:-raw}
usage() {
    printf 'Usage: %s [raw | deb [--version VERSION] | arch [--version VERSION]]\n' "$0" >&2
    exit 1
}

case "$target" in
    raw) (( $# <= 1 )) || usage; tools=(go) ;;
    deb) tools=(go dpkg dpkg-deb dpkg-query find xargs) ;;
    arch) tools=(go makepkg fakeroot tar gzip sha256sum) ;;
    *) usage ;;
esac

if [[ "$target" != raw ]]; then
    case $# in
        1) tag=${RELEASE_TAG:-} ;;
        2) [[ -n "$2" && "$2" != -* ]] || usage; tag=$2 ;;
        3) [[ "$2" == --version && -n "$3" ]] || usage; tag=$3 ;;
        *) usage ;;
    esac
    if [[ -z "$tag" ]] && command -v git >/dev/null; then
        tag=$(git describe --tags --exact-match HEAD 2>/dev/null || true)
    fi
    if [[ -z "$tag" && -t 0 ]]; then
        read -r -p 'Package version (X.Y.Z or vX.Y.Z): ' tag || exit 1
    fi
    number='(0|[1-9][0-9]*)'
    if [[ ! "$tag" =~ ^v?($number\.$number\.$number)$ ]]; then
        printf 'Pass --version X.Y.Z or build from a version tag. Got: %s\n' "${tag:-<none>}" >&2
        exit 1
    fi
    version=${BASH_REMATCH[1]}
fi

for tool in "${tools[@]}"; do
    if ! command -v "$tool" >/dev/null; then
        printf 'Missing build dependency: %s (see README.md).\n' "$tool" >&2
        exit 1
    fi
done

if [[ "$target" != arch ]]; then
    mkdir -p bin/raw
    CGO_ENABLED=0 GOOS=linux GOARCH=$(go env GOHOSTARCH) go build \
        -trimpath -buildvcs=false -ldflags='-s -w' \
        -o "bin/raw/$package" "./src/cmd/$package"
fi
if [[ "$target" == raw ]]; then
    exit 0
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' HUP TERM

if [[ "$target" == arch ]]; then
    output="$PWD/bin/arch"
    mkdir -p "$output"
    archive="$package-$version.tar.gz"
    tar --transform "s|^|$package-$version/|" -czf "$work/$archive" \
        LICENSE LICENSES README.md AGENTS.md build.sh go.mod src
    install -m 0644 src/packaging/arch/PKGBUILD "$work/PKGBUILD"
    checksum=$(sha256sum "$work/$archive")
    cd "$work"
    PKGDEST="$output" SRCDEST="$work" BUILDDIR="$work" \
        BBMODEL_PACKAGE_VERSION="$version" BBMODEL_SOURCE_SHA256="${checksum%% *}" \
        makepkg --cleanbuild --clean --force
    exit 0
fi

stage="$work/debian"
arch=$(dpkg --print-architecture)
install -Dm755 "bin/raw/$package" "$stage/usr/bin/$package"
install -Dm644 src/packaging/blockbench.thumbnailer "$stage/usr/share/thumbnailers/blockbench.thumbnailer"
install -Dm644 "src/packaging/$package.xml" "$stage/usr/share/mime/packages/$package.xml"
doc="$stage/usr/share/doc/$package"
mkdir -p "$doc"
goroot=$(go env GOROOT)
go_license="$goroot/LICENSE"
if [[ ! -f "$go_license" ]]; then
    go_package=$(dpkg-query -S "$goroot/bin/go")
    go_license="/usr/share/doc/${go_package%%: *}/copyright"
fi
{
    printf '%s\nCopyright (C) the kde-blockbench-thumbnailer contributors\nLicense: GPL-3.0-only\n\n' "$package"
    cat LICENSE
    printf '\nGo standard library\n\n'
    cat "$go_license"
    printf '\nthree-blockbench\n\n'
    cat LICENSES/three-blockbench.txt
} > "$doc/copyright"
mkdir -p "$stage/DEBIAN" bin/deb
cat > "$stage/DEBIAN/control" <<EOF
Package: $package
Version: $version
Architecture: $arch
Maintainer: Zincles <zincles@localhost>
Section: kde
Priority: optional
Depends: kio6 (>= 6.6.0), shared-mime-info
Description: Blockbench model thumbnails for KDE
 Renders static BBModel previews for the Dolphin file manager.
EOF
(cd "$stage" && find usr -type f -print0 | sort -z | xargs -0 md5sum > DEBIAN/md5sums)
dpkg-deb --root-owner-group --build "$stage" "bin/deb/${package}_${version}_${arch}.deb"
