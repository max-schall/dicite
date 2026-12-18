// macapp packt das macOS-Programm als „Dicite.app“ mit Symbol in eine ZIP-Datei.
//
//	go run ./tools/macapp programm symbolordner ausgabe.zip version
//
// Das Symbol (.icns) wird aus PNG-Dateien icon-<größe>.png zusammengesetzt.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "Aufruf: macapp programm symbolordner ausgabe.zip version")
		os.Exit(2)
	}
	programm, err := os.ReadFile(os.Args[1])
	pruefe(err)
	icns := baueIcns(os.Args[2])
	version := strings.TrimPrefix(os.Args[4], "v")

	f, err := os.Create(os.Args[3])
	pruefe(err)
	defer f.Close()
	z := zip.NewWriter(f)
	jetzt := time.Now()
	datei := func(name string, modus os.FileMode, daten []byte) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: jetzt}
		h.SetMode(modus)
		w, err := z.CreateHeader(h)
		pruefe(err)
		_, err = w.Write(daten)
		pruefe(err)
	}
	ordner := func(name string) {
		h := &zip.FileHeader{Name: name + "/", Modified: jetzt}
		h.SetMode(os.ModeDir | 0o755)
		_, err := z.CreateHeader(h)
		pruefe(err)
	}
	ordner("Dicite.app")
	ordner("Dicite.app/Contents")
	ordner("Dicite.app/Contents/MacOS")
	ordner("Dicite.app/Contents/Resources")
	datei("Dicite.app/Contents/Info.plist", 0o644, []byte(fmt.Sprintf(infoPlist, version, version)))
	datei("Dicite.app/Contents/PkgInfo", 0o644, []byte("APPL????"))
	datei("Dicite.app/Contents/MacOS/dicite", 0o755, programm)
	datei("Dicite.app/Contents/Resources/dicite.icns", 0o644, icns)
	pruefe(z.Close())
}

// LSUIElement: Dicite! hat kein eigenes Fenster (alles läuft im Browser),
// darum kein Symbol im Dock. Beenden über die Startseite.
const infoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>Dicite!</string>
	<key>CFBundleDisplayName</key><string>Dicite!</string>
	<key>CFBundleIdentifier</key><string>io.github.max-schall.dicite</string>
	<key>CFBundleExecutable</key><string>dicite</string>
	<key>CFBundleIconFile</key><string>dicite</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>%s</string>
	<key>CFBundleVersion</key><string>%s</string>
	<key>LSMinimumSystemVersion</key><string>12.0</string>
	<key>LSUIElement</key><true/>
	<key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
`

// icns: „icns“ + Gesamtlänge, dann je Eintrag Typ + Länge + PNG-Daten.
func baueIcns(dir string) []byte {
	eintraege := []struct {
		typ   string
		datei string
	}{
		{"icp4", "icon-16.png"}, {"icp5", "icon-32.png"}, {"ic11", "icon-32.png"},
		{"ic12", "icon-64.png"}, {"ic07", "icon-128.png"}, {"ic08", "icon-256.png"},
		{"ic13", "icon-256.png"}, {"ic09", "icon-512.png"}, {"ic14", "icon-512.png"},
		{"ic10", "icon-1024.png"},
	}
	var rumpf bytes.Buffer
	for _, e := range eintraege {
		b, err := os.ReadFile(filepath.Join(dir, e.datei))
		pruefe(err)
		rumpf.WriteString(e.typ)
		binary.Write(&rumpf, binary.BigEndian, uint32(8+len(b)))
		rumpf.Write(b)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	binary.Write(&out, binary.BigEndian, uint32(8+rumpf.Len()))
	out.Write(rumpf.Bytes())
	return out.Bytes()
}

func pruefe(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}
