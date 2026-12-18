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

( cd dist && sha256sum dicite-* > SHA256SUMS.txt )
ls -lh dist
