package ABhL // pronounced "owl"

import "testing"

// LD and ST are encoded as 10qqqqrr and 11qqqqrr:
// the quick register number is in bits 5-2 and the register is in bits 1-0.
func TestLdStEncoding(t *testing.T) {
	for _, it := range []struct {
		src  string
		want byte
	}{
		{"lda 0", 0x80}, {"ldb 0", 0x81}, {"ldh 0", 0x82}, {"ldl 0", 0x83},
		{"lda 3", 0x8C}, {"ldl 15", 0xBF},
		{"sta 0", 0xC0}, {"stb 0", 0xC1}, {"sth 0", 0xC2}, {"stl 0", 0xC3},
		{"sth 9", 0xE6}, {"stl 15", 0xFF},
	} {
		mod := assembleLines(false, "  "+it.src)
		if len(mod.generated) != 1 || mod.generated[0].data != it.want {
			t.Errorf("%s: got %v want %02x", it.src, mod.generated, it.want)
		}
	}
}

func TestLdStExecute(t *testing.T) {
	quietLog(t)
	vm := &Vm{}
	vm.ram[5] = 0x77
	vm.t = 0x97 // LDL q5: 10 0101 11
	if !vm.Execute() || vm.l != 0x77 {
		t.Errorf("LDL q5: l=%02x", vm.l)
	}
	vm.h = 0x66
	vm.t = 0xDA // STH q6: 11 0110 10
	if !vm.Execute() || vm.ram[6] != 0x66 {
		t.Errorf("STH q6: ram[6]=%02x", vm.ram[6])
	}
	vm.a = 0x55
	vm.t = 0xC0 | 15<<2 // STA q15
	vm.Execute()
	vm.t = 0x80 | 15<<2 | 1 // LDB q15
	vm.Execute()
	if vm.ram[15] != 0x55 || vm.b != 0x55 {
		t.Errorf("STA/LDB q15: ram[15]=%02x b=%02x", vm.ram[15], vm.b)
	}
}
