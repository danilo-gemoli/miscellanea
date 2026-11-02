# os-tutorial: fork survey + OS development resources

*Compiled 2026-10-01. All repo stats captured that day via the GitHub API.*

---

## TL;DR

1. `cfenollosa/os-tutorial` is **abandoned and disowned by its own author**, who now links a community open letter cataloguing its bugs.
2. **No fork rescues it.** 3644 repos in the network, 156 with more commits than upstream, **zero** add a lesson past `24-el-capitan`.
3. The modern OSDev consensus is that **"write an OS starting from the boot sector" is the wrong first move.** Use a mature bootloader (Limine) and spend the effort on the kernel.

---

# Part 1 — Resources

## The state of the original

The upstream README now opens with:

> ⚠️ *This is an old, abandoned project, with both technical and design issues [listed here](https://github.com/cfenollosa/os-tutorial/issues/269). Please look for more modern and authoritative sources.* ⚠️

Upstream has **149 commits on `master`, code-frozen since 2018-11-03**. The only commits since are README edits (2023-09-19, and 2026-02-04 adding the disclaimer above).

### Issue #269 — the open letter

Written by **lukflug**, co-signed by ~15 active OSDev developers (mintsuki of Limine, the Managarm team, Ironclad, DeanoBurrito, pitust, qookei, and others). Core thesis:

> *Any tutorial starting with the boot sector is problematic, and very hard to get right… They obscure the fact that there are alternative approaches, such as using an existing, mature bootloader, which abstracts away architectural and platform-related minutiae of early initialization, and allows one to easily target both BIOS and UEFI without a large amount of extra effort.*

Concrete defects it documents:

| Lesson | Problem |
|---|---|
| bootloader | Never initializes `ds` or `ss` — **cannot boot on most real hardware** |
| 2 | Bogus claim that another process may clobber `ah` during `int 10h` |
| 4 | `bp`/`sp` described as stack boundaries; `bp` is functionally general-purpose |
| 5 | `'\n'` claimed to be two bytes (it is `0x0A`; CR LF is a DOS/Windows convention) |
| 8 | "32-bit mode" conflated with 32-bit *protected* mode |
| 9 | "First GDT entry must be `0x00`" — contents are ignored, not required to be zero |
| 18 | Claims interrupts are "usually fatal"; invents an ISR/IRQ dichotomy |

Also flagged: BIOS `int 13h` instead of LBA extensions, VGA text mode instead of a linear framebuffer, a libc inside the kernel, a shell inside the kernel, a bump allocator presented as memory management.

Many of these are inherited from the University of Birmingham PDF the tutorial is based on, and have propagated into the many tutorials derived from it.

---

## Understanding the boot path

| Resource | Status | Notes |
|---|---|---|
| **OSDev Wiki** — wiki.osdev.org | active | The reference. Start at *Limine Bare Bones*, not *Bare Bones*. |
| **Blundell, _Writing a Simple OS from Scratch_** | frozen | The Birmingham PDF os-tutorial follows. Historically important; carries all the flaws above; stops mid-interrupts. |
| **_The Little Book About OS Development_** | 2.7k★, 2023-04 | littleosbook.github.io — GRUB-based, cleaner than Blundell. |
| **`0xAX/linux-insides`** | 33.6k★, 2026-09-27 | Walks the **actual Linux kernel** from the reset vector through `start_kernel`. A guided read, not a build-your-own. |

## Building a working OS (the modern path)

Skip writing a bootloader:

- **Limine** — 3.8k★, pushed 2026-09-29. Multiprotocol bootloader; BIOS *and* UEFI. Plus **`limine-c-template`** (2026-09-27): hands you a 64-bit higher-half kernel with framebuffer and memory map already set up.
- **`dreamportdev/Osdev-Notes`** — 1.2k★, pushed 2026-09-18. Free book, explicitly the community's answer to the tutorials criticized in #269. Covers what os-tutorial skips: paging, VMM, scheduling, VFS, userspace.
- **Philipp Oppermann, _Writing an OS in Rust_** — os.phil-opp.com, 17.8k★, pushed 2026-08-07. **Second edition** (first is deprecated), built on the `bootloader` crate rather than GRUB. Chapters: freestanding binary → minimal kernel → VGA text → testing → CPU exceptions → double faults → hardware interrupts → paging intro → paging implementation → heap allocation → allocator designs → async/await. Best-written walkthrough in the genre.
- **`s-matyukevich/raspberry-pi-os`** — 13.9k★, 2024-03. AArch64 bare metal on real hardware, structured like the Linux kernel.
- **`tuhdo/os01`** — 13.7k★, 2024-03. Unusually strong on toolchain, ELF, and linker scripts.

## Reading a complete, correct OS

- **xv6** — `mit-pdos/xv6-riscv`, 10.6k★, pushed 2026-09-26. **MIT 6.1810 is running Fall 2026** (RISC-V); book, source, and nine labs public at pdos.csail.mit.edu/6.828 — utilities, syscalls, page tables, traps, COW, net driver, locks, filesystem, mmap. ~9k lines for a complete Unix. Highest value-per-hour on this list.
- **SerenityOS** — 33.9k★, pushed 2026-10-01. What a serious modern hobby OS looks like.
- **Managarm** — 2.0k★, pushed 2026-09-30. Async microkernel; several #269 co-signers work on it.

## Theory

- **OSTEP** (Arpaci-Dusseau) — free, the standard concepts text.
- **Tanenbaum, _Operating Systems: Design and Implementation_** — theory welded to the full Minix source tree.

## Note on career direction

Hobby OS development and Linux kernel work are nearly disjoint skill sets; the former builds little credibility toward the latter. If the aim is kernel work rather than curiosity, the path is **xv6 → linux-insides → Bootlin's free training material → actual upstream patches**, skipping the boot-sector material entirely.

---

# Part 2 — Fork survey

## Enumerating the network

GitHub advertises **3552** direct forks. Reachable:

| Method | gen-1 forks |
|---|---|
| REST `/forks --paginate` | 3397 |
| GraphQL `forks(orderBy: PUSHED_AT)` | 3303 |
| **union** | **3397** |

GraphQL's result is a **strict subset** — it silently dropped 94 nodes across 34 pages, almost certainly pagination drift from ordering on a mutable field. **Do not deep-paginate GraphQL on `orderBy: PUSHED_AT`.**

Neither reaches 3552; the ~155 gap is deleted/privatized repos and suspended owners. That counter does not decrement.

Full recursive walk, terminating at depth 3:

```
gen-1:  3397   gen-2:  242   gen-3:  5   →  3644 nodes total
```

**Use REST to enumerate, GraphQL to enrich.** One GraphQL query per 100 forks returns `defaultBranchRef.target.history.totalCount`, so commit counts come back in ~34 queries instead of 3397 REST `compare` calls. Full walk: ~6 minutes.

## Findings

- **78%** of the network (2767 / 3545) has no commit since 2020-01-01.
- **156** repos have more commits than upstream's 149.
- **Zero** add a lesson past `24-el-capitan`. I checked top-level directories for all 156; the only extras are scratch dirs (`paraporo`'s `98-format`/`99-sandbox`, `yukinakanaka`'s `99-c/struct.c`).
- The high-commit forks are people *doing* the tutorial, not extending it.

### Most divergent direct forks

```
kEviN1H/OS-Tutorial       198 commits  2019   same 25 lesson dirs
GitMeGet/os-tutorial      189 commits  2021   branch myOS — flattened to boot/cpu/drivers/kernel
XinShuoWang/os-tutorial   187 commits  2021   + references/
FifthAI/os-tutorial       180 commits  2020   + 00-notebook/
```

### Ahead of upstream *and* active since 2026-02-04

`igaozp` (151), `MessiOfReversing/Study-os-tutorial` (160), `djb0709` (152), `PrakritiS1` (150), `bhanugoudm041` (150), `alexwangziqiao` (150), `Butyss` (150) — all personal exercise work.

### The one fork worth knowing about

The obvious pick by stars is **`ruiers/os-tutorial-cn`** (746★) — and it is half-finished. It translates lessons **00–06** only; 07 onward is untranslated English.

Its own fork **`MHYCWasTaken/better-os-tutorial-cn`** (2★, 250 commits, **94 ahead / 0 behind** ruiers) translates **00–17** into actual prose, not just directory names, and builds it as a Jekyll site. Lessons 18–24 remain English in both.

Verified by content, not metadata — `docs/07-读取磁盘/content.md` in the MHYC fork is genuine Chinese prose where ruiers' `07-bootsector-disk/README.md` is still English.

**This fork is invisible to the `/forks` listing** — it is only reachable by recursing into forks-of-forks.

## Caveat

All of the above reads **default branches only**. `GitMeGet`'s real work lives on `myOS` and surfaced only because that is their default branch. Work parked on a non-default branch elsewhere would not appear.

## Artifacts

```
/tmp/forkscan.py      GraphQL paginator (owner, name, outfile)
/tmp/gen2.py          recursion driver for generation 2
/tmp/forks.tsv        REST gen-1 enumeration (3397 rows)
/tmp/forks_l1.json    GraphQL gen-1 with commit counts (3303)
/tmp/forks_l2.json    generation 2 (242)
```
