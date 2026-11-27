all: run-hello

test:
	go test ./...

hello.cb.genowl: hello.cb
	go run cflat/cflat.go $< 2> ,compile.err

hello.ipl: hello.cb.genowl
	go run owl-asm/owl-asm.go -o $@ $< lib1.owl > hello.listing 2> ,assemble.err

run-hello: hello.ipl
	go run owl-emu/owl-emu.go -ipl $< 2> ,emu.err

# triangle.cb uses the lookup tables in lib2.owl, which make the IPL image large,
# so turn off the per-step trace.
triangle.cb.genowl: triangle.cb
	go run cflat/cflat.go $< 2> ,compile.err

triangle.ipl: triangle.cb.genowl lib1.owl lib2.owl
	go run owl-asm/owl-asm.go -o $@ lib1.owl lib2.owl triangle.cb.genowl > triangle.listing 2> ,assemble.err

run-triangle: triangle.ipl
	go run owl-emu/owl-emu.go -trace=false -ipl $< 2> ,emu.err
