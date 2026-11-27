package ABhL // pronounced "owl"

import (
	"math/rand"
	"strings"
	"testing"
)

// Assemble lib1.owl and lib2.owl plus a small test program, run the
// arithmetic macros in the emulator, and check the answers.

const testProgram = `
	org $100
start:
	fcb 0

t_add1m:
	add1m $2000, $2001, $2002
	fcb 0

t_add2:
	add2qqq q0, q2, q4
	fcb 0

t_add3:
	add3qqq q0, q3, q6
	fcb 0

t_lt2:
	lt2qqq q0, q2, q4
	fcb 0

t_dec1q:
	decrement1q_bnz q0, t_dec1q_nonzero
	seta 0
	sta q1
	fcb 0
t_dec1q_nonzero:
	seta 1
	sta q1
	fcb 0

t_dec1m:
	decrement1m_bnz $2000, t_dec1m_nonzero
	seta 0
	sta q1
	fcb 0
t_dec1m_nonzero:
	seta 1
	sta q1
	fcb 0

t_dec1a:
	lda q0
	dec1a
	sta q2
	fcb 0

t_jump:
	seta 7
	jump t_jump_target
	seta 9
	sta q1
	fcb 0
t_jump_target:
	sta q2
	fcb 0

t_sub:
	sub2qqq q0, q2, q4
	fcb 0

t_gt:
	gt2qqq q0, q2, q4
	fcb 0
t_ge:
	ge2qqq q0, q2, q4
	fcb 0
t_le:
	le2qqq q0, q2, q4
	fcb 0
t_eq:
	eq2qqq q0, q2, q4
	fcb 0
t_ne:
	ne2qqq q0, q2, q4
	fcb 0

t_jz:
	jz16q q0, t_jz_zero
	seta 1
	sta q2
	fcb 0
t_jz_zero:
	seta 2
	sta q2
	fcb 0

t_not:
	lda q0
	not1a
	sta q2
	fcb 0

t_misc:
	setw $12345
	stw q0
	setw 0
	ldw q0
	fcb 0
`

func assembleForTest(t *testing.T) (*Mod, *Vm) {
	var lines, wheres []string
	for _, name := range []string{"lib1.owl", "lib2.owl"} {
		for i, line := range SlurpTextFile(name) {
			lines = append(lines, line)
			wheres = append(wheres, name+":"+string(rune('0'+i%10)))
		}
	}
	for i, line := range strings.Split(testProgram, "\n") {
		lines = append(lines, line)
		wheres = append(wheres, "testProgram:"+string(rune('0'+i%10)))
	}
	mod := ParseLines(lines, wheres)
	mod.listing = nil // no listing
	MacroPassOne(mod)
	MacroPassTwo(mod)
	PassOne(mod)
	PassTwo(mod)
	PassThree(mod)

	vm := &Vm{}
	vm.IPL(CreateIPL(mod))
	return mod, vm
}

func TestLibMacros(t *testing.T) {
	saved := Log
	Log = func(string, ...any) {}
	defer func() { Log = saved }()

	mod, vm := assembleForTest(t)

	// Bank labels are bank numbers, not addresses.
	for name, want := range map[string]uint{"RowsBank": 1, "NegRow": 0, "InvRow": 1, "AddBank": 2, "CarrySub1Bank": 3} {
		if mod.labels[name] == nil {
			t.Fatalf("no label %s (have %d labels, %d rows)", name, len(mod.labels), len(mod.rows))
		}
		if got := mod.labels[name].addr; got != want {
			t.Errorf("label %s: got %d want %d", name, got, want)
		}
	}
	// Spot check a few table entries.
	if got := vm.ram[(2<<16)|(200<<8)|100]; got != byte(300&255) {
		t.Errorf("AddBank[200,100]=%d", got)
	}
	if got := vm.ram[(1<<16)|(1<<8)|5]; got != 250 { // InvRow
		t.Errorf("InvRow[5]=%d", got)
	}

	run := func(label string, setup func()) {
		vm.pc = mod.labels[label].addr
		for i := 0; i < 16; i++ {
			vm.ram[i] = 0
		}
		setup()
		if vm.Steps(100000) {
			t.Fatalf("%s did not stop", label)
		}
	}

	// W save/restore.
	run("t_misc", func() {})
	if vm.W() != 0x12345 || vm.ram[0] != 1 || vm.ram[1] != 0x23 || vm.ram[2] != 0x45 {
		t.Errorf("stw/ldw: W=%x q=% x", vm.W(), vm.ram[:3])
	}

	// 16-bit arithmetic and comparison macros, on edge cases and random values.
	b2i := func(b bool) byte {
		if b {
			return 1
		}
		return 0
	}
	check16 := func(x, y uint) {
		set := func() {
			vm.ram[0], vm.ram[1] = byte(x>>8), byte(x)
			vm.ram[2], vm.ram[3] = byte(y>>8), byte(y)
		}
		run("t_sub", set)
		if got := uint(vm.ram[4])<<8 | uint(vm.ram[5]); got != (x-y)&0xFFFF {
			t.Fatalf("sub2qqq %x-%x = %x", x, y, got)
		}
		for name, want := range map[string]byte{
			"t_lt2": b2i(x < y), "t_gt": b2i(x > y), "t_ge": b2i(x >= y),
			"t_le": b2i(x <= y), "t_eq": b2i(x == y), "t_ne": b2i(x != y),
		} {
			run(name, set)
			if vm.ram[4] != 0 || vm.ram[5] != want {
				t.Fatalf("%s %x,%x: got %x %x want 0 %x", name, x, y, vm.ram[4], vm.ram[5], want)
			}
		}
	}
	edges := []uint{0, 1, 2, 0x7F, 0x80, 0xFF, 0x100, 0x101, 0x1FF, 0x200, 0x8000, 0xFF00, 0xFFFE, 0xFFFF, 0x1234}
	for _, x := range edges {
		for _, y := range edges {
			check16(x, y)
		}
	}
	run("t_jz", func() {})
	if vm.ram[2] != 2 {
		t.Errorf("jz16q 0: q2=%d", vm.ram[2])
	}
	for _, v := range [][2]byte{{0, 1}, {1, 0}, {0x80, 0x80}} {
		run("t_jz", func() { vm.ram[0], vm.ram[1] = v[0], v[1] })
		if vm.ram[2] != 1 {
			t.Errorf("jz16q %v: q2=%d", v, vm.ram[2])
		}
	}
	for v := 0; v < 256; v++ {
		run("t_not", func() { vm.ram[0] = byte(v) })
		if vm.ram[2] != b2i(v == 0) {
			t.Fatalf("not1a %d = %d", v, vm.ram[2])
		}
	}

	// The jump macro uses JMP and does not clobber A.
	run("t_jump", func() {})
	if vm.ram[1] != 0 || vm.ram[2] != 7 {
		t.Errorf("jump: q1=%d q2=%d", vm.ram[1], vm.ram[2])
	}

	// Decrement macros: these use DecRow, not the optional DECA/DECW
	// instructions (the Vm in this test has EnableDec false).
	for v := 0; v < 256; v++ {
		want := byte(v - 1)
		nonzero := byte(0)
		if want != 0 {
			nonzero = 1
		}
		run("t_dec1a", func() { vm.ram[0] = byte(v) })
		if vm.ram[2] != want || vm.ram[0] != byte(v) {
			t.Fatalf("dec1a %d: got %d", v, vm.ram[2])
		}
		run("t_dec1q", func() { vm.ram[0] = byte(v) })
		if vm.ram[0] != want || vm.ram[1] != nonzero {
			t.Fatalf("decrement1q_bnz %d: got q0=%d q1=%d", v, vm.ram[0], vm.ram[1])
		}
		vm.ram[0x2000] = byte(v)
		run("t_dec1m", func() {})
		if vm.ram[0x2000] != want || vm.ram[1] != nonzero {
			t.Fatalf("decrement1m_bnz %d: got m=%d q1=%d", v, vm.ram[0x2000], vm.ram[1])
		}
	}

	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 300; n++ {
		x := uint(rng.Intn(65536))
		y := uint(rng.Intn(65536))
		check16(x, y)
		check16(x, x)
		check16(x, (x+1)&0xFFFF)
		check16(x, (x^0x100)&0xFFFF)
	}
	rb := func() byte {
		switch rng.Intn(4) {
		case 0:
			return 0
		case 1:
			return 255
		}
		return byte(rng.Intn(256))
	}

	for n := 0; n < 3000; n++ {
		x, y := rb(), rb()
		vm.ram[0x2000], vm.ram[0x2001] = x, y
		run("t_add1m", func() {})
		if got := vm.ram[0x2002]; got != x+y {
			t.Fatalf("add1m %d+%d = %d", x, y, got)
		}

		x16 := uint(rb())<<8 | uint(rb())
		y16 := uint(rb())<<8 | uint(rb())
		run("t_add2", func() {
			vm.ram[0], vm.ram[1] = byte(x16>>8), byte(x16)
			vm.ram[2], vm.ram[3] = byte(y16>>8), byte(y16)
		})
		if got := uint(vm.ram[4])<<8 | uint(vm.ram[5]); got != (x16+y16)&0xFFFF {
			t.Fatalf("add2qqq %x+%x = %x", x16, y16, got)
		}

		x24 := uint(rb())<<16 | uint(rb())<<8 | uint(rb())
		y24 := uint(rb())<<16 | uint(rb())<<8 | uint(rb())
		run("t_add3", func() {
			vm.ram[0], vm.ram[1], vm.ram[2] = byte(x24>>16), byte(x24>>8), byte(x24)
			vm.ram[3], vm.ram[4], vm.ram[5] = byte(y24>>16), byte(y24>>8), byte(y24)
		})
		if got := uint(vm.ram[6])<<16 | uint(vm.ram[7])<<8 | uint(vm.ram[8]); got != (x24+y24)&0xFFFFFF {
			t.Fatalf("add3qqq %x+%x = %x", x24, y24, got)
		}

		run("t_lt2", func() {
			vm.ram[0], vm.ram[1] = byte(x16>>8), byte(x16)
			vm.ram[2], vm.ram[3] = byte(y16>>8), byte(y16)
		})
		want := byte(0)
		if x16 < y16 {
			want = 1
		}
		if vm.ram[4] != 0 || vm.ram[5] != want {
			t.Fatalf("lt2qqq %x<%x: got %x %x want 0 %x", x16, y16, vm.ram[4], vm.ram[5], want)
		}
	}
}

func TestRamIsOneMegabyte(t *testing.T) {
	if RamSize != 1<<20 {
		t.Errorf("RamSize = %d", RamSize)
	}
	vm := &Vm{}
	vm.b, vm.h, vm.l = 0x1F, 0, 5 // address bits above 20 wrap
	vm.PutReg(4, 99)
	if vm.ram[0xF0005&RamMask] != 99 || vm.ram[5] != 0 {
		t.Errorf("RAM address wrap")
	}
}

func TestDuplicateLabel(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Errorf("duplicate label was not detected")
		}
	}()
	mod := ParseLines([]string{"x: inca", "x: inca"}, []string{"a:1", "a:2"})
	mod.listing = nil
	PassOne(mod)
}
