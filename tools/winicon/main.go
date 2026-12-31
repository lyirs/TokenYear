// Command winicon creates the Windows icon and version resource with the Go
// standard library. From the repository root, run go run ./tools/winicon.
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"unicode/utf16"
)

const major, minor, patch = 0, 2, 0

// Sample the 36-unit favicon from index.html at each Windows icon size.
// The midpoint of each subpixel determines coverage along slanted edges.
func icon(size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const samples = 12
	step := 36.0 / float64(size*samples)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var opaque, mint int
			for v := 0; v < samples; v++ {
				j := (float64(y*samples+v) + .5) * step
				for u := 0; u < samples; u++ {
					i := (float64(x*samples+u) + .5) * step
					dx, dy := max(0, math.Abs(i-18)-10), max(0, math.Abs(j-18)-10)
					if dx*dx+dy*dy > 8*8 {
						continue
					}
					opaque++
					head := i + (j-8)/2
					leg := i + (j-16)*6/13
					if (j >= 8 && j < 14 && head >= 6 && head < 32) ||
						(j >= 16 && j < 29 && ((leg >= 13 && leg < 20) || (leg >= 23 && leg < 29))) {
						mint++
					}
				}
			}
			if opaque == 0 {
				continue
			}
			mix := func(bg, fg int) byte {
				return byte((bg*(opaque-mint) + fg*mint + opaque/2) / opaque)
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: mix(0x10, 0x77), G: mix(0x13, 0xe8), B: mix(0x14, 0xba),
				A: byte((255*opaque + samples*samples/2) / (samples * samples)),
			})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

type buffer struct{ bytes.Buffer }

var le = binary.LittleEndian

func (b *buffer) put(value any) {
	if err := binary.Write(b, le, value); err != nil {
		panic(err)
	}
}

func (b *buffer) align() {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

func wide(s string) []uint16 {
	return utf16.Encode([]rune(s + "\x00"))
}

// VS_VERSION_INFO nodes store binary lengths in bytes and string lengths in
// UTF-16 code units. Each value and each child starts at a DWORD boundary.
func node(key string, value any, children ...[]byte) []byte {
	var b buffer
	kind, length := uint16(1), 0
	switch v := value.(type) {
	case string:
		value = wide(v)
		length = binary.Size(value) / 2
	case []uint32:
		kind, length = 0, binary.Size(value)
	}
	b.put([]uint16{0, uint16(length), kind})
	b.put(wide(key))
	b.align()
	if value != nil {
		b.put(value)
	}
	for _, child := range children {
		b.align()
		b.Write(child)
	}
	le.PutUint16(b.Bytes(), uint16(b.Len()))
	return b.Bytes()
}

func version() []byte {
	name := fmt.Sprintf("%d.%d.%d", major, minor, patch)
	const hi, lo = major<<16 | minor, patch << 16
	fixed := []uint32{0xfeef04bd, 0x10000, hi, lo, hi, lo, 0x3f, 0, 0x40004, 1, 0, 0, 0}
	strings := node("040904B0", nil,
		node("FileDescription", "TokenYear - Annual Token Usage"),
		node("FileVersion", name),
		node("InternalName", "TokenYear"),
		node("OriginalFilename", "TokenYear.exe"),
		node("ProductName", "TokenYear"),
		node("ProductVersion", name))
	return node("VS_VERSION_INFO", fixed, node("StringFileInfo", nil, strings),
		node("VarFileInfo", nil, node("Translation", []uint32{0x04b00409})))
}

func resources() ([]byte, []pe.Reloc) {
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}
	var icons [][]byte
	var group buffer
	group.put([]uint16{0, 1, uint16(len(sizes))})
	for i, size := range sizes {
		data := icon(size)
		icons = append(icons, data)
		group.Write([]byte{byte(size), byte(size), 0, 0})
		group.put([]uint16{1, 32})
		group.put(uint32(len(data)))
		group.put(uint16(i + 1))
	}
	// Build an ID-only resource tree: type -> resource ID -> language -> data.
	var section buffer
	var relocs []pe.Reloc
	directory := func(n int) int {
		start := section.Len()
		section.put([8]uint16{7: uint16(n)})
		section.Write(make([]byte, 8*n))
		return start
	}
	link := func(dir, index, id int, child bool) {
		entry := section.Bytes()[dir+16+index*8:]
		off := uint32(section.Len())
		if child {
			off |= 1 << 31
		}
		le.PutUint32(entry, uint32(id))
		le.PutUint32(entry[4:], off)
	}
	root := directory(3)
	add := func(index, kind int, data [][]byte) {
		link(root, index, kind, true)
		entries := directory(len(data))
		for i, blob := range data {
			link(entries, i, i+1, true)
			language := directory(1)
			link(language, 0, 0x0409, false)
			off := uint32(section.Len())
			relocs = append(relocs, pe.Reloc{VirtualAddress: off, Type: 3}) // IMAGE_REL_AMD64_ADDR32NB
			section.put([4]uint32{off + 16, uint32(len(blob))})
			section.Write(blob)
			section.align()
		}
	}
	add(0, 3, icons)                    // RT_ICON
	add(1, 14, [][]byte{group.Bytes()}) // RT_GROUP_ICON
	add(2, 16, [][]byte{version()})     // RT_VERSION
	return section.Bytes(), relocs
}

func main() {
	data, relocs := resources()
	const offset = 20 + 40 // COFF file header and one section header
	var out buffer
	var name [8]byte
	copy(name[:], ".rsrc")
	relocOffset := uint32(offset + len(data))
	out.put(pe.FileHeader{
		Machine: pe.IMAGE_FILE_MACHINE_AMD64, NumberOfSections: 1,
		PointerToSymbolTable: relocOffset + uint32(binary.Size(relocs)), NumberOfSymbols: 1,
	})
	out.put(pe.SectionHeader32{
		Name: name, SizeOfRawData: uint32(len(data)), PointerToRawData: offset,
		PointerToRelocations: relocOffset, NumberOfRelocations: uint16(len(relocs)),
		Characteristics: 0x40300040, // 4-byte aligned, initialized, read-only
	})
	out.Write(data)
	out.put(relocs)
	out.put(pe.COFFSymbol{Name: name, SectionNumber: 1, StorageClass: 3})
	out.put(uint32(4)) // Empty COFF string table, including the length field.
	if err := os.WriteFile("tokenyear_windows_amd64.syso", out.Bytes(), 0644); err != nil {
		panic(err)
	}
}
