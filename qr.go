package main

import (
	"errors"
	"strings"
)

// A QR code encoder for short URLs: byte mode, error correction level L,
// versions 1 to 9 (up to 230 bytes). Nothing longer is ever needed here.

// qrCode is a square of modules. Modules are indexed [row][column].
type qrCode struct {
	size     int
	dark     [][]bool
	reserved [][]bool // function patterns, which carry no data and are never masked
}

type qrVersion struct {
	data   int   // data codewords in total
	ec     int   // error correction codewords per block
	blocks int   // at level L, every block of versions 1 to 9 has the same length
	align  []int // centres of the alignment patterns
}

var qrVersions = []qrVersion{
	1: {19, 7, 1, nil},
	2: {34, 10, 1, []int{6, 18}},
	3: {55, 15, 1, []int{6, 22}},
	4: {80, 20, 1, []int{6, 26}},
	5: {108, 26, 1, []int{6, 30}},
	6: {136, 18, 2, []int{6, 34}},
	7: {156, 20, 2, []int{6, 22, 38}},
	8: {194, 24, 2, []int{6, 24, 42}},
	9: {232, 30, 2, []int{6, 26, 46}},
}

var errQRTooLong = errors.New("text is too long for a QR code")

func encodeQR(text string) (*qrCode, error) {
	for v := 1; v < len(qrVersions); v++ {
		// The mode and the length take 12 bits, so 2 bytes with the terminator.
		if len(text)+2 > qrVersions[v].data {
			continue
		}
		q := newQRFrame(v)
		q.placeData(qrCodewords(text, qrVersions[v]))
		q.applyBestMask()
		return q, nil
	}
	return nil, errQRTooLong
}

// qrCodewords packs the text into data codewords, adds error correction to
// each block, and interleaves the blocks.
func qrCodewords(text string, v qrVersion) []byte {
	// 4 bits of mode (0100 = bytes), 8 bits of length, the text, 4 zero bits.
	data := make([]byte, 0, v.data)
	data = append(data, 0x40|byte(len(text)>>4))
	carry := byte(len(text)) << 4
	for i := 0; i < len(text); i++ {
		data = append(data, carry|text[i]>>4)
		carry = text[i] << 4
	}
	data = append(data, carry)
	for pad := byte(0xEC); len(data) < v.data; pad ^= 0xEC ^ 0x11 {
		data = append(data, pad)
	}

	n := v.data / v.blocks
	var out []byte
	for i := 0; i < n; i++ {
		for b := 0; b < v.blocks; b++ {
			out = append(out, data[b*n+i])
		}
	}
	ec := make([][]byte, v.blocks)
	for b := range ec {
		ec[b] = reedSolomon(data[b*n:(b+1)*n], v.ec)
	}
	for i := 0; i < v.ec; i++ {
		for b := range ec {
			out = append(out, ec[b][i])
		}
	}
	return out
}

// gfMul multiplies in GF(256) modulo x^8 + x^4 + x^3 + x^2 + 1.
func gfMul(a, b byte) byte {
	var p byte
	for ; b > 0; b >>= 1 {
		if b&1 != 0 {
			p ^= a
		}
		high := a&0x80 != 0
		a <<= 1
		if high {
			a ^= 0x1D
		}
	}
	return p
}

// reedSolomon returns the n error correction codewords for data.
func reedSolomon(data []byte, n int) []byte {
	// The generator is (x - 1)(x - 2)(x - 4)... with its leading 1 left out.
	gen := make([]byte, n)
	gen[n-1] = 1
	root := byte(1)
	for i := 0; i < n; i++ {
		for j := range gen {
			gen[j] = gfMul(gen[j], root)
			if j+1 < n {
				gen[j] ^= gen[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	rem := make([]byte, n)
	for _, d := range data {
		f := d ^ rem[0]
		copy(rem, rem[1:])
		rem[n-1] = 0
		for j := range rem {
			rem[j] ^= gfMul(gen[j], f)
		}
	}
	return rem
}

// newQRFrame draws everything that does not depend on the data.
func newQRFrame(version int) *qrCode {
	size := 17 + 4*version
	q := &qrCode{size: size, dark: make([][]bool, size), reserved: make([][]bool, size)}
	for i := range q.dark {
		q.dark[i] = make([]bool, size)
		q.reserved[i] = make([]bool, size)
	}

	for i := 0; i < size; i++ { // timing patterns
		q.set(6, i, i%2 == 0)
		q.set(i, 6, i%2 == 0)
	}
	q.drawRings(3, 3, 4)
	q.drawRings(3, size-4, 4)
	q.drawRings(size-4, 3, 4)

	align := qrVersions[version].align
	last := len(align) - 1
	for i, r := range align {
		for j, c := range align {
			if i == 0 && j == 0 || i == 0 && j == last || i == last && j == 0 {
				continue // a finder pattern is there
			}
			q.drawRings(r, c, 2)
		}
	}

	q.drawFormat(0) // reserves the space, the real mask comes later
	if version >= 7 {
		rem := version
		for i := 0; i < 12; i++ {
			rem = rem<<1 ^ (rem>>11)*0x1F25
		}
		bits := version<<12 | rem
		for i := 0; i < 18; i++ {
			a, b := size-11+i%3, i/3
			q.set(a, b, bits>>i&1 != 0)
			q.set(b, a, bits>>i&1 != 0)
		}
	}
	return q
}

func (q *qrCode) set(r, c int, dark bool) {
	q.dark[r][c] = dark
	q.reserved[r][c] = true
}

// drawRings draws the concentric squares of a finder pattern (radius 4,
// counting its light border) or an alignment pattern (radius 2).
func (q *qrCode) drawRings(row, col, radius int) {
	for dr := -radius; dr <= radius; dr++ {
		for dc := -radius; dc <= radius; dc++ {
			r, c := row+dr, col+dc
			if r < 0 || r >= q.size || c < 0 || c >= q.size {
				continue
			}
			d := max(abs(dr), abs(dc))
			if radius == 2 {
				q.set(r, c, d != 1)
			} else {
				q.set(r, c, d != 2 && d != 4)
			}
		}
	}
}

// drawFormat writes both copies of the format bits: level L and the mask.
func (q *qrCode) drawFormat(mask int) {
	data := 1<<3 | mask // 01 is level L
	rem := data
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return bits>>i&1 != 0 }

	for i := 0; i <= 5; i++ {
		q.set(i, 8, bit(i))
	}
	q.set(7, 8, bit(6))
	q.set(8, 8, bit(7))
	q.set(8, 7, bit(8))
	for i := 9; i < 15; i++ {
		q.set(8, 14-i, bit(i))
	}

	for i := 0; i < 8; i++ {
		q.set(8, q.size-1-i, bit(i))
	}
	for i := 8; i < 15; i++ {
		q.set(q.size-15+i, 8, bit(i))
	}
	q.set(q.size-8, 8, true) // always dark
}

// dataCells calls f for every data module, in the order the bits are placed:
// two columns at a time from the right, going up and down in turns.
func (q *qrCode) dataCells(f func(r, c int)) {
	up := true
	for right := q.size - 1; right > 0; right -= 2 {
		if right == 6 { // skip the vertical timing pattern
			right = 5
		}
		for i := 0; i < q.size; i++ {
			r := i
			if up {
				r = q.size - 1 - i
			}
			for c := right; c > right-2; c-- {
				if !q.reserved[r][c] {
					f(r, c)
				}
			}
		}
		up = !up
	}
}

func (q *qrCode) placeData(codewords []byte) {
	i := 0
	q.dataCells(func(r, c int) {
		if i < len(codewords)*8 { // a few leftover modules stay light
			q.dark[r][c] = codewords[i/8]>>(7-i%8)&1 != 0
		}
		i++
	})
}

// applyMask flips data modules by one of the 8 standard patterns. Applying
// the same mask twice undoes it.
func (q *qrCode) applyMask(mask int) {
	q.dataCells(func(r, c int) {
		var flip bool
		switch mask {
		case 0:
			flip = (r+c)%2 == 0
		case 1:
			flip = r%2 == 0
		case 2:
			flip = c%3 == 0
		case 3:
			flip = (r+c)%3 == 0
		case 4:
			flip = (r/2+c/3)%2 == 0
		case 5:
			flip = r*c%2+r*c%3 == 0
		case 6:
			flip = (r*c%2+r*c%3)%2 == 0
		case 7:
			flip = ((r+c)%2+r*c%3)%2 == 0
		}
		if flip {
			q.dark[r][c] = !q.dark[r][c]
		}
	})
}

func (q *qrCode) applyBestMask() {
	best, bestPenalty := 0, -1
	for mask := 0; mask < 8; mask++ {
		q.applyMask(mask)
		q.drawFormat(mask)
		if p := q.penalty(); bestPenalty < 0 || p < bestPenalty {
			best, bestPenalty = mask, p
		}
		q.applyMask(mask)
	}
	q.applyMask(best)
	q.drawFormat(best)
}

// penalty scores how hard the code is to scan. Lower is better.
func (q *qrCode) penalty() int {
	total, darkCount := 0, 0
	line := make([]byte, q.size)
	scoreLine := func() {
		run := 1
		for i := 1; i <= len(line); i++ {
			if i < len(line) && line[i] == line[i-1] {
				run++
				continue
			}
			if run >= 5 {
				total += run - 2
			}
			run = 1
		}
		// Anything that looks like a finder pattern confuses scanners.
		s := string(line)
		for i := 0; i+11 <= len(s); i++ {
			if s[i:i+11] == "10111010000" || s[i:i+11] == "00001011101" {
				total += 40
			}
		}
	}
	for a := 0; a < q.size; a++ {
		for b := 0; b < q.size; b++ {
			line[b] = '0'
			if q.dark[a][b] {
				line[b] = '1'
				darkCount++
			}
		}
		scoreLine()
		for b := 0; b < q.size; b++ {
			line[b] = '0'
			if q.dark[b][a] {
				line[b] = '1'
			}
		}
		scoreLine()
	}
	for r := 1; r < q.size; r++ {
		for c := 1; c < q.size; c++ {
			d := q.dark[r][c]
			if d == q.dark[r-1][c] && d == q.dark[r][c-1] && d == q.dark[r-1][c-1] {
				total += 3
			}
		}
	}
	percent := darkCount * 100 / (q.size * q.size)
	return total + abs(percent-50)/5*10
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// render draws the code with half blocks, two modules per character, inside
// the light border that scanners need. With colour it is always black on
// white. Without, the light modules are drawn, which suits dark terminals.
func (q *qrCode) render(colour bool) string {
	const border = 2
	light := func(r, c int) bool {
		return r < 0 || r >= q.size || c < 0 || c >= q.size || !q.dark[r][c]
	}
	var sb strings.Builder
	for r := -border; r < q.size+border; r += 2 {
		sb.WriteString("  ")
		if colour {
			sb.WriteString("\x1b[38;5;231;48;5;16m")
		}
		for c := -border; c < q.size+border; c++ {
			top := light(r, c)
			// The size is odd, so the last row has no lower half.
			bottom := r+1 < q.size+border && light(r+1, c)
			switch {
			case top && bottom:
				sb.WriteRune('█')
			case top:
				sb.WriteRune('▀')
			case bottom:
				sb.WriteRune('▄')
			default:
				sb.WriteByte(' ')
			}
		}
		if colour {
			sb.WriteString("\x1b[0m")
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}
