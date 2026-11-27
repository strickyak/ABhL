package main

import (
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"
	"testing"

	OWL "github.com/strickyak/ABhL"
)

type capturePort struct {
	out    []byte
	writes int
}

func (p *capturePort) Read() byte { return 0 }
func (p *capturePort) Write(b byte) {
	p.out = append(p.out, b)
	p.writes++
}

// compileAndRun compiles a .cb file with cflat, assembles it with lib1.owl and
// lib2.owl, and runs it in the emulator.  It returns what was written to port F
// and port G.
func compileAndRun(t *testing.T, cbFile string) (portF, portG []byte) {
	src, err := ioutil.ReadFile(cbFile)
	if err != nil {
		t.Fatal(err)
	}
	return compileAndRunSource(t, filepath.Base(cbFile), string(src))
}

func compileAndRunSource(t *testing.T, name, source string) (portF, portG []byte) {
	log.SetOutput(io.Discard)
	savedLog := OWL.Log
	OWL.Log = func(string, ...any) {}
	defer func() { OWL.Log = savedLog }()

	dir := t.TempDir()
	cb := filepath.Join(dir, name)
	if err := os.WriteFile(cb, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	Compile(cb, 0)

	var lines, wheres []string
	for _, name := range []string{"../lib1.owl", "../lib2.owl", cb + ".genowl"} {
		for i, line := range OWL.SlurpTextFile(name) {
			lines = append(lines, line)
			wheres = append(wheres, fmt.Sprintf("%s:%d", filepath.Base(name), i+1))
		}
	}
	mod := OWL.ParseLines(lines, wheres)
	mod.SetListing(nil)
	OWL.MacroPassOne(mod)
	OWL.MacroPassTwo(mod)
	OWL.PassOne(mod)
	OWL.PassTwo(mod)
	OWL.PassThree(mod)

	f, g := &capturePort{}, &capturePort{}
	vm := &OWL.Vm{F: f, G: g}
	vm.IPL(OWL.CreateIPL(mod))
	if vm.Steps(50 * 1000 * 1000) {
		t.Fatalf("%s did not finish", name)
	}
	return f.out, g.out
}

func TestTriangle(t *testing.T) {
	f, g := compileAndRun(t, "../triangle.cb")
	want := "0 0 1 3 6 10 15 21 28 36 \n"
	if string(f) != want {
		t.Errorf("triangle.cb printed %q, want %q", f, want)
	}
	if len(g) != 1 || g[0] != 0 {
		t.Errorf("triangle.cb exit status %v, want [0]", g)
	}
}

func TestHello(t *testing.T) {
	f, g := compileAndRun(t, "../hello.cb")
	want := "Hello World!\n"
	if string(f) != want {
		t.Errorf("hello.cb printed %q, want %q", f, want)
	}
	// The real emulator exits at the first write to port G.
	if len(g) < 1 || g[0] != 0 {
		t.Errorf("hello.cb exit status %v, want it to start with 0", g)
	}
}

// Intermediate values of an expression must survive calls made later in the
// same expression: each function has its own static temporaries.
func TestCallsInExpressions(t *testing.T) {
	const source = `
func inc (x) { return x + 1 }
func dbl (y) { return y + y }
func diff (a, b) { return a - b }
func putchar (ch) { PortF = ch }

func main () {
  putchar ( inc ( 1 ) + dbl ( 2 ) + 48 )
  putchar ( 48 + diff ( 10, diff ( 9, 3 ) ) )
  putchar ( 48 + dbl ( 1 ) + inc ( dbl ( 2 ) + inc ( 3 ) ) )
  putchar ( diff ( inc ( 60 ), 1 ) )
  putchar ( 10 )
}
`
	f, g := compileAndRunSource(t, "calls.cb", source)
	// 2+4+48='6'; 48+(10-(9-3))='4'; 48+2+inc(4+4)=59=';'; inc(60)-1=60='<'
	want := "64;<\n"
	if string(f) != want {
		t.Errorf("printed %q, want %q", f, want)
	}
	if len(g) != 1 || g[0] != 0 {
		t.Errorf("exit status %v, want [0]", g)
	}
}
