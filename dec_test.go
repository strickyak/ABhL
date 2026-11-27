package ABhL // pronounced "owl"

import "testing"

func quietLog(t *testing.T) {
	saved := Log
	Log = func(string, ...any) {}
	t.Cleanup(func() { Log = saved })
}

func TestDecDisabledByDefault(t *testing.T) {
	quietLog(t)
	for _, op := range []byte{0x09, 0x0B} { // DECA, DECW
		vm := &Vm{}
		vm.a = 5
		vm.t = op
		if vm.Execute() {
			t.Errorf("opcode %02x executed without EnableDec", op)
		}
		if vm.a != 5 || vm.W() != 0 {
			t.Errorf("opcode %02x changed state without EnableDec", op)
		}
	}
	// INCA and INCW are not optional.
	vm := &Vm{}
	vm.t = 0x08
	if !vm.Execute() || vm.a != 1 {
		t.Errorf("INCA failed")
	}
	vm.t = 0x0A
	if !vm.Execute() || vm.W() != 1 {
		t.Errorf("INCW failed")
	}
}

func TestDecEnabled(t *testing.T) {
	quietLog(t)
	vm := &Vm{EnableDec: true}
	vm.t = 0x09 // DECA
	if !vm.Execute() || vm.a != 255 {
		t.Errorf("DECA from 0: a=%d", vm.a)
	}
	vm.t = 0x0B // DECW, with borrow from L to H to B
	vm.b, vm.h, vm.l = 2, 0, 0
	if !vm.Execute() || vm.W() != 0x01FFFF {
		t.Errorf("DECW from $020000: W=%x", vm.W())
	}
	vm.b, vm.h, vm.l = 0, 0, 0
	if !vm.Execute() || vm.W() != 0xFFFFFF {
		t.Errorf("DECW from 0: W=%x", vm.W())
	}
}

func assembleLines(enableDec bool, lines ...string) (mod *Mod) {
	wheres := make([]string, len(lines))
	mod = ParseLines(lines, wheres)
	mod.listing = nil
	mod.EnableDec = enableDec
	MacroPassOne(mod)
	MacroPassTwo(mod)
	PassOne(mod)
	PassTwo(mod)
	PassThree(mod)
	return
}

func TestAsmDecNeedsFlag(t *testing.T) {
	for _, op := range []string{"deca", "decw"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s assembled without EnableDec", op)
				}
			}()
			assembleLines(false, "  "+op)
		}()
		mod := assembleLines(true, "  "+op)
		want := byte(0x09)
		if op == "decw" {
			want = 0x0B
		}
		if len(mod.generated) != 1 || mod.generated[0].data != want {
			t.Errorf("%s with EnableDec generated %v", op, mod.generated)
		}
	}
	// A macro that uses DECA only fails if it is expanded without the flag.
	assembleLines(false, "m macro", "  deca", "  endmacro", "  inca")
}
