#!/bin/sh
# Builds release/RasPiMen.app. Run it through "make mac", which first builds the
# server programs that the app installs on the Pi.
set -eu
cd "$(dirname "$0")/../.."

VERSION=$1
APP=release/RasPiMen.app
WORK=release/mac
RES=$APP/Contents/Resources
mkdir -p "$APP/Contents/MacOS" "$RES" "$WORK/icon.iconset"

# ARCHS="x86_64" builds faster while developing.
ARCHS=${ARCHS:-x86_64 arm64}
binaries=
pids=
for arch in $ARCHS; do
  swiftc -O -swift-version 5 -target "$arch-apple-macos13.0" -o "$WORK/$arch" desktop/mac/*.swift &
  pids="$pids $!"
  binaries="$binaries $WORK/$arch"
done
for pid in $pids; do wait "$pid"; done # stops at the first failed build
# shellcheck disable=SC2086
lipo -create $binaries -output "$APP/Contents/MacOS/RasPiMen"

for size in 16 32 128 256 512; do
  sips -s format png -z $size $size web/public/icon.svg --out "$WORK/icon.iconset/icon_${size}x$size.png" >/dev/null
  double=$((size * 2))
  sips -s format png -z $double $double web/public/icon.svg --out "$WORK/icon.iconset/icon_${size}x$size@2x.png" >/dev/null
done
iconutil -c icns "$WORK/icon.iconset" -o "$RES/icon.icns"
cp release/raspimen-linux-arm64 release/raspimen-linux-armv6 scripts/install.sh "$RES/"

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key><string>io.github.mirkomol.raspimen</string>
  <key>CFBundleName</key><string>RasPiMen</string>
  <key>CFBundleExecutable</key><string>RasPiMen</string>
  <key>CFBundleIconFile</key><string>icon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$VERSION</string>
  <key>CFBundleVersion</key><string>$VERSION</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSApplicationCategoryType</key><string>public.app-category.utilities</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSLocalNetworkUsageDescription</key><string>RasPiMen connects to your Raspberry Pi on the home network.</string>
  <key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
</dict>
</plist>
PLIST
codesign --force --sign - "$APP"
echo "Built $APP $VERSION"
