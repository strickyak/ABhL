package ABhL // pronounced "owl"

import "testing"

// JMP and BNZ are opcodes $0C-$0F: bit 0 selects (0=JMP, 1=BNZ), bit 1 is ignored.
func TestJmpBnzEncoding(t *testing.T) {
	for _, it := range []struct {
		src  string
		want byte
	}{{"jmp", 0x0C}, {"bnz", 0x0D}} {
		mod := assembleLines(false, "  "+it.src)
		if len(mod.generated) != 1 || mod.generated[0].data != it.want {
			t.Errorf("%s: got %v want %02x", it.src, mod.generated, it.want)
		}
	}
}

func TestJmpBnzExecute(t *testing.T) {
	quietLog(t)
	for op := byte(0x0C); op <= 0x0F; op++ {
		isJmp := op&1 == 0
		for _, a := range []byte{0, 1, 0x80} {
			vm := &Vm{}
			vm.pc = 0x100
			vm.b, vm.h, vm.l = 0x01, 0x23, 0x45
			vm.a = a
			vm.t = op
			if !vm.Execute() {
				t.Fatalf("op %02x failed", op)
			}
			taken := isJmp || a != 0
			if taken && vm.pc != 0x012345 {
				t.Errorf("op %02x a=%d: not taken, pc=%x", op, a, vm.pc)
			}
			if !taken && vm.pc != 0x100 {
				t.Errorf("op %02x a=%d: taken, pc=%x", op, a, vm.pc)
			}
		}
	}
}

func TestIplEndsWithJmp(t *testing.T) {
	mod := assembleLines(false, "  org $20", "start: fcb 1")
	ipl := CreateIPL(mod)
	n := len(ipl)
	if n < 8 || ipl[n-8] != 0x0C || ipl[n-2] != 0x0C {
		t.Errorf("IPL does not end with four JMPs: % x", ipl[n-12:])
	}
	vm := &Vm{}
	quietLog(t)
	vm.IPL(ipl)
	if vm.pc != 0x20 || vm.ram[0x20] != 1 {
		t.Errorf("after IPL pc=%x ram[$20]=%d", vm.pc, vm.ram[0x20])
	}
}
