#!/bin/sh
# Builds trkpteditor.app. This must be run on a Mac with Xcode's command line
# tools installed, because Gio uses cgo there.
set -eu
cd "$(dirname "$0")"

# The version number is defined in version.go.
version=$(sed -n 's/^const VERSION = "\(.*\)"$/\1/p' version.go)
if [ -z "$version" ]; then
    echo "Could not find VERSION in version.go." >&2
    exit 1
fi

working=$(mktemp -d)
trap 'rm -rf "$working"' EXIT

app="$working/trkpteditor.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$working/icon.iconset"

for size in 16 32 128 256 512; do
    double=$((size * 2))
    sips -s format png -z $size $size ../trkpt.svg --out "$working/icon.iconset/icon_${size}x${size}.png" > /dev/null
    sips -s format png -z $double $double ../trkpt.svg --out "$working/icon.iconset/icon_${size}x${size}@2x.png" > /dev/null
done
iconutil --convert icns "$working/icon.iconset" --output "$app/Contents/Resources/trkpteditor.icns"

cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key>
    <string>trkpteditor</string>
    <key>CFBundleIdentifier</key>
    <string>net.voussoir.trkpteditor</string>
    <key>CFBundleExecutable</key>
    <string>trkpteditor</string>
    <key>CFBundleIconFile</key>
    <string>trkpteditor</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleShortVersionString</key>
    <string>$version</string>
    <key>CFBundleVersion</key>
    <string>$version</string>
    <key>NSHighResolutionCapable</key>
    <true/>
</dict>
</plist>
PLIST

# Without this, the program would only run on this version of macOS or newer.
export MACOSX_DEPLOYMENT_TARGET=13.0
export CGO_CFLAGS="-O2 -g -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
export CGO_LDFLAGS="-O2 -g -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
CGO_ENABLED=1 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$app/Contents/MacOS/trkpteditor" .
codesign --force --sign - "$app"

# Only replace the previous build once everything has worked.
rm -rf trkpteditor.app
mv "$app" trkpteditor.app
echo "Built trkpteditor.app $version"
