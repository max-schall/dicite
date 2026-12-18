#!/usr/bin/env bash
# Baut dicite! für Windows, macOS und Linux nach dist/.
# Die fertigen Programme brauchen auf den Zielrechnern nichts weiter (keine Installation, kein Python).
# Nur zum Bauen nötig: Go (https://go.dev).
set -euo pipefail
cd "$(dirname "$0")"

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || date +%Y.%m.%d)}"
LDFLAGS="-s -w"
export CGO_ENABLED=0

mkdir -p dist
rm -f dist/dicite-* dist/dicite-* dist/*.tmp rsrc_windows_*.syso

echo "dicite! $VERSION"

bauen() { # GOOS GOARCH Ausgabedatei [zusätzliche ldflags]
  echo "  → $3"
  GOOS=$1 GOARCH=$2 go build -trimpath -buildvcs=false -ldflags "$LDFLAGS ${4:-}" -o "dist/$3" .
}

# Windows: Programmsymbol einbetten (Go nimmt rsrc_windows_<arch>.syso automatisch mit)
ICONS="build/icons/icon-16.png build/icons/icon-32.png build/icons/icon-48.png build/icons/icon-256.png"
go run ./tools/winicon amd64 rsrc_windows_amd64.syso $ICONS
go run ./tools/winicon arm64 rsrc_windows_arm64.syso $ICONS
# -H=windowsgui: kein schwarzes Konsolenfenster, nur das dicite!-Fenster
bauen windows amd64 dicite-windows.exe -H=windowsgui
bauen windows arm64 dicite-windows-arm.exe -H=windowsgui
rm -f rsrc_windows_*.syso
bauen linux   amd64 dicite-linux
bauen linux   arm64 dicite-linux-arm
bauen darwin  amd64 dicite-macos-intel.tmp
bauen darwin  arm64 dicite-macos-arm.tmp

# macOS: eine Datei für Intel- und Apple-Chips
echo "  → macOS (Intel + Apple-Chip)"
go run ./tools/macuniversal dist/dicite-macos dist/dicite-macos-intel.tmp dist/dicite-macos-arm.tmp
rm -f dist/*.tmp
echo "  → dicite-macos.zip (dicite.app mit Symbol)"
go run ./tools/macapp dist/dicite-macos build/icons dist/dicite-macos.zip "1.0"
rm -f dist/dicite-macos   # ohne .app hätte das Programm kein Symbol
chmod +x dist/dicite-linux dist/dicite-linux-arm

# Linux: AppImage, damit die Datei im Dateimanager ein Symbol hat.
# Braucht mksquashfs (Paket squashfs-tools) und lädt einmalig die
# AppImage-Laufzeit (fest auf eine Version und Prüfsumme gesetzt).
RUNTIME_TAG=20251108
declare -A RUNTIME_SHA=(
  [x86_64]=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
  [aarch64]=00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444
)
appimage() { # Programm Architektur Ausgabedatei
  local rt="build/appimage-runtime/runtime-$RUNTIME_TAG-$2"
  if [ ! -f "$rt" ]; then
    mkdir -p build/appimage-runtime
    curl -sSfL -o "$rt.tmp" "https://github.com/AppImage/type2-runtime/releases/download/$RUNTIME_TAG/runtime-$2"
    mv "$rt.tmp" "$rt"
  fi
  echo "${RUNTIME_SHA[$2]}  $rt" | sha256sum -c --quiet - || { rm -f "$rt"; exit 1; }
  local d; d=$(mktemp -d)
  install -m755 "dist/$1" "$d/AppRun"
  cp build/icons/icon-256.png "$d/dicite.png"
  ln -s dicite.png "$d/.DirIcon"
  printf '%s\n' '[Desktop Entry]' 'Type=Application' 'Name=dicite!' \
    'Comment=Anonymes Live-Feedback per Handy' 'Exec=AppRun' 'Icon=dicite' \
    'Terminal=false' 'Categories=Office;' 'StartupWMClass=dicite' > "$d/dicite.desktop"
  echo "  → $3"
  mksquashfs "$d" "dist/$3.tmp" -root-owned -noappend -comp zstd -quiet -no-progress >/dev/null
  cat "$rt" "dist/$3.tmp" > "dist/$3"
  chmod +x "dist/$3"
  rm -rf "$d" "dist/$3.tmp"
}
if command -v mksquashfs >/dev/null; then
  appimage dicite-linux     x86_64  dicite-linux.AppImage
  appimage dicite-linux-arm aarch64 dicite-linux-arm.AppImage
else
  echo "  (mksquashfs fehlt: keine AppImages gebaut)"
fi

( cd dist && sha256sum dicite-* > SHA256SUMS.txt )
ls -lh dist
