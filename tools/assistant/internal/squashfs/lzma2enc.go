package squashfs

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math/bits"
)

// A purpose-built LZMA2 encoder for the squashfs writer. The pure-Go encoder of github.com/ulikunitz/xz
// (greedy parsing, no rep matches in the search, a 4-byte hash only) makes blocks 10% to 20% bigger than
// liblzma's, which overflowed the 4.5 MiB APP partition of the 2K camera with the very same inputs that
// mksquashfs fits in 4.4 MiB. This encoder follows the design of the LZMA SDK (hash-chain match finder, a
// price-driven optimal parse over a window, rep matches and "short reps" in the search, matched literals) and
// lands within 2% to 4% of `xz -9e`. It is deterministic: no map iteration, no floating point, no
// concurrency, so the same input gives the same bytes on every platform.
//
// The output is what the decoder of the camera kernel and of xz.go accept: one xz stream with one block, an
// LZMA2 filter, a CRC32 check, lc=3 lp=0 pb=2, a dictionary property of at least the data size, and LZMA2
// chunks of at most 64 KiB of compressed data (the first resets everything, the next ones keep the state).

const (
	lzNumStates     = 12
	lzProbBits      = 11
	lzProbInit      = 1 << (lzProbBits - 1)
	lzMoveBits      = 5
	lzTopValue      = 1 << 24
	lzMinMatch      = 2
	lzMaxMatch      = 273
	lzLC            = 3
	lzPB            = 2
	lzPosStates     = 1 << lzPB
	lzEndPosModel   = 14
	lzNumFullDist   = 1 << (lzEndPosModel >> 1)
	lzAlignBits     = 4
	lzNiceLen       = 128
	lzChainDepth    = 160
	lzSegment       = 2048
	lzChunkMax      = 1 << 16 // compressed bytes of one LZMA2 chunk
	lzChunkMargin   = 160     // bytes a single op may add past the check, plus the range coder flush
	lzHashBits      = 16
	lzPriceShift    = 4
	lzInfinity      = 1 << 30
	lzLenLowSymbols = 8
	lzLenMidSymbols = 8
)

type prob = uint16

// price table: cost in 1/16 bit of coding a symbol of probability (index*16+8)/2048.
var lzPrices [1 << (lzProbBits - 4)]uint32

func init() {
	for i := range lzPrices {
		w := uint32(i)<<4 + 8
		count := uint32(0)
		for j := 0; j < lzPriceShift; j++ {
			w *= w
			count <<= 1
			for w >= 1<<16 {
				w >>= 1
				count++
			}
		}
		lzPrices[i] = uint32(lzProbBits<<lzPriceShift) - 15 - count
	}
}

func priceBit(p prob, bit uint32) uint32 {
	if bit == 0 {
		return lzPrices[p>>4]
	}
	return lzPrices[(uint32(p)^(1<<lzProbBits-1))>>4]
}

func priceTree(probs []prob, nbits int, sym uint32) uint32 {
	var s uint32
	m := uint32(1)
	for i := nbits - 1; i >= 0; i-- {
		b := (sym >> uint(i)) & 1
		s += priceBit(probs[m], b)
		m = m<<1 | b
	}
	return s
}

// off is 1 when probs starts one entry after the index 1 of the tree (the SDK's posSpecial layout).
func priceTreeRev(probs []prob, nbits int, sym uint32, off uint32) uint32 {
	var s uint32
	m := uint32(1)
	for i := 0; i < nbits; i++ {
		b := sym & 1
		sym >>= 1
		s += priceBit(probs[m-off], b)
		m = m<<1 | b
	}
	return s
}

// rangeEnc is the LZMA range encoder.
type rangeEnc struct {
	low       uint64
	rng       uint32
	cache     byte
	cacheSize int
	out       []byte
}

func (r *rangeEnc) reset() {
	r.low, r.rng, r.cache, r.cacheSize = 0, 0xFFFFFFFF, 0, 1
	r.out = r.out[:0]
}

func (r *rangeEnc) shiftLow() {
	if uint32(r.low) < 0xFF000000 || r.low>>32 != 0 {
		carry := byte(r.low >> 32)
		t := r.cache
		for {
			r.out = append(r.out, t+carry)
			t = 0xFF
			r.cacheSize--
			if r.cacheSize == 0 {
				break
			}
		}
		r.cache = byte(r.low >> 24)
	}
	r.cacheSize++
	r.low = (r.low & 0x00FFFFFF) << 8
}

func (r *rangeEnc) bit(p *prob, b uint32) {
	bound := (r.rng >> lzProbBits) * uint32(*p)
	if b == 0 {
		r.rng = bound
		*p += (1<<lzProbBits - *p) >> lzMoveBits
	} else {
		r.low += uint64(bound)
		r.rng -= bound
		*p -= *p >> lzMoveBits
	}
	for r.rng < lzTopValue {
		r.rng <<= 8
		r.shiftLow()
	}
}

func (r *rangeEnc) direct(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		r.rng >>= 1
		if (v>>uint(i))&1 != 0 {
			r.low += uint64(r.rng)
		}
		for r.rng < lzTopValue {
			r.rng <<= 8
			r.shiftLow()
		}
	}
}

func (r *rangeEnc) flush() {
	for i := 0; i < 5; i++ {
		r.shiftLow()
	}
}

// size is an upper bound of the bytes the chunk would have once flushed.
func (r *rangeEnc) size() int { return len(r.out) + r.cacheSize + 5 }

func (r *rangeEnc) tree(probs []prob, nbits int, sym uint32) {
	m := uint32(1)
	for i := nbits - 1; i >= 0; i-- {
		b := (sym >> uint(i)) & 1
		r.bit(&probs[m], b)
		m = m<<1 | b
	}
}

func (r *rangeEnc) treeRev(probs []prob, nbits int, sym uint32, off uint32) {
	m := uint32(1)
	for i := 0; i < nbits; i++ {
		b := sym & 1
		sym >>= 1
		r.bit(&probs[m-off], b)
		m = m<<1 | b
	}
}

type lenCoder struct {
	choice, choice2 prob
	low             [lzPosStates][1 << 3]prob
	mid             [lzPosStates][1 << 3]prob
	high            [1 << 8]prob
}

func (l *lenCoder) init() {
	l.choice, l.choice2 = lzProbInit, lzProbInit
	for i := range l.low {
		for j := range l.low[i] {
			l.low[i][j], l.mid[i][j] = lzProbInit, lzProbInit
		}
	}
	for i := range l.high {
		l.high[i] = lzProbInit
	}
}

func (l *lenCoder) encode(r *rangeEnc, n uint32, ps uint32) {
	switch {
	case n < lzLenLowSymbols:
		r.bit(&l.choice, 0)
		r.tree(l.low[ps][:], 3, n)
	case n < lzLenLowSymbols+lzLenMidSymbols:
		r.bit(&l.choice, 1)
		r.bit(&l.choice2, 0)
		r.tree(l.mid[ps][:], 3, n-lzLenLowSymbols)
	default:
		r.bit(&l.choice, 1)
		r.bit(&l.choice2, 1)
		r.tree(l.high[:], 8, n-lzLenLowSymbols-lzLenMidSymbols)
	}
}

func (l *lenCoder) price(n uint32, ps uint32) uint32 {
	switch {
	case n < lzLenLowSymbols:
		return priceBit(l.choice, 0) + priceTree(l.low[ps][:], 3, n)
	case n < lzLenLowSymbols+lzLenMidSymbols:
		return priceBit(l.choice, 1) + priceBit(l.choice2, 0) + priceTree(l.mid[ps][:], 3, n-lzLenLowSymbols)
	}
	return priceBit(l.choice, 1) + priceBit(l.choice2, 1) + priceTree(l.high[:], 8, n-lzLenLowSymbols-lzLenMidSymbols)
}

// lzModel is the adaptive state shared by the parser (prices) and the encoder (coding).
type lzModel struct {
	isMatch    [lzNumStates << lzPB]prob
	isRep      [lzNumStates]prob
	isRepG0    [lzNumStates]prob
	isRepG1    [lzNumStates]prob
	isRepG2    [lzNumStates]prob
	isRep0Long [lzNumStates << lzPB]prob
	lit        []prob
	posSlot    [4][1 << 6]prob
	posSpecial [lzNumFullDist - lzEndPosModel + 1]prob
	align      [1 << lzAlignBits]prob
	lenc, repc lenCoder
}

func newModel() *lzModel {
	m := &lzModel{lit: make([]prob, 0x300<<lzLC)}
	m.reset()
	return m
}

func (m *lzModel) reset() {
	fill := func(p []prob) {
		for i := range p {
			p[i] = lzProbInit
		}
	}
	fill(m.isMatch[:])
	fill(m.isRep[:])
	fill(m.isRepG0[:])
	fill(m.isRepG1[:])
	fill(m.isRepG2[:])
	fill(m.isRep0Long[:])
	fill(m.lit)
	for i := range m.posSlot {
		fill(m.posSlot[i][:])
	}
	fill(m.posSpecial[:])
	fill(m.align[:])
	m.lenc.init()
	m.repc.init()
}

func stateLit(s int) int {
	switch {
	case s < 4:
		return 0
	case s < 10:
		return s - 3
	}
	return s - 6
}
func stateMatch(s int) int {
	if s < 7 {
		return 7
	}
	return 10
}
func stateRep(s int) int {
	if s < 7 {
		return 8
	}
	return 11
}
func stateShortRep(s int) int {
	if s < 7 {
		return 9
	}
	return 11
}

func posSlotOf(dist uint32) uint32 {
	if dist < 4 {
		return dist
	}
	n := uint32(bits.Len32(dist)) - 1
	return n<<1 | (dist>>(n-1))&1
}

func lenState(n uint32) uint32 { // n is the length minus 2
	if n > 3 {
		return 3
	}
	return n
}

func (m *lzModel) litBase(src []byte, pos int) []prob {
	var prev byte
	if pos > 0 {
		prev = src[pos-1]
	}
	return m.lit[0x300*int(prev>>(8-lzLC)):]
}

func (m *lzModel) litPrice(src []byte, pos, state int, rep0 uint32) uint32 {
	probs := m.litBase(src, pos)
	sym := uint32(src[pos]) | 0x100
	ps := uint32(pos) & (lzPosStates - 1)
	p := priceBit(m.isMatch[state<<lzPB|int(ps)], 0)
	if state < 7 {
		for sym < 0x10000 {
			p += priceBit(probs[sym>>8], (sym>>7)&1)
			sym <<= 1
		}
		return p
	}
	mb := uint32(src[pos-int(rep0)-1])
	offs := uint32(0x100)
	for sym < 0x10000 {
		mb <<= 1
		p += priceBit(probs[offs+(mb&offs)+(sym>>8)], (sym>>7)&1)
		sym <<= 1
		offs &= ^(mb ^ sym)
	}
	return p
}

func (m *lzModel) encLit(r *rangeEnc, src []byte, pos, state int, rep0 uint32) {
	ps := uint32(pos) & (lzPosStates - 1)
	r.bit(&m.isMatch[state<<lzPB|int(ps)], 0)
	probs := m.litBase(src, pos)
	sym := uint32(src[pos]) | 0x100
	if state < 7 {
		for sym < 0x10000 {
			r.bit(&probs[sym>>8], (sym>>7)&1)
			sym <<= 1
		}
		return
	}
	mb := uint32(src[pos-int(rep0)-1])
	offs := uint32(0x100)
	for sym < 0x10000 {
		mb <<= 1
		r.bit(&probs[offs+(mb&offs)+(sym>>8)], (sym>>7)&1)
		sym <<= 1
		offs &= ^(mb ^ sym)
	}
}

func (m *lzModel) distPrice(dist, n uint32) uint32 {
	slot := posSlotOf(dist)
	p := priceTree(m.posSlot[lenState(n)][:], 6, slot)
	if slot < 4 {
		return p
	}
	fb := int(slot>>1) - 1
	base := (2 | slot&1) << uint(fb)
	red := dist - base
	if slot < lzEndPosModel {
		return p + priceTreeRev(m.posSpecial[base-slot:], fb, red, 1)
	}
	return p + uint32(fb-lzAlignBits)<<lzPriceShift + priceTreeRev(m.align[:], lzAlignBits, red&(1<<lzAlignBits-1), 0)
}

func (m *lzModel) encDist(r *rangeEnc, dist, n uint32) {
	slot := posSlotOf(dist)
	r.tree(m.posSlot[lenState(n)][:], 6, slot)
	if slot < 4 {
		return
	}
	fb := int(slot>>1) - 1
	base := (2 | slot&1) << uint(fb)
	red := dist - base
	if slot < lzEndPosModel {
		r.treeRev(m.posSpecial[base-slot:], fb, red, 1)
		return
	}
	r.direct(red>>lzAlignBits, fb-lzAlignBits)
	r.treeRev(m.align[:], lzAlignBits, red&(1<<lzAlignBits-1), 0)
}

// one parsed operation
const (
	opLit = iota
	opShortRep
	opRep // idx in rep
	opMatch
)

type lzOp struct {
	kind int
	rep  int    // opRep: which rep (0..3)
	dist uint32 // opMatch: distance minus 1
	n    int    // length in bytes
}

type lzNode struct {
	price uint32
	prev  int32 // index of the previous node
	op    lzOp
	state int8
	reps  [4]uint32
}

type lzEncoder struct {
	src  []byte
	m    *lzModel
	rc   rangeEnc
	st   int
	reps [4]uint32

	head     []int32 // hash -> last position + 1
	chain    []int32 // position -> previous position with the same hash, + 1
	inserted int
	nodes    []lzNode
}

func (e *lzEncoder) hash3(p int) uint32 {
	v := uint32(e.src[p]) | uint32(e.src[p+1])<<8 | uint32(e.src[p+2])<<16
	return (v * 2654435761) >> (32 - lzHashBits)
}

// insertUpTo adds the positions below end to the hash chains.
func (e *lzEncoder) insertUpTo(end int) {
	last := len(e.src) - 3
	for ; e.inserted < end; e.inserted++ {
		p := e.inserted
		if p > last {
			continue
		}
		h := e.hash3(p)
		e.chain[p] = e.head[h]
		e.head[h] = int32(p) + 1
	}
}

// findMatches returns the matches at pos with strictly increasing lengths (distance stored minus 1).
func (e *lzEncoder) findMatches(pos int, out []lzMatch) []lzMatch {
	out = out[:0]
	e.insertUpTo(pos)
	maxLen := min(lzMaxMatch, len(e.src)-pos)
	if maxLen < 3 {
		return out
	}
	best := 2
	cand := int(e.head[e.hash3(pos)]) - 1
	src := e.src
	for depth := 0; cand >= 0 && depth < lzChainDepth; depth++ {
		if src[cand+best] == src[pos+best] && src[cand] == src[pos] {
			n := 0
			for n < maxLen && src[cand+n] == src[pos+n] {
				n++
			}
			if n > best {
				best = n
				out = append(out, lzMatch{n: n, dist: uint32(pos - cand - 1)})
				if n >= lzNiceLen || n == maxLen {
					break
				}
			}
		}
		cand = int(e.chain[cand]) - 1
	}
	return out
}

type lzMatch struct {
	n    int
	dist uint32
}

// parse runs the optimum parser from pos and returns the operations to encode (at least one).
func (e *lzEncoder) parse(pos int, ops []lzOp, matches []lzMatch) ([]lzOp, []lzMatch) {
	src, m := e.src, e.m
	remain := len(src) - pos
	nodes := e.nodes
	if nodes == nil {
		nodes = make([]lzNode, lzSegment+lzMaxMatch+2)
		for i := range nodes {
			nodes[i].price = lzInfinity
		}
		e.nodes = nodes
	}
	nodes[0] = lzNode{state: int8(e.st), reps: e.reps}
	last := 0
	endNode := -1

	relax := func(to int, price uint32, from int, op lzOp, st int, reps [4]uint32) {
		if price < nodes[to].price {
			nodes[to] = lzNode{price: price, prev: int32(from), op: op, state: int8(st), reps: reps}
			if to > last {
				last = to
			}
		}
	}

	for i := 0; ; i++ {
		if i > 0 && (i >= last || i >= lzSegment || i >= remain) {
			break
		}
		cur := nodes[i]
		p := pos + i
		st := int(cur.state)
		ps := uint32(p) & (lzPosStates - 1)
		left := remain - i
		if left == 0 {
			break
		}

		// literal
		relax(i+1, cur.price+m.litPrice(src, p, st, cur.reps[0]), i, lzOp{kind: opLit, n: 1}, stateLit(st), cur.reps)

		matchBit := priceBit(m.isMatch[st<<lzPB|int(ps)], 1)
		repBit := matchBit + priceBit(m.isRep[st], 1)

		// short rep
		if p > int(cur.reps[0]) && src[p] == src[p-int(cur.reps[0])-1] {
			pr := repBit + priceBit(m.isRepG0[st], 0) + priceBit(m.isRep0Long[st<<lzPB|int(ps)], 0)
			relax(i+1, cur.price+pr, i, lzOp{kind: opShortRep, n: 1}, stateShortRep(st), cur.reps)
		}

		maxLen := min(lzMaxMatch, left)
		bestRep := 0
		// rep matches
		for g := 0; g < 4; g++ {
			d := int(cur.reps[g]) + 1
			if p-d < 0 {
				continue
			}
			n := 0
			for n < maxLen && src[p+n] == src[p+n-d] {
				n++
			}
			if n < lzMinMatch {
				continue
			}
			bestRep = max(bestRep, n)
			var gp uint32
			switch g {
			case 0:
				gp = priceBit(m.isRepG0[st], 0) + priceBit(m.isRep0Long[st<<lzPB|int(ps)], 1)
			case 1:
				gp = priceBit(m.isRepG0[st], 1) + priceBit(m.isRepG1[st], 0)
			case 2:
				gp = priceBit(m.isRepG0[st], 1) + priceBit(m.isRepG1[st], 1) + priceBit(m.isRepG2[st], 0)
			default:
				gp = priceBit(m.isRepG0[st], 1) + priceBit(m.isRepG1[st], 1) + priceBit(m.isRepG2[st], 1)
			}
			reps := cur.reps
			switch g {
			case 1:
				reps = [4]uint32{cur.reps[1], cur.reps[0], cur.reps[2], cur.reps[3]}
			case 2:
				reps = [4]uint32{cur.reps[2], cur.reps[0], cur.reps[1], cur.reps[3]}
			case 3:
				reps = [4]uint32{cur.reps[3], cur.reps[0], cur.reps[1], cur.reps[2]}
			}
			ns := stateRep(st)
			if n >= lzNiceLen {
				relax(i+n, cur.price+repBit+gp+m.repc.price(uint32(n-2), ps), i, lzOp{kind: opRep, rep: g, n: n}, ns, reps)
				endNode = i + n
				continue
			}
			for l := lzMinMatch; l <= n; l++ {
				relax(i+l, cur.price+repBit+gp+m.repc.price(uint32(l-2), ps), i, lzOp{kind: opRep, rep: g, n: l}, ns, reps)
			}
		}
		if endNode >= 0 {
			break
		}

		// normal matches
		matches = e.findMatches(p, matches)
		if len(matches) > 0 {
			base := cur.price + matchBit + priceBit(m.isRep[st], 0)
			ns := stateMatch(st)
			if mt := matches[len(matches)-1]; mt.n >= lzNiceLen {
				// take the longest at once
				reps := [4]uint32{mt.dist, cur.reps[0], cur.reps[1], cur.reps[2]}
				relax(i+mt.n, base+m.lenc.price(uint32(mt.n-2), ps)+m.distPrice(mt.dist, uint32(mt.n-2)), i, lzOp{kind: opMatch, dist: mt.dist, n: mt.n}, ns, reps)
				endNode = i + mt.n
				break
			}
			l := 3
			for _, mt := range matches {
				reps := [4]uint32{mt.dist, cur.reps[0], cur.reps[1], cur.reps[2]}
				var dp [4]uint32
				var have [4]bool
				for ; l <= mt.n; l++ {
					ls := lenState(uint32(l - 2))
					if !have[ls] {
						dp[ls], have[ls] = m.distPrice(mt.dist, ls), true
					}
					relax(i+l, base+m.lenc.price(uint32(l-2), ps)+dp[ls], i, lzOp{kind: opMatch, dist: mt.dist, n: l}, ns, reps)
				}
			}
		}
	}
	if endNode < 0 {
		endNode = last
	}
	// back-trace
	ops = ops[:0]
	for j := endNode; j > 0; j = int(nodes[j].prev) {
		ops = append(ops, nodes[j].op)
	}
	for i := 1; i <= last; i++ {
		nodes[i].price = lzInfinity
	}
	for a, b := 0, len(ops)-1; a < b; a, b = a+1, b-1 {
		ops[a], ops[b] = ops[b], ops[a]
	}
	return ops, matches
}

// write codes one op and updates the state.
func (e *lzEncoder) write(pos int, op lzOp) {
	m, r := e.m, &e.rc
	ps := uint32(pos) & (lzPosStates - 1)
	st := e.st
	switch op.kind {
	case opLit:
		m.encLit(r, e.src, pos, st, e.reps[0])
		e.st = stateLit(st)
		return
	case opShortRep:
		r.bit(&m.isMatch[st<<lzPB|int(ps)], 1)
		r.bit(&m.isRep[st], 1)
		r.bit(&m.isRepG0[st], 0)
		r.bit(&m.isRep0Long[st<<lzPB|int(ps)], 0)
		e.st = stateShortRep(st)
		return
	case opRep:
		r.bit(&m.isMatch[st<<lzPB|int(ps)], 1)
		r.bit(&m.isRep[st], 1)
		g := op.rep
		if g == 0 {
			r.bit(&m.isRepG0[st], 0)
			r.bit(&m.isRep0Long[st<<lzPB|int(ps)], 1)
		} else {
			r.bit(&m.isRepG0[st], 1)
			d := e.reps[g]
			if g == 1 {
				r.bit(&m.isRepG1[st], 0)
			} else {
				r.bit(&m.isRepG1[st], 1)
				if g == 2 {
					r.bit(&m.isRepG2[st], 0)
				} else {
					r.bit(&m.isRepG2[st], 1)
					e.reps[3] = e.reps[2]
				}
				e.reps[2] = e.reps[1]
			}
			e.reps[1] = e.reps[0]
			e.reps[0] = d
		}
		m.repc.encode(r, uint32(op.n-lzMinMatch), ps)
		e.st = stateRep(st)
	case opMatch:
		r.bit(&m.isMatch[st<<lzPB|int(ps)], 1)
		r.bit(&m.isRep[st], 0)
		n := uint32(op.n - lzMinMatch)
		m.lenc.encode(r, n, ps)
		m.encDist(r, op.dist, n)
		e.reps = [4]uint32{op.dist, e.reps[0], e.reps[1], e.reps[2]}
		e.st = stateMatch(st)
	}
}

// lzma2Encode returns the LZMA2 chunks of src, with the end marker.
func lzma2Encode(src []byte) []byte {
	var out []byte
	e := &lzEncoder{src: src, m: newModel(), head: make([]int32, 1<<lzHashBits), chain: make([]int32, len(src))}
	e.rc.reset()
	pos, chunkStart := 0, 0
	first := true
	var ops []lzOp
	var matches []lzMatch
	flushChunk := func() {
		e.rc.flush()
		unc := pos - chunkStart
		ctl := byte(0x80)
		if first {
			ctl = 0xE0
		}
		ctl |= byte((unc - 1) >> 16)
		out = append(out, ctl, byte((unc-1)>>8), byte(unc-1), byte((len(e.rc.out)-1)>>8), byte(len(e.rc.out)-1))
		if first {
			out = append(out, byte((lzPB*5+0)*9+lzLC))
		}
		out = append(out, e.rc.out...)
		first = false
		e.rc.reset()
		chunkStart = pos
	}
	for pos < len(src) {
		ops, matches = e.parse(pos, ops, matches)
		for _, op := range ops {
			// a chunk holds at most 64 KiB packed and 2 MiB unpacked (LZMA2 header fields)
			if e.rc.size()+lzChunkMargin > lzChunkMax || pos-chunkStart+op.n > 1<<21 {
				flushChunk()
			}
			e.write(pos, op)
			pos += op.n
		}
	}
	if pos > chunkStart {
		flushChunk()
	}
	return append(out, 0)
}

// xzEncode makes a complete .xz file (one block, LZMA2, CRC32 check, dictionary of at least dict bytes) of src.
func xzEncode(src []byte, dict int) ([]byte, error) {
	// smallest encodable dictionary size not below dict: (2 | p&1) << (p/2 + 11)
	var prop byte
	for prop < 40 && (uint64(2|prop&1))<<(prop/2+11) < uint64(dict) {
		prop++
	}
	// a match may not reach past the declared dictionary: the decoder (the camera kernel) would refuse the stream
	if uint64(len(src)) > uint64(2|prop&1)<<(prop/2+11) {
		return nil, fmt.Errorf("xz: %d bytes of input do not fit the %d-byte dictionary", len(src), dict)
	}
	le := binary.LittleEndian
	payload := lzma2Encode(src)
	out := []byte{0xfd, '7', 'z', 'X', 'Z', 0, 0, 1}
	out = le.AppendUint32(out, crc32.ChecksumIEEE(out[6:8]))
	hdr := []byte{2, 0, 0x21, 1, prop, 0, 0, 0}
	out = append(out, hdr...)
	out = le.AppendUint32(out, crc32.ChecksumIEEE(hdr))
	out = append(out, payload...)
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	out = le.AppendUint32(out, crc32.ChecksumIEEE(src))
	idx := []byte{0, 1}
	idx = appendVLI(idx, uint64(12+len(payload)+4))
	idx = appendVLI(idx, uint64(len(src)))
	for len(idx)%4 != 0 {
		idx = append(idx, 0)
	}
	idx = le.AppendUint32(idx, crc32.ChecksumIEEE(idx))
	out = append(out, idx...)
	foot := le.AppendUint32(nil, uint32(len(idx)/4-1))
	foot = append(foot, 0, 1)
	out = le.AppendUint32(out, crc32.ChecksumIEEE(foot))
	out = append(out, foot...)
	return append(out, 'Y', 'Z'), nil
}

func appendVLI(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}
