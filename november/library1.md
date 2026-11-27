# Standard Library 1 (`lib1.owl`)

[lib1.owl](../lib1.owl) is the "first pass at a standard library" for
ABhL assembly: a set of quick-register names and **macros** that build
common operations out of the few CPU instructions ([cpu.md](cpu.md)).
It contains no data and no code of its own; nothing is emitted until a
macro is used.  The macro mechanism is explained in [assembly.md](assembly.md#macros).

Its lookup tables come from a companion file, [lib2.owl](../lib2.owl)
(`AddBank`, `CarrySub1Bank`, `LessThanBank`, ...), so programs using the
arithmetic macros must assemble `lib2.owl` too:

```
go run owl-asm/owl-asm.go -o prog.ipl prog.owl lib1.owl lib2.owl
```

## Conventions

* **Quick registers.**  `Q0`-`Q15` are RAM `$0`-`$F`, directly reachable by
  `lda/ldb/ldh/ldl` and `sta/stb/sth/stl`.  `lib1.owl` defines
  `q0 ... q15` as `equ 0 ... 15` (lowercase, case-sensitive) so
  that code reads `lda q3` rather than `lda 3`.
* **Multi-byte values are big-endian**: the most significant byte is
  in the lowest-numbered quick register / lowest address.
* **Clobbers.**  Most macros overwrite `W` (`B:H:L`) and `A`; the
  `Clobbers W` notes in the source say so.  Quick registers are never
  touched unless named as an output (exception: `add1m` uses `q0` as a temporary).
* **Macro argument rule.**  Arguments are pasted textually into expressions
  like `_q_+1`; because the assembler has no operator chaining, pass a
  simple name or number for a quick register, not a compound expression.
* Names beginning with `_` and ending with `_` are the macros' formal
  parameters.

## Quick register names

`q0`-`q15`: `equ 0`-`equ 15`.

## Register-pair and address macros

| Macro | Expands to | Effect |
|-------|-----------|--------|
| `setw addr` | `setb b(addr); seth h(addr); setl l(addr)` | `W = addr` (24-bit constant or label). Clobbers `B`,`H`,`L`. |
| `sthl q` | `sth q+0; stl q+1` | Save `H:L` in quick `q`, `q+1`. |
| `ldhl q` | `ldh q+0; ldl q+1` | Load `H:L` from `q`, `q+1`. |
| `stw q` | `stb q; sth q+1; stl q+2` | Save all of `W` in `q`..`q+2`. |
| `ldw q` | `ldb q; ldh q+1; ldl q+2` | Load all of `W` from `q`..`q+2`. |

`setw` is the workhorse: nearly every macro starts by pointing `W` at an
address.  `stw`/`ldw` (3 quick regs) let you save a pointer and come back to it.
`ldw` takes a *quick-register number*, not an address or label.

## Control flow

| Macro | Expands to | Effect |
|-------|-----------|--------|
| `jump dest` | `setw dest; jmp` | Unconditional jump.  Clobbers `W` only (`A` is preserved). |
| `dec1a` | `setb RowsBank; seth DecRow; mv a,l; mv m,a` | `A = A - 1` (mod 256) by table lookup, with no `DECA`.  Clobbers `W`; `A` is the result. |
| `decrement1q_bnz q, dest` | `lda q; dec1a; sta q; setw dest; bnz` | Decrement the byte in quick `q`, then branch to `dest` if the **new value is not zero**. |
| `decrement1m_bnz addr, dest` | `fetch1a addr; dec1a; store1a addr; setw dest; bnz` | Same for a byte in memory. |

Both use `dec1a` (below), a table lookup in `DecRow` from `lib2.owl`, so they do **not**
need the optional `DECA` instruction or `--enable-dec`.  (They do need `lib2.owl`.)

These two are the loop-counter idiom: use them at the bottom of a loop
to repeat until the counter reaches zero.

Remember that `bnz` branches when `A` is **not** zero, so these macros branch
back while the counter is still nonzero, and fall through when it reaches zero.

## Memory load/store macros

All clobber `W` (and `A`).  `addr` is any 24-bit address expression;
`q` is a quick register number.  Multi-byte forms use consecutive
addresses / quick registers, most significant byte first, stepping
with `incw`.

| Macro | Effect |
|-------|--------|
| `fetch1a addr` | `A = ram[addr]` |
| `store1a addr` | `ram[addr] = A` |
| `fetch1q q, addr` | `Q[q] = ram[addr]` |
| `store1q q, addr` | `ram[addr] = Q[q]` (via `A`) |
| `fetch2q q, addr` | `Q[q],Q[q+1] = ram[addr], ram[addr+1]` |
| `store2q q, addr` | `ram[addr], ram[addr+1] = Q[q],Q[q+1]` |
| `fetch3q q, addr` | 3 bytes from memory into `Q[q..q+2]` |
| `store3q q, addr` | 3 bytes from `Q[q..q+2]` to memory |
| `increment1m addr` | `ram[addr] += 1` (8-bit wrap) |

Pattern example (`fetch2q`):

```
setw addr
mv   m,a     ; A = ram[addr]
sta  q       ; Q[q] = A
incw
mv   m,a
sta  q+1
```

## Arithmetic macros (table lookups)

The CPU has no adder; these use the tables from `lib2.owl`.  The core trick
is to use two bytes as the `H` and `L` index into a bank so that the byte at
`B:H:L` is the answer:

```
setb AddBank
ldh  x          ; H = operand 1
ldl  y          ; L = operand 2
mv   m,a        ; A = (x + y) & 255
```

`CarrySub1Bank` holds `((H+L)>>8) - 1`, i.e. **0 if the sum carried, 255 if it
did not**, so that a `bnz` skips the carry-propagation code in the no-carry case.

### `add1m x, y, z`

Adds the bytes at memory addresses `x` and `y` and stores the 8-bit sum at `z`
(carry discarded).  Fetches `x` into `q0`, fetches `y` into `A`, moves it to `L`,
and then looks up `AddBank:q0:L`.  Clobbers `q0`, `A`, `W`.

### `add2qqq x, y, z`

Adds the 16-bit big-endian numbers in quick registers `x:x+1` and
`y:y+1`, leaving the 16-bit sum in `z:z+1`.

1. Add the high bytes via `AddBank` into `z+0`, then the low bytes into `z+1`.
2. Switch `B` to `CarrySub1Bank` (`H:L` still hold the low bytes) and read `M`:
   `A` becomes 0 on carry, 255 on no carry.
3. `setw @SkipIfNoCarry; bnz` skips the fix-up if there was no carry.
4. Otherwise increment the high sum byte `z+0`.

The carry out of the high byte is discarded (result mod 65536).
Clobbers `A`, `W`.  It uses a macro-local label (`@SkipIfNoCarry`) so it can be used any
number of times.

> [!NOTE]
> An earlier version of this macro applied the carry by doing `incw` on the pair
> `z+0:z+1`, which adds 1 to the *low* byte instead of the high byte.
> It was corrected (the old result for `$8dca + $f1de` was `$7ea9` instead of `$7fa8`).

### `add3qqq x, y, z`

Adds 3-byte big-endian numbers `x:x+1:x+2 + y:y+1:y+2 -> z:z+1:z+2` (mod 2^24).
It needs no temporary quick registers.

1. Add the most significant bytes into `z+0`.
2. Add the middle bytes into `z+1`; if that carried, increment `z+0`.
3. Add the least significant bytes into `z+2`; if that carried, increment the
   16-bit pair `z+0:z+1` with `incw` (the increment ripples into `z+0` as needed).

Clobbers `A`, `W`.  (An earlier version did not assemble: it contained a stray `:`
where a `;` comment was intended, and used `Q15` where only `q15` is defined.  It
has been rewritten without the temporary.)

### `lt2qqq x, y, z`

Unsigned 16-bit comparison: stores `0` or `1` in `z:z+1` (`z+0` is `0`, `z+1` is
the answer) according to whether `x:x+1 < y:y+1`.

1. `LessThanBank`: if the high bytes satisfy `x0 < y0`, the answer is 1.
2. `EqualBank`: if `x0 == y0`, compare the low bytes with `LessThanBank`
   (`x1 < y1` gives 1); otherwise the answer is 0.

Uses the macro-local labels `@ReturnZero`, `@ReturnOne`, `@TryLSB`, and `@End`.
Clobbers `A`, `W`.  (An earlier version used the nonexistent opcode `jnz`, `ldw @label`
where `setw @label` was needed, and an unlabeled `jump ReturnZero`.)

## Subtraction, comparisons, and 16-bit tests

These were added for the `cflat` compiler ([../cflat/cflat.go](../cflat/cflat.go)), which
generates `sub2qqq`, `lt2qqq`, `gt2qqq`, `ge2qqq`, `le2qqq`, `eq2qqq`, `ne2qqq`, and `jz16q`
for `-`, `<`, `>`, `>=`, `<=`, `==`, `!=`, `if`, and `while`.  All treat the 16-bit numbers
in `x:x+1`, `y:y+1` as unsigned, and all clobber `A` and `W`.

| Macro | Effect | Tables |
|-------|--------|--------|
| `sub2qqq x, y, z` | `z:z+1 = x:x+1 - y:y+1` (mod 65536) | `SubBank`, `LessThanBank` |
| `gt2qqq x, y, z` | `z+1 = (x > y)`, `z+0 = 0` | `LessThanBank` |
| `ge2qqq x, y, z` | `z+1 = (x >= y)` | `LessThanBank`, `EqualBank` |
| `le2qqq x, y, z` | `z+1 = (x <= y)` | `LessThanBank`, `EqualBank` |
| `eq2qqq x, y, z` | `z+1 = (x == y)` | `EqualBank`, `AndBank` |
| `ne2qqq x, y, z` | `z+1 = (x != y)` | `EqualBank`, `AndBank` |
| `not1a` | `A = (A == 0) ? 1 : 0` | `EqualBank` |
| `jz16q q, dest` | jump to `dest` if the 16-bit number in `q:q+1` is zero | none |

`sub2qqq` subtracts the bytes with `SubBank` (`_H_ - _L_`), then takes the borrow of the low
bytes from `LessThanBank` (1 if `x.lsb < y.lsb`) and subtracts it from the high byte with
`SubBank` again, so it has no branches.  `eq2qqq` and `ne2qqq` use `qz+1` as a temporary, so
`qz` may be the same as `qx` or `qy` but must not partly overlap them.  `lt2qqq` (above) is the basis
of `gt`, `ge`, and `le` (swapping operands, or inverting the result with `not1a`).

`SubBank` is a bank in `lib2.owl` (`BANK (_H_-_L_)`, added for `sub2qqq`).

## Summary of status

All the macros assemble and work.  `q0`-`q15` and the macros are exercised
by [lib1_test.go](../lib1_test.go), which assembles `lib1.owl` and `lib2.owl`, runs
`add1m`, `add2qqq`, `add3qqq`, `lt2qqq`, the new subtraction and comparison macros,
`jz16q`, `not1a`, and `stw`/`ldw` in the emulator on edge cases and thousands of
randomized inputs, and checks the results.  Run it with `go test .`.

| Macros | Needs `lib2.owl` tables |
|--------|-------------------------|
| `setw`, `sthl`, `ldhl`, `stw`, `ldw`, `jump` | no |
| `dec1a`, `decrement1q_bnz`, `decrement1m_bnz` | `DecRow` (in `RowsBank`) |
| `fetch1a/store1a`, `fetch1q/store1q`, `fetch2q/store2q`, `fetch3q/store3q`, `increment1m` | no |
| `add1m`, `add2qqq`, `add3qqq` | `AddBank` (and `CarrySub1Bank` for the 2 and 3 byte forms) |
| `sub2qqq`, `gt2qqq`, `ge2qqq`, `le2qqq`, `eq2qqq`, `ne2qqq`, `not1a` | see the table above |
| `lt2qqq` | `LessThanBank`, `EqualBank` |

The `lib2.owl` banks are numbered by the assembler, and a label like `AddBank`
is the bank number (see [assembly.md](assembly.md#lookup-tables-row-and-bank)), so
`setb AddBank` selects the right bank.
