# ABhL Abstract Hardware Design

A TTL/CMOS-style logic design for the ABhL ("owl") CPU described in
[cpu.md](cpu.md) and [architecture.md](../architecture.md).  It is **abstract**:
it names kinds of parts (8-bit register, 8-bit counter, tri-state bus driver,
3-to-8 decoder, ...) and shows how they are wired, but picks no part numbers and
ignores cost, availability, and fine control details.  Where a real design must be
careful about timing, [Timing hazards](#15-timing-hazards-and-how-the-design-avoids-them)
says so.

This design assumes the **LD/ST opcode swap** from `architecture.md`, now
implemented in `vm.go` and `asm.go`: `LD` is `10qqqqrr` and `ST` is `11qqqqrr`, so
the 2-bit register field `rr` is always in `T[1:0]`, just like `SETr` and the
destination field of `MV`.  That is what keeps the decoding small (see
[Instruction decoding](#4-instruction-register-and-decoding)).

Contents

1. [Conventions](#1-conventions)
2. [The two clocks, and one cycle in four phases](#2-the-two-clocks-and-one-cycle-in-four-phases)
3. [Reusable building blocks](#3-reusable-building-blocks)
4. [Instruction register and decoding](#4-instruction-register-and-decoding)
5. [The data bus D and its eight sources](#5-the-data-bus-d-and-its-eight-sources)
6. [Destination strobes](#6-destination-strobes)
7. [The A register](#7-the-a-register)
8. [The W register (B, H, L)](#8-the-w-register-b-h-l)
9. [The program counter](#9-the-program-counter)
10. [Address bus and RAM](#10-address-bus-and-ram)
11. [I/O expansion ports E, F, G](#11-io-expansion-ports-e-f-g)
12. [Branch logic](#12-branch-logic)
13. [Reset and IPL](#13-reset-and-ipl)
14. [Instruction walk-through](#14-instruction-walk-through)
15. [Timing hazards and how the design avoids them](#15-timing-hazards-and-how-the-design-avoids-them)
16. [Optional DECA/DECW hardware](#16-optional-decadecw-hardware)
17. [Parts inventory](#17-parts-inventory)
18. [Open questions](#18-open-questions)

## Block diagram

```
                       D[7:0]  (the data bus)
   +----+----+----+----+----+----+----+----+----+
   |    |    |    |    |    |    |    |    |    |
   T    A    B    H    L   RAM   E    F    G        (T only reads D; all the others can drive D
   |    |    +----+----+    |                         and read from it)
   |    |         |         |
   |    |       W = B:H:L    |
   |    |        |    |      |
   |    |        |    +------|----------------> PC (parallel-load input, for JMP/BNZ)
   |    |        |           |
   |    +-- A != 0 --> BRANCH_TAKEN --> PC clock/load
   |             |           |
   |             v           v
   |        ADDR[19:0] = one of { PC , W , Q = T[5:2] } ---> RAM address pins
   |
   +--> decode:  SRC mux + 3-to-8  -->  source output enables (A,B,H,L drivers, RAM OE#, port reads)
                 DST mux + 3-to-8  -->  register clocks (A,B,H,L), RAM WE#, port writes

  FETCH, EXECUTE --> strobes FETCH_n, EXEC_n and the PH flag --> everything above
```

## 1. Conventions

* Signal names ending in `_n` are active low.  A "strobe" is an active-low
  pulse: low while a clock is high, returning high on that clock's **falling**
  edge.  The **rising edge of a strobe** is therefore the moment the data is latched,
  and **every register in this design is a rising-edge-triggered register that is
  clocked by a strobe.**
* `D[7:0]` is the single 8-bit data bus.  `ADDR[19:0]` is the RAM address bus
  (the CPU's registers are 24 bits wide but only 20 address lines reach the
  1 MB RAM; the top four are ignored, so addresses wrap, matching `RamMask` in the emulator).
* Boolean expressions such as `isSET & ~T1` are written in true logic; where a
  `DEC3` output is active low, an inverter or an inverted-input gate is implied.
* `T[7:0]` is the opcode register.  `W` means `B:H:L`.  `Q` is the 4-bit
  quick-register field `T[5:2]`.
* Register numbers on the source and destination selectors:
  `0=A 1=B 2=H 3=L 4=M(RAM) 5=E 6=F 7=G`.
* Quick registers need **no hardware**: they are RAM addresses 0-15.

## 2. The two clocks, and one cycle in four phases

Two non-overlapping clocks pulse alternately: **FETCH up, FETCH down, EXECUTE up,
EXECUTE down.**  Rule: *data becomes ready after an UP edge; results are latched on a DOWN edge.*

| Phase | Edge | What happens |
|-------|------|--------------|
| 1 | FETCH up | Address bus is switched to `PC`; RAM drives `D` with the opcode (valid after the RAM's access time). |
| 2 | FETCH down | `T` latches the opcode from `D`.  `PC` increments (it now points at the byte after the opcode). |
| 3 | EXECUTE up | The opcode in `T` has been decoded.  The source decoder enables the one source that will drive `D`; the destination decoder enables the one destination strobe.  `D` settles. |
| 4 | EXECUTE down | Destination strobes rise: the chosen register, RAM location, or port captures `D`.  Counters (`A`, `W`, `PC`) update.  Source drivers turn off. |

* An instruction is exactly one FETCH followed by one EXECUTE.  `SET` instructions
  fetch their immediate byte from `RAM[PC]` *during EXECUTE* (the address bus is switched
  back to `PC`), and increment `PC` again at EXECUTE down.
* The only state inside the machine that remembers which half we are in is the **PH flag**
  (an SR latch: set by EXECUTE up, cleared by FETCH up).  `PH=0` means "fetching",
  `PH=1` means "executing".  It is used wherever a control signal must not change
  right at a clock edge (see the PC and address mux below).
* From the clocks the glue logic makes two active-low strobes that are the base of
  everything else: `FETCH_n` (low while FETCH is high; rises at FETCH down) and
  `EXEC_n` (low while EXECUTE is high; rises at EXECUTE down).

```
          phase 1   2     3   4
FETCH    __/-----\_________________________/-----\___
EXECUTE  ___________________/-----\_________________
PH       ___________________/------------------\_____    (low from FETCH up to EXECUTE up,
                                                          high from EXECUTE up to FETCH up)
```
(Between FETCH down and EXECUTE up there is a small dead time with both clocks low.)

## 3. Reusable building blocks

The CPU is made of a few repeated sub-designs.

### 3.1 REG8: 8-bit register

Eight edge-triggered flip-flops.  Input `DIN[7:0]`, clock `CLK` (rising edge),
outputs `Q[7:0]` always driven.  Used for `T` and as the core of `CNT8`.

### 3.2 TXBUF8: tri-state bus driver

Eight tri-state buffers, input `IN[7:0]`, output enable `OE_n`.  When `OE_n` is high the
outputs float.  Used to put a register on the bus `D`, and to put `PC`, `W`, or `Q` on the
address bus.

### 3.3 INCR8: combinational incrementer

`OUT[7:0] = IN[7:0] + CIN`, with `COUT = CIN AND (IN == $FF)`.  A chain of half adders.
`COUT` is the carry into the next byte.

### 3.4 MUX8: 2-to-1 byte multiplexer

`OUT = SEL ? X : Y`.

### 3.5 CNT8: a latch with an incrementer in front of it  (the main repeated cell)

```
                +-------+
   LOAD[7:0] -->|  MUX8 |--> DIN --> [ REG8 ] --+--> Q[7:0]
         +----->|       |            ^ CLK      |
         |      +---^---+            |          |
         |          | INC            |          |
         |      +---+---+                       |
         +------| INCR8 |<----------------------+
                +---+---+
        CIN ------>-+--> COUT
```

* `INC=0`: on the clock's rising edge the register loads `LOAD`.
* `INC=1`: on the clock's rising edge the register loads `Q + CIN`.
* `CIN=0` makes "increment" a no-op, which is how a byte of a multi-byte counter holds its
  value when no carry arrives, **while still being clocked**.  That removes any per-byte
  clock gating.
* If an off-the-shelf 8-bit counter with synchronous parallel load exists, one such chip
  *is* a `CNT8`.

`CNT8` is used **seven** times: `A`, `B`, `H`, `L`, and the three bytes of `PC`.

### 3.6 REGBUF: register with bus driver

`CNT8` (always-driven `Q`) followed by a `TXBUF8` onto `D`.  Because the `Q` outputs
stay driven, the same register also feeds the incrementer, the zero detector, the
address bus, and the PC's load input without disturbing the bus.  Used for `A`, `B`, `H`, `L`.

### 3.7 DEC3: 3-to-8 decoder

Active-low one-of-eight outputs `Y0_n..Y7_n`, three select inputs, and three enables
(one active high, two active low).  Used for source selection, destination
selection, and decoding the "misc" instruction class.  When its enables include a clock
level, its outputs are strobes.

### 3.8 MUX4x: small 4-to-1 mux for 3 bits

Used to choose, per instruction class, which opcode bits drive the source and destination
selectors (section 4).

## 4. Instruction register and decoding

`T` is a `REG8` whose clock is `FETCH_n`, and whose input is `D`.  It captures the
opcode at FETCH down.

Opcode layout (new decoding; `*` = optional):

```
7 6 5 4 3 2 1 0
0 0 0 0 0 0 0 0   STOP / undefined (acts as a no-op in hardware)
0 0 0 0 0 1 r r   SETr    (r = A,B,H,L)
0 0 0 0 1 0 0 0   INCA          0 0 0 0 1 0 1 0   INCW
0 0 0 0 1 0 0 1   DECA*         0 0 0 0 1 0 1 1   DECW*
0 0 0 0 1 1 x 0   JMP   (x = ignored)
0 0 0 0 1 1 x 1   BNZ   (x = ignored)
0 1 f f f t t t   MV  from fff to ttt
1 0 q q q q r r   LD  r <- Q[qqqq]
1 1 q q q q r r   ST  Q[qqqq] <- r
```

### 4.1 Class decode (3-to-8 decoder "MISC")

For the `00` class, a `DEC3` with select `T[4:2]` and enables `T7, T6, T5` all low gives:

| Output | `T[4:2]` | Meaning |
|--------|----------|---------|
| `Y1` | 001 | `isSET` |
| `Y2` | 010 | INC/DEC group (then `T[1:0]` picks INCA / DECA / INCW / DECW) |
| `Y3` | 011 | `isBRANCH` (`JMP` or `BNZ`) |

`isINCA = Y2 & ~T1 & ~T0` and `isINCW = Y2 & T1 & ~T0`.  Unassigned opcodes in the
class are not decoded, so they are no-ops in hardware.  (The emulator's stricter behavior,
stopping on an undefined opcode, is optional in hardware.)

The branch group `T[7:2] = 000011` (opcodes `$0C`-`$0F`) is **not** decoded any further than
this: `T1` is ignored, and `T0` alone chooses `JMP` (0) or `BNZ` (1).  So

```
isBRANCH = Y3
BRANCH_TAKEN = isBRANCH & (~T0 | A_NONZERO)
```

which costs one inverter, one OR, and one AND.

Two more class signals are needed:

* `DRIVES = T7 | T6 | isSET`: "this instruction moves a byte over `D`" (everything except
  `INCA`, `INCW`, `JMP`, `BNZ`, and no-ops).
* `isMV = ~T7 & T6`.

### 4.2 What the opcode swap buys

`rr` is `T[1:0]` for `SETr`, `LD`, and `ST`, and `ttt[1:0]` for `MV`, so the **destination
decoder's two low select bits are simply `T[1:0]` in every instruction.**  Only the top
select bit needs steering (next two sections).  With the old `10rrqqqq` encoding, `rr`
would have sat in `T[5:4]` for `LD`/`ST` and in `T[1:0]` for `SET`, requiring a 2-bit mux
on the low selector bits as well.  The quick register number `T[5:2]` also feeds the
address bus directly (section 10).

## 5. The data bus D and its eight sources

Exactly one source drives `D` at a time:

| `SRC` | Source | Where it comes from |
|-------|--------|---------------------|
| 0 | A | `TXBUF8` after the A register |
| 1 | B | `TXBUF8` after the B register |
| 2 | H | `TXBUF8` after the H register |
| 3 | L | `TXBUF8` after the L register |
| 4 | M | the RAM chip's output (`OE_n`), at whatever address the address mux selects |
| 5, 6, 7 | E, F, G | external devices on the expansion ports |

### 5.1 Source selection `SRC[2:0]`

A `DEC3` ("SRC decoder") decodes `SRC`.  Its enables are `G1 = EXECUTE` (so no source drives `D`
except during EXECUTE high) and `G2A_n = ~DRIVES` (so `INCA`, `JMP`, `BNZ` etc. drive nothing).

`SRC` depends on the instruction class `T[7:6]`:

| `T[7:6]` | Instruction | `SRC[2]` | `SRC[1]` | `SRC[0]` | Why |
|----------|-------------|----------|----------|----------|-----|
| 00 | `SETr` | 1 | 0 | 0 | immediate byte comes from RAM (M) at `PC` |
| 01 | `MV` | `T5` | `T4` | `T3` | the `fff` field |
| 10 | `LD` | 1 | 0 | 0 | quick register comes from RAM (M) at `Q` |
| 11 | `ST` | 0 | `T1` | `T0` | the register `rr` (A, B, H, or L) |

This is three bits of 4-to-1 mux (`MUX4x`) selected by `T7,T6`.  Notice `SETr`, `LD`, and `MV`-from-M
all select **M**; the address mux (section 10) decides *which* byte of RAM that is.

### 5.2 Where the decoder outputs go

* `Y0_n..Y3_n` : `OE_n` of the `TXBUF8` after A, B, H, L.
* `Y4_n` : one input of the RAM `OE_n` (section 10).
* `Y5_n, Y6_n, Y7_n` : the "read" strobes of ports E, F, G (section 11).

Because the decoder is enabled only by EXECUTE high, all source drivers are off outside
EXECUTE, and the RAM is the only thing driving `D` during FETCH.

## 6. Destination strobes

A second `DEC3` ("DST decoder") decodes `DST[2:0]` into active-low **write strobes**.
Its enables are the same: `G1 = EXECUTE`, `G2A_n = ~DRIVES`.  Each output is low while EXECUTE is
high and **rises at EXECUTE down**, which is the clock edge for the selected destination.

| `T[7:6]` | Instruction | `DST[2]` | `DST[1]` | `DST[0]` | Destination |
|----------|-------------|----------|----------|----------|-------------|
| 00 | `SETr` | 0 | `T1` | `T0` | register `r` |
| 01 | `MV` | `T2` | `T1` | `T0` | the `ttt` field |
| 10 | `LD` | 0 | `T1` | `T0` | register `r` |
| 11 | `ST` | 1 | 0 | 0 | **M** (RAM write) |

* `Y0_n..Y3_n` : clock the A, B, H, L registers (via the OR-with-increment gates in sections 7 and 8).
* `Y4_n` : RAM `WE_n`.  (Rising edge at EXECUTE down is when the RAM stores `D`.)
* `Y5_n..Y7_n` : the "write" strobes of ports E, F, G.

`DST[1:0] = T[1:0]` in every class except `ST`, where it is forced to 0 by two gates.  `DST[2]`
is the single steered bit.

## 7. The A register

`A` is a **REGBUF** whose `CNT8` has:

* `LOAD = D`,
* `INC = isINCA`, `CIN = 1`,
* `CLK_A = Y0_n AND INCA_n`, where `INCA_n = NAND(EXECUTE, isINCA)` is low during EXECUTE
  high for an `INCA` instruction.

So `A` is clocked at EXECUTE down by either a normal write (`SETA`, `LDA`, `MV x,A`) or by `INCA`, and the
mux chooses between `D` and `A+1`.  `A`'s `Q` also goes to the
zero detector (section 12), and through its `TXBUF8` to `D` when `SRC=0`.

## 8. The W register (B, H, L)

`B`, `H`, `L` are three `REGBUF`s.  Each loads from `D`, or increments for `INCW`.  The
carry ripples through the `INCR8` blocks:

```
 L: INC=isINCW  CIN=1                  COUT_L = (L == $FF)
 H: INC=isINCW  CIN=COUT_L             COUT_H = COUT_L AND (H == $FF)
 B: INC=isINCW  CIN=COUT_H
```

* `CLK_B = Y1_n AND INCW_n`, `CLK_H = Y2_n AND INCW_n`, `CLK_L = Y3_n AND INCW_n`, with
  `INCW_n = NAND(EXECUTE, isINCW)`.
* An `INCW` clocks all three bytes at once; because `CIN` is 0 for bytes with no carry,
  those bytes just reload their own value.  `W` wraps at 24 bits.
* `B:H:L` outputs go to: the `W` address driver, the three `PC` load inputs (for `JMP`/`BNZ`), and
  each register's own `TXBUF8`.

## 9. The program counter

`PC` is **three `CNT8`s** (`PC2`, `PC1`, `PC0`), chained exactly like `W`.  Its `LOAD`
inputs are the outputs `B`, `H`, `L`, not `D`, because the only "load" is a taken `JMP` or `BNZ`.

* `INC_PC = ~(PH AND isBRANCH)`: load `W` only for `JMP`/`BNZ` in the execute half; otherwise count.
  The `CIN` chain is `PC0.CIN = 1`, then the ripple as for `W`.
* The `PC` clock combines two strobes:

  `CLK_PC = FETCH_n AND PCX_n`

  where `PCX_n = NAND(EXECUTE, isSET OR BRANCH_TAKEN)` is low during EXECUTE high only
  for the instructions that change `PC` in the execute half (`SET`: count past the immediate;
  `JMP`, or `BNZ` with `A != 0`: load).
* So `PC` changes at **FETCH down** (always: step past the opcode) and at **EXECUTE down**
  (only for `SETr` and a taken `JMP`/`BNZ`).
* The four top bits of `PC` (bits 23-20) count and load but are not connected to the RAM.

## 10. Address bus and RAM

### 10.1 Three sources, three tri-state drivers

`ADDR[19:0]` is driven by exactly one of three groups of `TXBUF8`s:

| Source | Bits | Used by |
|--------|------|---------|
| `PC[19:0]` | 20 | fetching opcodes; fetching a `SET` immediate |
| `W[19:0]` = `B[3:0]:H:L` | 20 | `MV` to or from `M` |
| `Q` | `ADDR[3:0] = T[5:2]`, `ADDR[19:4] = 0` | `LD`, `ST` (quick registers) |

For `Q`, the driver inputs for the upper 16 bits are tied to ground.

Select signals (all derived from `PH`, `T`, and `isSET`, which are stable around the clock edges):

```
PC_ON = ~PH | isSET
Q_ON  =  PH & T7         (LD and ST; for T7=1)
W_ON  = ~PC_ON & ~Q_ON   (default: MV and everything else)
```

Each is the `OE_n` of its driver group (inverted as needed).

### 10.2 RAM control

The RAM is a 1M x 8 static RAM (`CE_n` tied low, `DQ[7:0]` on `D`):

* `RAM_OE_n = AND(Y4_n(SRC), FETCH_n)`: the RAM drives `D` during FETCH high (opcode fetch) **or**
  when the source decoder selects `M` (`MV` from M, `LD`, `SETr`).  Both terms are
  pulses, so the RAM never drives `D` outside a clock pulse.
* `RAM_WE_n = Y4_n(DST)`: low during EXECUTE high for `MV` to M and for `ST`, rising at EXECUTE
  down (the RAM latches `D` on the rising edge).

## 11. I/O expansion ports E, F, G

Each port connector carries `D[7:0]`, a read strobe `RD_n` and a write strobe `WR_n`:

| Port | `RD_n` | `WR_n` |
|------|--------|--------|
| E | `SRC Y5_n` | `DST Y5_n` |
| F | `SRC Y6_n` | `DST Y6_n` |
| G | `SRC Y7_n` | `DST Y7_n` |

* To read the port (`MV E,x`): the device drives `D` while `RD_n` is low (during EXECUTE high).
  `RD_n` is also the device's "byte consumed" signal.
* To write (`MV x,E`): the device captures `D` on the rising edge of `WR_n` (EXECUTE down).
* Nothing on the board is clocked by the ports, so a port can be anything from an
  8-bit latch/buffer pair to a microcontroller.
* A Raspberry Pi Pico-class microcontroller on port `F` can be the "terminal"; on `G` the
  "exit" device.

## 12. Branch logic

`A_NONZERO = OR(A[7:0])` is an 8-input OR (or 8-input NOR plus inverter) on `A`'s
always-driven `Q` outputs.  `BRANCH_TAKEN = isBRANCH & (~T0 | A_NONZERO)`: `JMP` (`T0=0`)
is always taken, `BNZ` (`T0=1`) only if `A != 0`.  Separating the two by one opcode bit
makes `JMP` almost free: no `seta 1` is needed to force a jump.

`JMP` and `BNZ` do nothing else: no `D` source, no destination.  `W` is already sitting in
`B:H:L`; the PC's `LOAD` path from `W` is selected by `INC_PC = 0` and clocked through
`PCX_n` (section 9).  An unconditional jump is `setw; jmp`; a conditional branch is
`setw; bnz` with the condition left in `A`.

## 13. Reset and IPL

* **Reset** clears `PH` and `PC` (and may hold the clocks off).  Registers need no reset.
* **IPL (Initial Program Load)** feeds a program into an empty machine.
  An external controller (for example the Pico) takes over the clocks and the data
  bus, and runs the machine one *pair of bytes* at a time: it drives `D` with the
  opcode during FETCH, and with the second byte of the pair during EXECUTE, while an `IPL`
  signal disables the RAM's output (`RAM_OE_n` is forced high).  The second byte acts as
  "the byte at M or the immediate", so `SETr` gets its immediate that way, and `MV A,M` still
  writes the RAM at `W` (the RAM's `WE_n` and address path are untouched).  The image is just
  `SETB/SETH/SETL/SETA/INCW/MV A,M` pairs, ended by `SETB/H/L start; JMP`, which is what
  `owl-asm -o` writes (see [assembly.md](assembly.md#ipl-output)).  The final `JMP` loads `PC`
  with the start address; the controller then releases the clocks and bus.
* Because `PC` counts at every FETCH, even during IPL, only the **last** IPL step matters
  for the final `PC`: it must be the `JMP`.  (`owl-asm` ends the image with four `JMP`s; the
  first three are for a tidy hex dump, and each reloads the same start address.)

## 14. Instruction walk-through

Every instruction begins with the same FETCH: address bus `= PC`, RAM `OE_n` low, `T <- D` and
`PC <- PC+1` at FETCH down.

| Instruction | Address bus | `D` driven by | EXECUTE-down action |
|-------------|-------------|---------------|---------------------|
| `MV f,t` (neither is M) | (idle: `W`) | register or port `f` | `t` latches `D` |
| `MV M,t` | `W` | RAM | `t` latches `D` |
| `MV f,M` | `W` | register or port `f` | RAM stores `D` |
| `LDr q` | `Q = T[5:2]` | RAM | register `r` latches `D` |
| `STr q` | `Q = T[5:2]` | register `r` | RAM stores `D` |
| `SETr n` | `PC` (now at the immediate) | RAM | register `r` latches `D`; `PC <- PC+1` |
| `INCA` | idle | nobody | `A <- A+1` |
| `INCW` | idle | nobody | `B:H:L <- B:H:L + 1` |
| `JMP` | idle | nobody | `PC <- B:H:L` |
| `BNZ` | idle | nobody | if `A != 0` then `PC <- B:H:L` |
| undefined | idle | nobody | nothing |

## 15. Timing hazards and how the design avoids them

The details that make a design like this work at all (the "control details" are otherwise
left for later):

1. **Registers clock on strobes, so every strobe must be glitch-free.**  A decoder output
   with its enable input held low cannot glitch; the decoders here are enabled by a clock
   level (EXECUTE) that arrives *after* `T`, `PH`, and the `SRC`/`DST` mux outputs have
   settled.  Therefore **a small dead time between FETCH down and EXECUTE up** is required
   (long enough for `T` to latch, the muxes to settle, and the decoders to see stable inputs).
   The dead time also guarantees `D` is never driven by the RAM (FETCH) and a register
   (EXECUTE) at the same time.
2. **Hold time at the capturing edge.**  At EXECUTE down, the destination strobe rises, and
   the source decoder disables its driver.  The strobe path has fewer gates than the
   "decoder -> `OE_n` -> bus" path, so `D` stays valid for a moment after the strobe rises.  If
   needed, delay the source side (or use bus-hold) rather than the capture side.  The same
   argument covers the RAM `WE_n` and the port write strobes.
3. **`T` latches the opcode on the same edge the PC increments.**  The PC's clock-to-output
   delay, plus the address mux, plus the RAM's output-hold time, exceeds `T`'s hold time.
4. **Why `PH` exists.**  `INC_PC` and the address-mux selects must be stable at the PC's
   clock edges.  At FETCH down `T` still holds the *previous* opcode (it changes at that
   very edge), so the PC cannot use `T` alone: if the previous instruction was `JMP` or `BNZ`, `PC` would
   wrongly load instead of count.  `PH` (stable from EXECUTE up through FETCH up) says "this
   is a fetch edge", forcing `INC_PC=1`.
5. **`MV M,M`** enables the RAM's output and its write at the same time (bus contention
   inside the RAM).  Treat `MV M,M` as forbidden (the emulator makes it a harmless no-op); other
   `MV x,x` forms are fine (the register drives `D` and reloads itself).
6. **A floating `D`** between pulses is harmless to the design, but weak pull-downs on `D` make
   unused-bus reads return `$00`.
7. **Speed.**  Each pulse must be long enough for: `T` -> mux -> decoder -> driver -> bus -> register
   setup, or RAM address -> data (access time).  With 74LS/74HC-class parts and a 55 ns RAM, expect
   on the order of 100-150 ns per pulse (an instruction in a few hundred ns, i.e. a clock of a
   few MHz).  This is an estimate, not a measurement.

## 16. Optional DECA/DECW hardware

The decrement instructions are optional (see [cpu.md](cpu.md#optional-instructions-enable-dec)).  If
a build wants them, replace `INCR8` by a block that computes `IN + (dec ? $FF : $00) + inc`
(two inputs to an 8-bit adder, with `B` input wired to the `DEC` control and a carry-in)
in `A`, and borrow/carry chain logic (`COUT` = `IN == $00` when decrementing) in the
`W` chain; decode `T[1:0] = 01` and `11` in the INC/DEC group for the new strobes.  The
baseline design above has none of this, which is the point of leaving them out; the library
decrements by table lookup in `DecRow` (see [library1.md](library1.md)).

## 17. Parts inventory

By building block (counts are for the baseline design; no part numbers):

| Block | Count | Notes |
|-------|-------|-------|
| `CNT8` (MUX8 + INCR8 + REG8) | 7 | `A`, `B`, `H`, `L`, `PC2`, `PC1`, `PC0` |
| `REG8` | 1 | `T` |
| `TXBUF8` to `D` | 4 | A, B, H, L |
| `TXBUF8` for the address bus | about 8 | three sources of 20 bits (`Q` has 4 real bits) |
| `DEC3` | 3 | source, destination, class (`MISC`) |
| `MUX4x` (3-bit 4:1) | 2 | `SRC` and `DST` steering |
| 8-input OR / AND detects | 1 + 2 + 2 | `A != 0`; "byte is `$FF`" for the `W` and `PC` carry chains |
| SR latch | 1 | `PH` |
| Misc. gates | few dozen | strobe merging (`AND`/`NAND`), class decode, address select |
| RAM, 1M x 8 | 1 | |

## 18. Open questions

* Whether the `PH` flag is better replaced by clearing `T` at EXECUTE down, so that stale-`T`
  decodes at FETCH down are harmless.
* The exact dead-time generator for the two clocks.
