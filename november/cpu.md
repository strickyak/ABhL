# The ABhL ("owl") Emulated CPU

This document describes the CPU as it is actually implemented by the
emulator core in [vm.go](../vm.go).  For the design rationale and the
hardware-oriented description, see [architecture.md](../architecture.md);
where the two differ, this document follows the code (see
[Differences from architecture.md](#differences-from-architecturemd)).

ABhL is an 8-bit machine with 24-bit address registers (1 MB of RAM actually
fitted), **no ALU**, and
only a handful of instruction families.  All arithmetic and logic is done
by looking bytes up in tables that live in RAM (see [assembly.md](assembly.md)
and [library1.md](library1.md)).

## Registers

### Primary registers (8-bit)

| Reg | Code | Meaning |
|-----|------|---------|
| `A` | 0 | Accumulator.  The only register tested by `BNZ`, and the only one with `INCA`/`DECA`. |
| `B` | 1 | Bank byte: bits 23..16 of the address `W`. |
| `H` | 2 | High byte: bits 15..8 of `W`. |
| `L` | 3 | Low byte: bits 7..0 of `W`. |

`B:H:L` taken together form the 24-bit address register **`W`**
(`vm.W()` = `B<<16 | H<<8 | L`).  `W` is the data pointer *and* the
branch target.

### Secondary registers (pseudo-registers)

These share the 3-bit register numbering with the primaries, and can be
moved to and from any other register with `MV`:

| Reg | Code | Meaning |
|-----|------|---------|
| `M` | 4 | The RAM byte addressed by `W` (`ram[W]`).  Reading gives the byte; writing stores it. |
| `E` | 5 | I/O port E (a `Port` with `Read() byte` / `Write(byte)`). |
| `F` | 6 | I/O port F (conventionally a terminal). |
| `G` | 7 | I/O port G. |

Each port read or write calls the corresponding `Port` method on the
`Vm` (fields `E`, `F`, `G`).  Touching a port with no attached device
panics (`"No device to read at port E"`, etc.).

### Quick registers

The first 16 bytes of RAM (addresses `$000000`-`$00000F`) are the
**quick registers** `Q0`-`Q15`.  They are ordinary RAM, but the `LD`
and `ST` instructions can address them directly with a 4-bit field,
without disturbing `W`.  They are the only way to move data between
`A`/`B`/`H`/`L` and memory without going through `W`.

### Program counter

`pc` is a 24-bit address (held in a Go `uint`).  Execution starts
wherever the IPL leaves it (see [IPL](#ipl-initial-program-load)).
It is changed by normal sequencing, by `SET` (skips the immediate
byte), and by `JMP` and `BNZ` (copy `W` into `pc`).

### Hidden state: `t`, and the emulator's `m` and `imm`

* `t` : the one real hidden latch.  It holds the opcode byte fetched this step.
* `m` : **not a latch in hardware.**  `M` is just an alias for `ram[W]`: when the
  3-to-8 source selector (the `fff` field of `MV`) chooses `M`, RAM addressed by `W`
  drives the data bus `D`; when `M` is the destination (`ttt`), `D` is written into `ram[W]`.
  The emulator's `vm.m` field is only a convenience copy of `ram[W]` taken at fetch
  time (so that IPL can substitute an injected byte, see [IPL](#ipl-initial-program-load)).
  Since no instruction changes `W` and reads `M` in the same step, the copy is never
  observably different from reading `ram[W]` directly.
* `imm` : likewise not a latch.  For `SET`, the immediate is simply the byte in RAM
  at `pc` (after `pc` has been incremented past the opcode) being driven onto the data
  bus.  The emulator's `vm.imm` is a copy of `ram[pc]`.

### Flags

None.  There is no carry, zero, or sign flag.  The only conditional is
"is `A` nonzero".

### Memory

* Byte-addressed with 24-bit addresses (`W` and `pc`), but the standard
  machine has **1 MB of RAM** (`RamSize = 1024*1024` in `vm.go`): a single
  `AS6C8008-55ZIN` 1M x 8 parallel SRAM.  That is 16 banks of 64 KB (`B` = 0-15).
* The upper four bits of `B` (address bits 20-23) are not connected to the
  RAM, so every address is masked with `RamMask` (`RamSize-1`): addresses at or
  above 1 MB **wrap around (mirror)**.  For example `B:H:L = $1F0005` accesses
  the same byte as `$0F0005`.  (The assembler refuses to *generate* bytes at
  addresses of 1 MB or more.)
* A **Bank** is 64 KB sharing the same `B`; a **Row** is 256 bytes sharing the
  same `B:H`.
* Memory is flat; code, data, tables and quick registers share one space.

## Execution cycle

Each `Vm.Steps` iteration does:

1. `t = ram[pc]`  (fetch opcode)
2. `m = ram[W]`   (emulator copy of the M byte; in hardware just the RAM output on D)
3. `pc++`
4. `imm = ram[pc]` (emulator copy of the byte after the opcode, used only by `SET`)
5. `Execute()` the opcode in `t`.

Every instruction is one byte, except `SET`, which is two bytes
(opcode + immediate; `Execute` does the extra `pc++`).  No instruction
other than `JMP` and `BNZ` ever changes `pc` except by `+1`/`+2`.  `Steps(n)`
runs `n` instructions and returns `false` early if `Execute` reports an
undefined instruction (including `STOP`, opcode 0).

## Instruction set

The top two bits of the opcode select the family:

| Bits 7-6 | Family |
|----------|--------|
| `00` | Miscellaneous: `SET`, `INC`/`DEC`, `JMP`/`BNZ`, undefined/stop |
| `01` | `MV` register-to-register move |
| `10` | `LD` quick register to primary register |
| `11` | `ST` primary register to quick register |

### Opcode map

| Opcode | Mnemonic | Operation |
|--------|----------|-----------|
| `00000000` ($00) | (STOP) | Undefined; the emulator halts (`Execute` returns false). |
| `000001rr` ($04-$07) | `SETA` `SETB` `SETH` `SETL` | `reg = imm`; 2-byte instruction. |
| `00001000` ($08) | `INCA` | `A = A + 1` (wraps at 256). |
| `00001001` ($09) | `DECA` | **Optional** (`--enable-dec`).  `A = A - 1` (wraps). |
| `00001010` ($0A) | `INCW` | `W = W + 1` as 24 bits, carry rippling L -> H -> B (wraps at 2^24). |
| `00001011` ($0B) | `DECW` | **Optional** (`--enable-dec`).  `W = W - 1`, 24 bits (wraps). |
| `000011x0` ($0C, $0E) | `JMP` | `pc = W`, always. |
| `000011x1` ($0D, $0F) | `BNZ` | If `A != 0` then `pc = W`; otherwise fall through. |
| `01fffttt` ($40-$7F) | `MV f,t` | Copy register `fff` to register `ttt`. |
| `10qqqqrr` ($80-$BF) | `LDA` `LDB` `LDH` `LDL` | `reg[rr] = ram[qqqq]`. |
| `11qqqqrr` ($C0-$FF) | `STA` `STB` `STH` `STL` | `ram[qqqq] = reg[rr]`. |

All other opcodes in the `00` family ($01-$03, $10-$3F) are undefined
and make `Execute` return `false`.  So are `DECA` ($09) and `DECW` ($0B) unless the
optional decrement instructions are enabled (see [Optional instructions](#optional-instructions-enable-dec)).  For `JMP`/`BNZ`, bit 0 selects
the instruction (0 = `JMP`, 1 = `BNZ`) and bit 1 is ignored, so `$0E` is also `JMP`
and `$0F` is also `BNZ`; the assembler always generates `$0C` and `$0D`.

Primary register codes for the `rr` field: `00`=A, `01`=B, `10`=H, `11`=L.
The register is in the two low bits and the quick register number `qqqq` is in
bits 5-2, so the opcode is `$80 + 4*q + rr` for `LD` and `$C0 + 4*q + rr` for `ST`
(e.g. `LDA q0`=$80, `LDB q0`=$81, `LDA q3`=$8C, `STH q9`=$E6, `STL q15`=$FF).
The `rr` field sits in the same bits as in `SETr` and in the destination (`ttt`)
field of `MV`.

### MV (`01fffttt`)

`from = (t>>3)&7`, `to = t&7`, using the 3-bit codes
`0=A 1=B 2=H 3=L 4=M 5=E 6=F 7=G`.  The assembler syntax is
`mv source,destination`:

```
mv m,a     ; A = ram[W]          (load a byte through W)
mv a,m     ; ram[W] = A          (store a byte through W)
mv a,f     ; write A to port F
mv f,a     ; read a byte from port F into A
mv a,l     ; L = A
```

Notes:

* `MV x,x` is accepted by the emulator.  For the primary registers it is a no-op
  and so serves as a NOP (`mv a,a` = `$40`).  `mv m,m` writes back the same byte.
* Any port access triggers the device's `Read`/`Write` side effect exactly once.
* `MV` is the only way to get data between `A` and `M`, and the only way to
  do I/O.

### LD / ST (`10qqqqrr` / `11qqqqrr`)

Direct transfer between a primary register and quick register `qqqq`
(an absolute address 0-15).  They do not use or change `W`.

```
lda q3     ; A = ram[3]
stl q9     ; ram[9] = L
```

Quick registers are the idiom for saving and restoring parts of `W`:
`sth q0 / stl q1` then later `ldh q0 / ldl q1` (see the macros in
[library1.md](library1.md)).

### SET (`000001rr`, then an immediate byte)

`SETA n`, `SETB n`, `SETH n`, `SETL n` load an 8-bit constant.
A 24-bit address constant therefore costs three `SET`s (6 bytes).
Don't confuse `SETx` (immediate) with `STx` (store to quick register).

### JMP and BNZ (`000011x0` and `000011x1`)

The only control-flow instructions.  Both copy `W` into `pc`.  Opcodes `$0C`-`$0F`
are decoded by their lowest bit alone (bit 1 is ignored):

* `JMP` (bit 0 = 0, `$0C`): always jump: `pc = W`.
* `BNZ` (bit 0 = 1, `$0D`): jump only if `A != 0`.

So an unconditional jump is `setw dest; jmp` (the `jump` macro), and a conditional
branch is `<compute A>; setw dest; bnz`.  (`BNZ` took `$0C` before `JMP` existed;
programs assembled then must be reassembled.)  There is no call/return: subroutines must save and restore a return
address themselves (e.g., in memory) and jump through `W`.

### INC / DEC

`INCA`/`DECA` modify `A` modulo 256.  `INCW`/`DECW` modify `B:H:L` as a
single 24-bit number.  Together with table lookups these give counting,
pointer stepping and multi-byte arithmetic.  `INCA` and `INCW` are always
available; `DECA` and `DECW` are optional (next section).

### Optional instructions (`--enable-dec`)

`DECA` and `DECW` are optional because a cheap, readily available 74LS/HC/HCT
counter that can decrement (and still has the other features the design wants)
could not be found, and the instructions did not seem to be needed.  A default
machine does **not** have them.

* In the emulator, `Vm.EnableDec` (default `false`) controls them.  When it is false,
  opcodes `$09` and `$0B` are undefined like any other unassigned opcode:
  `Execute` returns `false` (and `Steps` stops, or IPL panics).
  The `owl-emu` command sets the field with the `--enable-dec` flag.
* The assembler refuses to assemble `deca` or `decw` unless it is also given
  `--enable-dec` (see [assembly.md](assembly.md#optional-instructions-enable-dec)).
  Use the same setting for the assembler and the emulator.
* Without them, decrement with a lookup table: `lib2.owl` defines `DecRow`
  (`ROW (_L_-1)`), and `lib1.owl`'s `dec1a` macro uses it:
  `setb RowsBank; seth DecRow; mv a,l; mv m,a`.

## Doing arithmetic with no ALU

Because there are no arithmetic instructions, "banks" of RAM are
pre-filled by the assembler with lookup tables indexed by `H` and `L`
(two operands) or by `L` alone within a row.  For example, to add two
bytes using an `AddBank` table where `ram[AddBank:H:L] = (H+L) & 255`:

```
setb AddBank   ; B = bank holding sums
ldh  q0        ; H = first operand
ldl  q1        ; L = second operand
mv   m,a       ; A = ram[B:H:L] = q0 + q1
```

This is why the registers `H` and `L` are loadable directly from the
quick registers.  See [library1.md](library1.md) for the multi-byte
macros and `lib2.owl` for the standard table banks.

## IPL (Initial Program Load)

`Vm.IPL(vec)` loads a program without any code in RAM.  It consumes the
vector **two bytes at a time**: the first goes into `t` (the opcode), the
second is injected as both `m` and `imm`, and `Execute` is called.  So in
IPL mode *every* instruction occupies two bytes, whether or not it has an
operand: `SET` takes its immediate from the second byte, `MV m,x`
would read the second byte instead of `ram[W]`, and other instructions
ignore it.  An undefined opcode during IPL panics (`"IPL stopped short"`).

The assembler's IPL output (see [assembly.md](assembly.md#ipl-output))
is therefore a stream of `SETB/SETH/SETL/SETA/INCW/MV a,m` pairs that
pokes each byte of the program and tables into RAM, then loads `W` with
the `start` address, and executes `JMP` to start the
program.  After that, normal fetch/execute (`Steps`) takes over.

## Emulator logging

`Log` (default `log.Printf`) traces each step: `pc`, `t`, `m`, `imm`,
then a one-line disassembly of the action, then `a`, `W`, and the first
16 bytes of RAM (the quick registers).  The `owl-emu` command
logs this trace by default (to stderr); programs that need big tables from `lib2.owl`
produce hundreds of megabytes of trace during IPL, so use `owl-emu -trace=false` to turn it off.

## Differences from architecture.md

* The swap of the `rr`/`qqqq` fields of `LD`/`ST` ("for easier decoding") **is**
  implemented: the opcodes are `10qqqqrr` and `11qqqqrr`.  (Programs and
  IPL images assembled before this change use the old encoding and must be reassembled.)
* `JMP` (unconditional jump) **is** implemented, as `$0C`; `BNZ` moved to `$0D`.
  (`architecture.md` once suggested `JMP` as `$0D`.)  The two share the group `$0C`-`$0F`,
  distinguished by bit 0 only.
* `STOP` (opcode 0) is implemented as "any undefined instruction halts".
* `DECA` and `DECW` are implemented but disabled unless `--enable-dec` is given.
