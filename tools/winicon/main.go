// winicon erzeugt eine COFF-Objektdatei (.syso) mit dem Programmsymbol für Windows.
// Go bindet .syso-Dateien im Paketordner beim Bauen automatisch ein.
//
//	go run ./tools/winicon <amd64|arm64> ausgabe.syso icon-16.png icon-32.png …
//
// Aufbau nach der PE/COFF-Spezifikation: ein Abschnitt „.rsrc“ mit dem
// Ressourcenbaum (RT_ICON je Größe, eine RT_GROUP_ICON), dazu Relokationen,
// weil die Datenzeiger im Ressourcenbaum relative virtuelle Adressen sind.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"os"
	"sort"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	sprache     = 0x0409
)

type bild struct {
	daten  []byte
	breite int
	hoehe  int
}

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stderr, "Aufruf: winicon <amd64|arm64> ausgabe.syso bild.png …")
		os.Exit(2)
	}
	var maschine uint16
	var relTyp uint16
	switch os.Args[1] {
	case "amd64":
		maschine, relTyp = 0x8664, 0x0003 // IMAGE_REL_AMD64_ADDR32NB
	case "arm64":
		maschine, relTyp = 0xAA64, 0x0002 // IMAGE_REL_ARM64_ADDR32NB
	default:
		pruefe(fmt.Errorf("unbekannte Architektur %q", os.Args[1]))
	}

	var bilder []bild
	for _, p := range os.Args[3:] {
		b, err := os.ReadFile(p)
		pruefe(err)
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		pruefe(err)
		if cfg.Width > 256 || cfg.Height > 256 {
			pruefe(fmt.Errorf("%s: höchstens 256 × 256 Pixel", p))
		}
		bilder = append(bilder, bild{b, cfg.Width, cfg.Height})
	}
	sort.Slice(bilder, func(i, j int) bool { return bilder[i].breite < bilder[j].breite })

	// Gruppen-Eintrag (GRPICONDIR)
	var gruppe bytes.Buffer
	w16 := func(b *bytes.Buffer, v uint16) { binary.Write(b, binary.LittleEndian, v) }
	w32 := func(b *bytes.Buffer, v uint32) { binary.Write(b, binary.LittleEndian, v) }
	w16(&gruppe, 0)
	w16(&gruppe, 1)
	w16(&gruppe, uint16(len(bilder)))
	for i, b := range bilder {
		gruppe.WriteByte(byte(b.breite % 256)) // 0 bedeutet 256
		gruppe.WriteByte(byte(b.hoehe % 256))
		gruppe.WriteByte(0)
		gruppe.WriteByte(0)
		w16(&gruppe, 1)
		w16(&gruppe, 32)
		w32(&gruppe, uint32(len(b.daten)))
		w16(&gruppe, uint16(i+1))
	}

	// Blätter: (Typ, ID, Daten)
	type blatt struct {
		typ, id uint32
		daten   []byte
	}
	var blaetter []blatt
	for i, b := range bilder {
		blaetter = append(blaetter, blatt{rtIcon, uint32(i + 1), b.daten})
	}
	blaetter = append(blaetter, blatt{rtGroupIcon, 1, gruppe.Bytes()})

	// Ressourcenbaum: Wurzel → Typen → IDs → Sprache → Datenzeiger
	typen := []uint32{rtIcon, rtGroupIcon}
	idsJeTyp := map[uint32][]int{} // Typ → Indizes in blaetter
	for i, b := range blaetter {
		idsJeTyp[b.typ] = append(idsJeTyp[b.typ], i)
	}
	verz := func(n int) int { return 16 + 8*n }

	// Größen berechnen
	pos := verz(len(typen))
	typVerz := map[uint32]int{}
	for _, t := range typen {
		typVerz[t] = pos
		pos += verz(len(idsJeTyp[t]))
	}
	sprachVerz := make([]int, len(blaetter))
	for i := range blaetter {
		sprachVerz[i] = pos
		pos += verz(1)
	}
	eintrag := make([]int, len(blaetter))
	for i := range blaetter {
		eintrag[i] = pos
		pos += 16
	}
	datenPos := make([]int, len(blaetter))
	for i, b := range blaetter {
		pos = (pos + 7) &^ 7
		datenPos[i] = pos
		pos += len(b.daten)
	}
	rsrc := make([]byte, (pos+7)&^7)
	le := binary.LittleEndian
	kopf := func(at, n int) {
		le.PutUint16(rsrc[at+14:], uint16(n)) // NumberOfIdEntries
	}
	unter := uint32(0x80000000)

	kopf(0, len(typen))
	for k, t := range typen {
		e := 16 + 8*k
		le.PutUint32(rsrc[e:], t)
		le.PutUint32(rsrc[e+4:], unter|uint32(typVerz[t]))
		kopf(typVerz[t], len(idsJeTyp[t]))
		for j, i := range idsJeTyp[t] {
			e2 := typVerz[t] + 16 + 8*j
			le.PutUint32(rsrc[e2:], blaetter[i].id)
			le.PutUint32(rsrc[e2+4:], unter|uint32(sprachVerz[i]))
		}
	}
	var relokationen []uint32
	for i, b := range blaetter {
		kopf(sprachVerz[i], 1)
		le.PutUint32(rsrc[sprachVerz[i]+16:], sprache)
		le.PutUint32(rsrc[sprachVerz[i]+20:], uint32(eintrag[i]))
		// IMAGE_RESOURCE_DATA_ENTRY: RVA (per Relokation), Größe, Codepage, reserviert
		le.PutUint32(rsrc[eintrag[i]:], uint32(datenPos[i]))
		le.PutUint32(rsrc[eintrag[i]+4:], uint32(len(b.daten)))
		relokationen = append(relokationen, uint32(eintrag[i]))
		copy(rsrc[datenPos[i]:], b.daten)
	}

	// COFF-Datei: Kopf, Abschnittskopf, Rohdaten, Relokationen, Symboltabelle, Stringtabelle
	const kopfGroesse, abschnittGroesse = 20, 40
	rohPos := kopfGroesse + abschnittGroesse
	relPos := rohPos + len(rsrc)
	symPos := relPos + 10*len(relokationen)

	var out bytes.Buffer
	w16(&out, maschine)
	w16(&out, 1) // ein Abschnitt
	w32(&out, 0) // Zeitstempel
	w32(&out, uint32(symPos))
	w32(&out, 1) // ein Symbol
	w16(&out, 0) // kein optionaler Kopf
	w16(&out, 0) // Merkmale

	out.WriteString(".rsrc\x00\x00\x00")
	w32(&out, 0) // VirtualSize
	w32(&out, 0) // VirtualAddress
	w32(&out, uint32(len(rsrc)))
	w32(&out, uint32(rohPos))
	w32(&out, uint32(relPos))
	w32(&out, 0)
	w16(&out, uint16(len(relokationen)))
	w16(&out, 0)
	w32(&out, 0x40000040) // initialisierte Daten, lesbar

	out.Write(rsrc)
	for _, r := range relokationen {
		w32(&out, r)
		w32(&out, 0) // Symbol 0 = Abschnitt .rsrc
		w16(&out, relTyp)
	}
	out.WriteString(".rsrc\x00\x00\x00")
	w32(&out, 0)     // Wert
	w16(&out, 1)     // Abschnitt 1
	w16(&out, 0)     // Typ
	out.WriteByte(3) // IMAGE_SYM_CLASS_STATIC
	out.WriteByte(0)
	w32(&out, 4) // leere Stringtabelle

	pruefe(os.WriteFile(os.Args[2], out.Bytes(), 0o644))
}

func pruefe(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}
