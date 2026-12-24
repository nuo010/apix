#!/bin/sh
set -eu

if [ "$(uname -s)" != "Linux" ]; then
    echo "Run build-linux.sh on Linux; use build.sh on macOS and build.ps1 on Windows." >&2
    exit 1
fi

cd "$(dirname "$0")/.."
arch=${1:-$(go env GOHOSTARCH)}
case "$arch" in
    amd64)
        deb_arch="amd64"
        rpm_arch="x86_64"
        ;;
    arm64)
        deb_arch="arm64"
        rpm_arch="aarch64"
        ;;
    *)
        echo "Architecture must be amd64 or arm64." >&2
        exit 1
        ;;
esac

version=$(sed -n 's/^version[[:space:]]*=[[:space:]]*"\([^"]*\)".*/\1/p' viva.toml | head -n 1)
if [ -z "$version" ]; then
    echo "Missing version in viva.toml" >&2
    exit 1
fi

output_dir="dist/linux-$arch"
mkdir -p "$output_dir"

# Build GUI app and headless CLIs
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$output_dir/apix" ./cmd/apix
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$output_dir/apix-run" ./cmd/apix-run
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$output_dir/apix-load" ./cmd/apix-load

# 1. Tarball archive
tar_stage="$output_dir/apix-$version-linux-$arch"
rm -rf "$tar_stage"
mkdir -p "$tar_stage"
cp "$output_dir/apix" "$output_dir/apix-run" "$output_dir/apix-load" "$tar_stage/"
cp assets/icon.png "$tar_stage/apix.png"
tar -C "$output_dir" -czf "$output_dir/apix-$version-linux-$arch.tar.gz" "apix-$version-linux-$arch"
rm -rf "$tar_stage"

# 2. Debian (.deb) package
deb_root="$output_dir/deb-stage"
rm -rf "$deb_root"
mkdir -p "$deb_root/DEBIAN" \
         "$deb_root/usr/bin" \
         "$deb_root/usr/share/applications" \
         "$deb_root/usr/share/icons/hicolor/256x256/apps"

install -m 0755 "$output_dir/apix" "$deb_root/usr/bin/apix"
install -m 0755 "$output_dir/apix-run" "$deb_root/usr/bin/apix-run"
install -m 0755 "$output_dir/apix-load" "$deb_root/usr/bin/apix-load"
install -m 0644 assets/icon.png "$deb_root/usr/share/icons/hicolor/256x256/apps/apix.png"

cat > "$deb_root/usr/share/applications/apix.desktop" <<'EOF'
[Desktop Entry]
Name=apix
Comment=Local API client and load testing workbench
Exec=/usr/bin/apix
Icon=apix
Terminal=false
Type=Application
Categories=Development;Network;
EOF

cat > "$deb_root/DEBIAN/control" <<EOF
Package: apix
Version: $version
Section: devel
Priority: optional
Architecture: $deb_arch
Maintainer: apix <dev@apix.local>
Description: Local API client and load testing workbench
 apix is a pure-Go desktop API client built with Viva.
EOF

if command -v dpkg-deb >/dev/null 2>&1; then
    dpkg-deb --build --root-owner-group "$deb_root" "$output_dir/apix-${version}-linux-${arch}.deb"
else
    echo "dpkg-deb not found; skipping .deb creation" >&2
fi
rm -rf "$deb_root"

# 3. RPM (.rpm) package
if command -v rpmbuild >/dev/null 2>&1; then
    rpm_top="$(pwd)/$output_dir/rpmbuild"
    rm -rf "$rpm_top"
    mkdir -p "$rpm_top/BUILD" "$rpm_top/RPMS" "$rpm_top/SOURCES" "$rpm_top/SPECS" "$rpm_top/SRPMS"
    cp "$output_dir/apix" "$output_dir/apix-run" "$output_dir/apix-load" "$rpm_top/SOURCES/"
    cp assets/icon.png "$rpm_top/SOURCES/apix.png"

    cat > "$rpm_top/SPECS/apix.spec" <<EOF
Name:           apix
Version:        $version
Release:        1%{?dist}
Summary:        Local API client and load testing workbench
License:        MIT
URL:            https://github.com/nuo010/apix
BuildArch:      $rpm_arch

%description
apix is a pure-Go desktop API client built with Viva.

%install
mkdir -p %{buildroot}/usr/bin
mkdir -p %{buildroot}/usr/share/applications
mkdir -p %{buildroot}/usr/share/icons/hicolor/256x256/apps
install -m 0755 %{_sourcedir}/apix %{buildroot}/usr/bin/apix
install -m 0755 %{_sourcedir}/apix-run %{buildroot}/usr/bin/apix-run
install -m 0755 %{_sourcedir}/apix-load %{buildroot}/usr/bin/apix-load
install -m 0644 %{_sourcedir}/apix.png %{buildroot}/usr/share/icons/hicolor/256x256/apps/apix.png
cat > %{buildroot}/usr/share/applications/apix.desktop <<'DESKTOP'
[Desktop Entry]
Name=apix
Comment=Local API client and load testing workbench
Exec=/usr/bin/apix
Icon=apix
Terminal=false
Type=Application
Categories=Development;Network;
DESKTOP

%files
/usr/bin/apix
/usr/bin/apix-run
/usr/bin/apix-load
/usr/share/applications/apix.desktop
/usr/share/icons/hicolor/256x256/apps/apix.png
EOF

    rpmbuild --define "_topdir $rpm_top" --target "$rpm_arch" -bb "$rpm_top/SPECS/apix.spec"
    rpm_file=$(find "$rpm_top/RPMS" -name "*.rpm" | head -n 1)
    if [ -n "$rpm_file" ]; then
        cp "$rpm_file" "$output_dir/apix-${version}-linux-${arch}.rpm"
    fi
    rm -rf "$rpm_top"
else
    echo "rpmbuild not found; skipping .rpm creation" >&2
fi

ls -lh "$output_dir"/apix-"$version"-linux-"$arch".*
