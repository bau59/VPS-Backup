#!/usr/bin/env bash
set -euxo pipefail

VERSION="${VERSION:-}"
ARCH="${ARCH:-}"
BINARY="${BINARY:-bin/vps-backup}"
DIST_DIR="${DIST_DIR:-dist}"

VERSION="${VERSION#release/}"
VERSION="${VERSION#v}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "VERSION must be a stable semantic version (for example 0.1.1)" >&2
  exit 1
fi

case "$ARCH" in
  amd64) MAC_ARCH="x86_64" ;;
  arm64) MAC_ARCH="arm64" ;;
  *)
    echo "ARCH must be amd64 or arm64, got: $ARCH" >&2
    exit 1
    ;;
esac

if [[ ! -x "$BINARY" ]]; then
  echo "Built executable not found or not executable: $BINARY" >&2
  exit 1
fi

ACTUAL_ARCHS="$(lipo -archs "$BINARY")"
case " $ACTUAL_ARCHS " in
  *" $MAC_ARCH "*) ;;
  *)
    echo "Wrong macOS binary architecture: expected $MAC_ARCH, got $ACTUAL_ARCHS" >&2
    exit 1
    ;;
esac

APP_NAME="VPS Backup"
APP_BUNDLE="$DIST_DIR/$APP_NAME.app"
STAGING_DIR="$DIST_DIR/.dmg-root"
DMG_PATH="$DIST_DIR/vps-backup-macos-$ARCH.dmg"
ZIP_PATH="$DIST_DIR/vps-backup-macos-$ARCH.zip"
MOUNT_POINT="$(mktemp -d "${TMPDIR:-/tmp}/vps-backup-dmg.XXXXXX")"
MOUNTED=0

cleanup() {
  if [[ "$MOUNTED" -eq 1 ]]; then
    hdiutil detach "$MOUNT_POINT" -quiet >/dev/null 2>&1 || true
  fi
  rm -rf "$MOUNT_POINT" "$STAGING_DIR"
}
trap cleanup EXIT

mkdir -p "$DIST_DIR" "$APP_BUNDLE/Contents/MacOS" "$APP_BUNDLE/Contents/Resources"
ICON_SOURCE="build/darwin/icons.icns"
if [[ ! -s "$ICON_SOURCE" ]]; then
  echo "macOS app icon not found: $ICON_SOURCE" >&2
  exit 1
fi
cp "$ICON_SOURCE" "$APP_BUNDLE/Contents/Resources/AppIcon.icns"
cp "$BINARY" "$APP_BUNDLE/Contents/MacOS/vps-backup"
chmod 0755 "$APP_BUNDLE/Contents/MacOS/vps-backup"

cat > "$APP_BUNDLE/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>VPS Backup</string>
  <key>CFBundleExecutable</key>
  <string>vps-backup</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>com.bau59.vpsbackup</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>VPS Backup</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>$VERSION</string>
  <key>CFBundleVersion</key>
  <string>$VERSION</string>
  <key>LSApplicationCategoryType</key>
  <string>public.app-category.utilities</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSPrincipalClass</key>
  <string>NSApplication</string>
</dict>
</plist>
PLIST

printf 'APPL????' > "$APP_BUNDLE/Contents/PkgInfo"
plutil -lint "$APP_BUNDLE/Contents/Info.plist"

# Ad-hoc signing validates the bundle structure but is not Developer ID signing or notarization.
codesign --force --deep --sign - --timestamp=none "$APP_BUNDLE"
codesign --verify --deep --strict --verbose=2 "$APP_BUNDLE"

ditto -c -k --sequesterRsrc --keepParent "$APP_BUNDLE" "$ZIP_PATH"

mkdir -p "$STAGING_DIR"
ditto "$APP_BUNDLE" "$STAGING_DIR/$APP_NAME.app"
ln -s /Applications "$STAGING_DIR/Applications"
if ! hdiutil create -volname "$APP_NAME" -srcfolder "$STAGING_DIR" -ov -format UDZO "$DMG_PATH"; then
  echo "hdiutil create failed; available disk space and staging contents:" >&2
  df -h "$DIST_DIR" >&2 || true
  ls -lah "$DIST_DIR" >&2 || true
  hdiutil info >&2 || true
  exit 1
fi

unzip -Z -1 "$ZIP_PATH" | grep -Fx "$APP_NAME.app/Contents/MacOS/vps-backup" >/dev/null
hdiutil attach "$DMG_PATH" -readonly -nobrowse -mountpoint "$MOUNT_POINT" -quiet
MOUNTED=1
test -x "$MOUNT_POINT/$APP_NAME.app/Contents/MacOS/vps-backup"
test -s "$MOUNT_POINT/$APP_NAME.app/Contents/Resources/AppIcon.icns"
test -L "$MOUNT_POINT/Applications"
hdiutil detach "$MOUNT_POINT" -quiet
MOUNTED=0

# The .app is already included in the DMG and ZIP; keep release artifacts file-only.
rm -rf "$APP_BUNDLE"

echo "Created and verified:"
ls -lh "$DMG_PATH" "$ZIP_PATH"
