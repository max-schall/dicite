// macuniversal fügt zwei macOS-Programme (Intel und Apple-Chip) zu einer
// „Universal“-Datei zusammen, die auf beiden Mac-Arten läuft.
//
//	go run ./tools/macuniversal ausgabe intel-datei arm-datei
package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"os"
)

const ausrichtung = 14 // 2^14 = 16 KiB, wie bei Apples lipo für arm64

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stderr, "Aufruf: macuniversal ausgabe eingabe1 eingabe2 …")
		os.Exit(2)
	}
	type teil struct {
		cpu, sub uint32
		daten    []byte
		offset   uint32
	}
	var teile []teil
	for _, p := range os.Args[2:] {
		b, err := os.ReadFile(p)
		pruefe(err)
		f, err := macho.NewFile(bytes.NewReader(b))
		pruefe(err)
		teile = append(teile, teil{cpu: uint32(f.Cpu), sub: f.SubCpu, daten: b})
		f.Close()
	}
	// Kopf: 8 Bytes + 20 Bytes je Architektur, dann ausgerichtete Programmteile
	pos := uint32(8 + 20*len(teile))
	for i := range teile {
		pos = (pos + (1<<ausrichtung - 1)) &^ (1<<ausrichtung - 1)
		teile[i].offset = pos
		pos += uint32(len(teile[i].daten))
	}
	out := make([]byte, pos)
	binary.BigEndian.PutUint32(out[0:], macho.MagicFat)
	binary.BigEndian.PutUint32(out[4:], uint32(len(teile)))
	for i, t := range teile {
		k := out[8+20*i:]
		binary.BigEndian.PutUint32(k[0:], t.cpu)
		binary.BigEndian.PutUint32(k[4:], t.sub)
		binary.BigEndian.PutUint32(k[8:], t.offset)
		binary.BigEndian.PutUint32(k[12:], uint32(len(t.daten)))
		binary.BigEndian.PutUint32(k[16:], ausrichtung)
		copy(out[t.offset:], t.daten)
	}
	pruefe(os.WriteFile(os.Args[1], out, 0o755))
}

func pruefe(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}
