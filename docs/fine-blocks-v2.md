# Fine-blocks v2 — structural pattern taxonomy

## Why a redesign

The current fine-blocks font enumerates **all 2^15 = 32,768 binary
patterns** of a 3×5 sub-pixel grid. An empirical analysis against a
10-image test corpus (NASA photographs + synthetic checker, ~67K
rendered cells) revealed:

- **74% of patterns are never used** on real images — 24,255 of the
  32,768 codepoints are wasted on random bit arrangements the
  encoder's k-means never produces.
- **98.4% of cells fall into three structural classes**: uniform
  (14%), single-island (73%), or two-island (11%).
- **The 5% highest-residual cells** (where the 2-colour fit leaves
  the most visible error) are the ones where better glyphs would
  help most — but can't help, because the current font has no
  better options to pick from.

The exhaustive bit-mask approach was a reasonable starting point
(no structural assumptions, let the encoder pick). Empirically it
leaves most of the glyph budget unused and doesn't provide
higher-fidelity alternatives where they would actually help.

Fine-blocks v2 trades exhaustive bit-mask enumeration for **a
structural grammar**: glyphs parameterised by the geometric
primitives real images actually compose from. Same SFNT budget,
substantially more useful coverage.

## Core insight: pattern ≡ (class, parameters, contrast variant)

Treat every cell as one of three structural classes, up to fg/bg
swap:

- **Class 0 (uniform / gradient)**: no internal boundary. The cell
  is a single colour, optionally with a gradient across it.
- **Class 1 (one island)**: a single connected region of one
  colour, surrounded by the other. The region may touch 0, 1, 2,
  3, or 4 cell edges. Covers everything previously labelled
  edge-path, edge-corner, and interior island.
- **Class 2 (two islands)**: two connected regions. Covers cells
  where a thin bar or stripe separates the cell into halves, or
  where two distinct features appear against a common background.

Cells with three or more effective islands (~1.5% of observed
cells) are rare enough to keep as a 3×5 binary-pattern fallback
set, covering just the ~250 distinct patterns that occur.

### The fg/bg swap observation

A pattern and its bitwise inverse render the same visual structure,
with fg/bg swapped. The encoder already exploits this: after
clustering, fg and bg are assigned by brightness. So counting "on"
components alone misses structure — a cell like `0x7e3f` (three
bottom rows on with one off-pixel in the middle) has 1 on-component
and 2 off-components. It's functionally one island of bg colour,
not two islands of fg colour.

The correct classification is **min(on_components, off_components)**,
which reduces all the observed cells into the three-class taxonomy
above.

## Spatial grid

The current 3×5 grid has 15 sub-pixels and produces near-square
sub-cells at a typical 2:1 terminal cell aspect. Moving to a
structural parameterisation decouples glyph count from grid
resolution — the grid is used to *parameterise* the geometric
primitives, not to enumerate them.

**Proposed grid: 4×6 sub-pixels** (24 sub-pixels, ~1:1 aspect).
Rationale:

- Provides finer spatial quantisation for class 1 and class 2
  shapes (8 distinct positions per edge instead of 3 or 5).
- Near-square sub-cells at terminal aspect so diagonal edges don't
  look skewed.
- Keeps sub-pixel size large enough (each sub-pixel ~3-5 output
  pixels at typical font size) to render visibly as a feature.
- The binary-pattern fallback for class 3+ would be 3×5 or 4×6
  (the latter gives 16M patterns, untenable to enumerate — use
  3×5 binary for the fallback regardless of primary grid).

## Budget

Hard limits:

- **SFNT max glyphs**: 65,535.
- **Base font (DejaVu Sans Mono regular)**: ~3,300 glyphs preserved.
- **Safety reserve**: ~5,000 glyphs for future growth.
- **Available for fine-blocks v2 patterns**: **~57,000 glyphs**.

### Glyph allocation — minimal viable first font

Phase 1 is a minimal viable font that tests the full pipeline:
generation, installation, encoder fitting. Scale-up happens after
the pipeline is proven.

| Class | Parameterisation | Glyphs |
|-------|------------------|--------|
| 0: uniform + gradients | 1 uniform + 8 directions × 8 spans | ~65 |
| 1: single island | ~1,500 structural shapes, no contrast variants | 1,500 |
| 2: two islands | ~500 common configurations | 500 |
| 3+: binary fallback | observed 3×5 3+-island patterns | ~250 |
| **Subtotal structural** | | **~2,315** |
| Base font | — | 3,300 |
| **Phase 1 total** | | **~5,615** |

Phase 1 uses <10% of the SFNT budget. If rendering quality is
demonstrably on par with or better than current fine-blocks, we
scale up to phase 2.

### Glyph allocation — phase 2 (scaled-up)

If phase 1 proves the encoder can fit structural primitives well
and the quality story is positive, phase 2 adds contrast variants
and finer parameterisation.

| Class | Parameterisation | Glyphs |
|-------|------------------|--------|
| 0: uniform + gradients | 1 uniform + 4 profiles × 8 dirs × 8 spans × 8 coverages | ~1,000 |
| 1: single island | ~1,500 shapes × 4 contrast × 4 density | ~24,000 |
| 2: two islands | ~1,000 configs × 4 contrast × 4 density | ~16,000 |
| 3+: binary fallback | same as phase 1 | ~1,000 |
| Per-sub-pixel PSF variants (for top patterns) | ~5,000 | ~5,000 |
| **Subtotal structural** | | **~47,000** |
| Base font | — | 3,300 |
| Reserve | — | 5,000 |
| **Phase 2 total** | | **~55,300** |

Phase 2 uses ~85% of the SFNT budget. Leaves genuine headroom for
later additions without hitting the cap.

## Parameter spaces per class

### Class 0 — uniform / gradient

- **Uniform**: 1 glyph (all-on, rendered as pure fg; encoder
  collapses to fg=bg when cell is truly uniform).
- **Gradient direction**: 8 (axis-aligned + 4 diagonals) × 2
  orientations. By fg/bg symmetry, 8 canonical directions suffice.
- **Gradient span**: start and end positions within the cell,
  quantised to a 4×4 grid = 16 options.
- **Gradient profile**: linear, soft-S, hard-step. 3 options.
- **Coverage level** (for phase 2 intermediate-density variants):
  8 levels. Optional in phase 1.

Phase 1 count: 1 + 8 × 8 = 65.
Phase 2 count: 1 + 8 × 16 × 3 × 8 ≈ 1,000.

### Class 1 — single island

A single connected region, parameterised by:

- **Edge-touch topology**: which of {top, right, bottom, left}
  edges the island touches. 2^4 = 16 topologies, of which ~12 are
  structurally distinct (some redundant under rotation).
- **Position on each touched edge**: where along the edge the
  island meets it. Quantised to 6–8 positions per edge at 4×6 grid.
- **Shape**: convex blob, concave blob, stripe, wedge, crescent.
  Probably 4–8 shape primitives per topology.
- **Size**: 4 levels (tiny, small, medium, large) for interior
  islands. Not independent of topology for edge-touching shapes.

Phase 1 count: 12 topologies × ~125 (position+shape combos) ≈ 1,500.
Phase 2 count: above × 4 contrast × 4 density = 24,000.

### Class 2 — two islands

Each island parameterised as in class 1 but with a **reduced
shape vocabulary** (say 8 common shapes per island, not 30+)
plus a configuration-between-islands parameter:

- **Island A topology + shape**: 8 options
- **Island B topology + shape**: 8 options
- **Relative configuration**: side-by-side-H, stacked-V,
  diagonal-\, diagonal-/, nested, separated-by-gap, gap-direction,
  etc. ~8 configurations.

Phase 1 count: 8 × 8 × 8 ≈ 500.
Phase 2 count: above × 4 contrast × 4 density = 16,000.

### Class 3+ — binary fallback

Keep as 3×5 binary patterns, exactly matching current fine-blocks
encoding for 3+-island cases. Observed distinct patterns in our
corpus: 246. Budget 1,000 for safety.

## Encoder flow

Given a cell's 4×6 sub-pixel samples, the encoder decides which
class fits best by trying each in order and picking the lowest
perceptual residual:

```
def encode_cell(sub_pixels):
    candidates = []
    
    # Class 0: try fitting uniform + each gradient template
    c0_glyph, c0_fg, c0_bg, c0_residual = best_class_0(sub_pixels)
    candidates.append(('0', c0_glyph, c0_fg, c0_bg, c0_residual))
    
    # Class 1: fit a single island (find optimal contour)
    c1_glyph, c1_fg, c1_bg, c1_residual = best_class_1(sub_pixels)
    candidates.append(('1', c1_glyph, c1_fg, c1_bg, c1_residual))
    
    # Class 2: fit two islands (more expensive; only if class 0/1 residual is high)
    if min(c0_residual, c1_residual) > THRESHOLD:
        c2_glyph, c2_fg, c2_bg, c2_residual = best_class_2(sub_pixels)
        candidates.append(('2', c2_glyph, c2_fg, c2_bg, c2_residual))
    
    # Class 3+: only as last resort when the cell has 3+ genuine components
    # (rare; detected by k-means-on-subpixels having 3+ tight clusters)
    if has_3plus_components(sub_pixels):
        c3_glyph, c3_fg, c3_bg, c3_residual = best_class_3(sub_pixels)
        candidates.append(('3', c3_glyph, c3_fg, c3_bg, c3_residual))
    
    # Pick the class with the lowest residual.
    return min(candidates, key=lambda c: c[4])
```

Key subtleties:

- **Class 1 fitting** is geometric, not combinatorial. The algorithm
  is: 2-cluster the sub-pixels by colour (like current k-means),
  then fit the best-matching island *shape* to the "on" cluster's
  spatial mask. Island shape params are quantised to the nearest
  available glyph.
- **Class 2 fitting** considers 3-cluster splits of the sub-pixels.
  Expensive — only run when class 0/1 have high residual.
- **Fallback to class 3** triggers rarely; the existence of 3+
  tight colour clusters in a cell suggests a textured region that
  genuinely needs richer spatial encoding.

## PUA codepoint ranges

Unicode Plane 17 does not exist (PUA-B ends at U+10FFFD). v2 must
share the PUA-B plane with v1. v1 uses 0x100000..0x10803B; v2
starts above v1 at **`v2_base = 0x108100`**:

| Codepoint range | Class | Size |
|-----------------|-------|------|
| `v2_base + 0x0000..0x003F` | Class 0 (uniform + gradients) | 65 in phase 1, up to 1,000 in phase 2 |
| `v2_base + 0x0040..0x0FFF` | Reserve (phase 2 class 0 expansion) | 3,968 |
| `v2_base + 0x1000..0x16DF` | Class 1 (phase 1) | 1,500 |
| `v2_base + 0x1700..0x4FFF` | Class 1 (phase 2 expansion) | 15,104 |
| `v2_base + 0x5000..0x51F3` | Class 2 (phase 1) | 500 |
| `v2_base + 0x5200..0x7FFF` | Class 2 (phase 2 expansion) | 11,776 |

This gives each class room to grow without renumbering. Phase 1
codepoints are stable; phase 2 expansion just fills in reserved
ranges.

v1 and v2 are separate TTF files (different family names: "Scroll"
vs "ScrollV2"), loaded independently. Either can be installed;
switching happens via `SCROLL_IMG_PROTO`.

## Migration and coexistence

Fine-blocks v2 lives in a **distinct codepoint range** from
fine-blocks v1 — e.g. v1 uses `0x100000..0x107FFF` (observed
patterns) and v2 uses `0x110000..`. Both fonts can coexist.

Scroll's encoder is switchable via `SCROLL_IMG_PROTO`:

- `fineblocks` → v1 binary patterns (current behaviour)
- `fineblocksv2` → v2 structural patterns (new)

This lets us A/B test on live images during development without
committing to replacing the v1 pipeline, and gives users a way to
fall back if v2 regresses on some content.

When v2 is proven better across the test corpus and tuning is
stable, v2 becomes the new default. v1 stays available as a
compatibility mode.

## What we're not doing (explicit non-goals)

- **Not** going past 2 colours per cell. The 2-colour fg/bg limit
  is preserved; only spatial encoding changes. Breaking the
  2-colour limit (via combining marks or multi-cell ligatures)
  was explored and parked — see F3 discussion below.
- **Not** replacing v1 glyphs in place. v2 is additive. v1 stays
  working; switching is an opt-in encoder choice.
- **Not** chasing resolution beyond the grid size where sub-pixels
  start being smaller than output pixels — that's where the gains
  disappear into rasterizer AA and cost more than they deliver.
- **Not** using halftone dot-cluster density for intensity
  modulation — empirically produces visible dot speckle at
  terminal font sizes. Intermediate density in v2 comes from
  micro-dot fields at output-pixel scale (the B2 prototype
  result), not from halftone.

## F1, F2, F3, F4 references (prior exploration)

During the v2 design process several other directions were
evaluated and parked. Captured here to save re-exploration:

- **F1 (boundary-feathered font variants)**: per-pattern variants
  with softened edges for smooth-gradient cells. Parked because
  glyph budget for the original all-pairs design is untenable;
  v2's structural approach subsumes the motivation via contrast/
  density variants.
- **F2 (pre-encoder Gaussian / bilateral filtering)**: tried and
  rejected — either lost detail (Gaussian) or worked only on
  narrow content ranges (bilateral). v2 doesn't filter samples.
- **F3 (multi-glyph stacking via combining marks / ZWJ / CGJ)**:
  prototype tested — combining marks work on gnome-terminal but
  not on Termux for block characters. Cross-terminal-fragile;
  parked.
- **F4 (post-encoder cross-cell colour nudging)**: not prototyped.
  Potential smoothing step layered on top of v2 after encoder
  picks each cell; could still be added without structural
  changes.

## Phased delivery

### Phase 0 — design (this doc)
Done.

### Phase 1 — minimal viable v2
- Patcher: generate the ~2,315 structural glyphs (classes 0, 1,
  2, 3+).
- Encoder: implement `fineblocksv2` protocol with structural
  fitting. Reuse perceptual-distance metric from v1.
- Comparison harness: render same test corpus with v1 and v2,
  measure per-cell residual, produce side-by-side image for
  visual review.

Estimate: ~1 week focused work for patcher + encoder, plus ~3-5
days tuning. Call it **2 weeks elapsed** at a realistic pace.

### Phase 2 — scale up
- Add contrast and density variants to classes 1 and 2.
- Add phase-2 class 0 gradient set.
- Tune encoder thresholds empirically against a broader corpus.

Estimate: **1-2 weeks elapsed**.

### Phase 3 — polish
- Expand test corpus beyond current 10 images (diagrams,
  screenshots, charts, portraits).
- Iterate on classes where v2 underperforms v1 on some content.
- Write up findings, document user-facing changes.

Estimate: **ongoing**.

## Open questions

1. **Grid size**: 4×6 vs 5×6 vs something else. Tied to sub-pixel
   rendering quality at typical font sizes. Defer until after
   phase 1 proves the general approach; don't optimise prematurely.
2. **Class 1 shape vocabulary**: what are the 4-8 shape primitives
   that matter for "island shape"? Should be informed by
   visualising the top-N class 1 patterns from the corpus, not
   picked abstractly.
3. **Encoder efficiency**: class 2 fitting is 3-cluster k-means
   which is more expensive than current 2-cluster. Need to measure
   and decide whether the fitting needs optimisation.
4. **Expanded corpus**: current corpus is 10 NASA images + 1
   synthetic. Before phase 2, add diagrams, screenshots, UI shots,
   text-heavy images. These likely stress class 2+ more and class 0
   less than photos.

## Phase 1 decision space

Phase 1 involves several implementation choices with real
tradeoffs. Rather than deciding all of them upfront, this section
documents the options, records a default, and will be updated with
empirical results after phase 1 runs.

### D1: Shape-to-glyph representation

How does the encoder know each v2 glyph's geometric shape?

- **(i) Patcher emits Go codegen** (`v2_patterns.go`) with a
  mask table alongside the TTF. Encoder imports the table and
  does direct mask matching. Pros: clean, source-controlled, no
  runtime I/O. Cons: adds a codegen step to the build.
- **(ii) Shape parameters encoded in codepoint offset** — e.g.
  codepoint = `base + topology << N + position_x << M + ...`.
  Encoder computes parameters from codepoint directly. Pros: no
  table. Cons: rigid; adding shapes requires encoding scheme
  changes. Parameters must fit in a fixed scheme.
- **(iii) Separate data file** (JSON / binary blob) shipped with
  the font. Encoder loads at startup. Pros: flexible format.
  Cons: runtime I/O, packaging complexity.

**Default choice for phase 1: (i)** — Go codegen. Standard
pattern in the ecosystem, straightforward to implement, and the
shape vocabulary changes frequently during early iteration so
having it source-controlled matters.

### D2: Fit strategy

How does the encoder pick the best v2 glyph for a given cell?

- **(a) Nearest-mask match on k-means output**. Run k-means at
  the v2 grid resolution to assign on/off to each sub-pixel,
  then search the v2 vocabulary for the mask with minimum Hamming
  distance. Pros: simple, fast. Cons: Hamming is not a perceptual
  metric; could miss visually better fits if they happen to have
  different bit positions.
- **(b) Residual-minimizing search**. For each candidate v2
  glyph, compute the full rendered-cell residual (sub-pixel
  error after rendering the glyph with optimal fg/bg). Pick
  lowest residual. Pros: directly optimises for quality. Cons:
  N× slower (N = vocabulary size; ~1,500 candidates at phase 1).
- **(c) Coarse-to-fine**. First classify (0/1/2/3+), then only
  search that class's vocabulary. Pros: faster than (b). Cons:
  classification can misroute cells near class boundaries.

**Default choice for phase 1: (a)** — nearest-mask Hamming
match. Fastest path to a measurable comparison. If residuals
regress vs v1, try (c), and only go to (b) if still bad.

### D3: Grid resolution

- **(α) 3×5 (15 sub-pixels)** — same as v1. Keeps the encoder's
  sampling logic unchanged; only the glyph set changes.
- **(β) 4×6 (24 sub-pixels)** — finer spatial quantisation,
  near-square sub-cells. Doubles sampling work but resolves the
  current "sub-pixel too coarse" complaints.
- **(γ) 5×6 or 5×7** — even finer. Sub-pixels approach output-
  pixel size at typical font rendering; diminishing returns.

**Default choice for phase 1: (α) 3×5** — minimises encoder
changes so we isolate the taxonomy question from the grid
question. If phase 1 shows v2 improves quality at 3×5, phase 2
can A/B test (β)/(γ) as a separate change.

### D4: Class 1 shape vocabulary generation

- **(p) Procedural parametric**. Generate shapes by sweeping
  geometric templates (lines at various angles/positions, arcs,
  wedges, convex blobs). Deduplicate. Emit the deduplicated set.
  Pros: easy, systematic. Cons: may generate many shapes that
  never fire on real images.
- **(q) Data-driven**. Extract the top-N most-used single-island
  patterns from the v1 analysis corpus, use those directly.
  Pros: maximum relevance to real images. Cons: biased to the
  current corpus (NASA photos).
- **(r) Hybrid**. Start with (q) for the base set, augment with
  (p) to cover geometric variations not represented in the
  corpus. Pros: balances bias and coverage. Cons: more code.

**Default choice for phase 1: (r) hybrid** — REVISED.

Initial attempt with (p) pure procedural produced only ~130
unique class-1 shapes from a reasonable set of geometric
templates (lines × 12 angles × 8 offsets, blobs × 15 centres ×
5 radii, wedges × 4 corners × cuts, row/col/diagonal fills).
Heavy deduplication after canonicalisation brings the count
well below the ~1,500 target. Writing richer templates is
possible but turns into a game of "generate everything the 3×5
grid can express", which defeats the point of curation.

The corpus analysis shows 3,101 distinct class-1 canonical
patterns are actually used. (r) hybrid uses those as the base
(top-N by usage frequency, for the budget) and augments with
(p) procedural templates for shapes the corpus misses but
geometric intuition says are useful.

### D5: Vocabulary size for class 1

- **(s) Minimal (~500)**. Just enough to prove the concept.
  Fastest generation, fastest comparison cycle.
- **(m) Moderate (~1,500)**. The number in the design doc.
  Covers expected topologies × positions × shapes.
- **(l) Large (~5,000)**. Approaches the limit of what
  procedurally-generated 3×5 (15-bit) masks can distinguish.

**Default choice for phase 1: (m) ~1,500**. Aligns with the
budget analysis; leaves room for phase 2 to add contrast and
density variants within budget.

### D6: Encoder integration

- **(x) Separate protocol** (`fineblocksv2`) alongside v1, chosen
  via `SCROLL_IMG_PROTO`. v1 code path untouched.
- **(y) Replace v1 inline**. v1 encoder code replaced by v2.

**Default choice for phase 1: (x) separate protocol**. v2
could regress on some content; keeping v1 available as
`SCROLL_IMG_PROTO=fineblocks` is worth the extra code path.

### Summary of phase 1 defaults

| Decision | Default |
|----------|---------|
| D1 shape-to-glyph | (i) Go codegen |
| D2 fit strategy | (a) Hamming nearest-mask |
| D3 grid resolution | (α) 3×5 (unchanged from v1) |
| D4 vocabulary source | (p) procedural |
| D5 vocabulary size | (m) ~1,500 class-1 shapes |
| D6 encoder integration | (x) separate protocol |

### Phase 1 post-mortem

**Status**: pipeline complete and shipped. Visual output
"looks quite good" (subjective assessment from the author's
eyes on the photo-sample test corpus).

#### What shipped

- Vocab generator (`scripts/v2-shape-vocab.py`): hybrid corpus +
  procedural. 2,034 entries total (1 class-0 + 1,533 class-1 +
  500 class-2).
- Patcher (`scripts/v2-patcher.py`): reads vocab JSON, emits
  ScrollV2-family TTF alongside v1 Scroll, plus Go codegen
  (`v2_patterns.go`) with codepoint↔mask table.
- Encoder (`scroll/internal/imgproto/imgproto.go`): new
  `ProtocolFineBlocksV2` selected via `SCROLL_IMG_PROTO=fineblocksv2`.
  Shares v1's k-means; differs in final glyph lookup via Hamming
  nearest-match against the v2 vocab.

#### Glyph count reality vs design doc

| Class | Design target | Shipped |
|-------|---------------|---------|
| 0 (uniform + gradients) | ~65 | 1 |
| 1 (single island) | ~1,500 | 1,533 |
| 2 (two island) | ~500 | 500 |
| 3+ binary fallback | ~250 | 0 |
| **Total** | **~2,315** | **2,034** |

Class 0 is under-built: only the uniform glyph exists. The design
doc's "~65 gradient glyphs" were never added — the Hamming
nearest-match encoder has no concept of "pick a gradient for a
smooth cell" yet; that's phase 2 work. The uniform cell still
works because fully-on cells canonicalise to mask 0x7FFF in v1
and nearest-match picks the single class-0 entry (all-off mask
0x0000) with swap=true → correctly rendered as pure fg.

Class 3+ fallback was also skipped for phase 1. ~1.5% of cells in
the corpus are effective-3+-islands; they currently get matched
against the class-0/1/2 vocabulary by Hamming distance and
approximated. Not ideal but tolerable.

#### Decisions that held

- **D1 codegen**: clean. The Go file is 2,055 lines; compiles
  fine; readable.
- **D2 Hamming matching**: works well enough for the whole corpus.
  Visually indistinguishable glitches are the exception, not the
  rule. May be pruned later if residual analysis shows systematic
  misfits, but phase 1 doesn't need more.
- **D3 3×5 grid**: unchanged, isolates the taxonomy question from
  the resolution question. Right call — encoder pipeline didn't
  need to absorb both changes at once.
- **D5 vocab size ~1,500**: reasonable. Top-N by corpus usage +
  procedural fill worked.
- **D6 separate protocol**: essential. v1 and v2 coexist; users
  can A/B test via `SCROLL_IMG_PROTO`.

#### Decisions that changed

- **D4**: pure procedural produced only 128 canonical class-1
  shapes — far under target. Pivoted to hybrid (corpus top-N +
  procedural augmentation). Revised in the doc.

#### Bugs caught during phase 1

- **Inversion bug**: initial nearestV2Glyph considered both
  pattern and its inverse when scoring Hamming distance but didn't
  signal to the caller when the inverse matched better, leading
  to ~50% of cells rendering with fg/bg swapped. Fixed by
  extending the glyph-lookup callback to return a `swapFgBg`
  flag.

#### What's not yet measured

Residual comparison (v1 mean/median/p95 vs v2 mean/median/p95 on
the same corpus) was not run. Phase 1 verified the pipeline and
visual sanity, not quantitative quality. A proper comparison is
the next step — both encoders are logged via
`SCROLL_FB_DEBUG_PATTERNS`, and an analysis script already exists
for v1 (`/tmp/analyse-errors.py`) that would need a trivial
adaptation for v2.

#### Gaps identified for phase 2

1. **Class-0 gradient glyphs**: need to be generated AND the
   encoder needs to know when to pick them. Neither exists yet.
2. **Class-3+ fallback**: rare but real; should get a small set
   of binary 3×5 glyphs.
3. **Per-sub-pixel density variants**: phase 2 design target. Not
   attempted in phase 1.
4. **Contrast variants** per structural shape: phase 2 design
   target. Not attempted in phase 1.
5. **Encoder fit strategy**: phase 1 uses Hamming matching on the
   k-means output mask. Phase 2 could try residual-minimising
   search (D2=b) to see if quality genuinely improves, or coarse-
   to-fine class routing (D2=c) for speed.
6. **Quantitative comparison vs v1**: required for any "v2 is
   better" claim.

## Risks and mitigations

| Risk | Mitigation |
|------|-----------|
| Encoder can't fit structural primitives reliably | Phase 1 is a small glyph set to prove the fitting; abandon or pivot if residuals are consistently worse than v1. |
| v2 is worse than v1 on some content class | Keep v1 available; `SCROLL_IMG_PROTO=fineblocks` stays as an option. |
| Glyph budget blows through | Headroom is ~35,000 glyphs after phase 2; monitor budget in patcher output. |
| Class 2 fitting is too slow | Run it only when classes 0/1 have high residual; profile before optimising. |
| Corpus bias (our 10 images ≠ typical content) | Build corpus expansion into phase 3; don't finalise variant tuning until after. |

## Appendix — empirical findings that motivated the design

From analysis of ~67K rendered cells across 10 test images:

- **Pattern usage distribution**: top 100 patterns cover 48.5% of
  cells; top 1,000 cover 73.8%; top 5,000 cover 98.7%. Long tail
  of low-usage patterns exists but is thin.
- **8,513 distinct patterns observed** out of 32,768 available
  (26%). The other 74% never fire on this corpus.
- **Top-50 highest-residual patterns** are common ones used 50-600
  times each, with mean residual 7,000-12,000 (vs corpus mean ~5,000).
  These are "fallback" patterns picked when nothing better fits —
  a 3-colour cell approximated as 2-colour with visible error.
- **multi-all-touch** (two on-components, both touching edges) has
  mean residual only 9% higher than edge-path — structurally
  meaningful, not k-means noise.
- **Effective island count** (min of on-components, off-components,
  accepting fg/bg swap): 0=14%, 1=73%, 2=11%, 3+=1.5%.

## Phase 2 experiments log

Honest record of smoothing / quality approaches tried, what each
was supposed to fix, what actually happened, and why it did or
didn't work. Intended to save re-exploration.

### 2a.1 — Pure class-0 gradient glyphs (rejected)

**Idea**: add 64 cell-wide gradient glyphs (8 directions × 8
spans) at `v2_base + 0x0001..0x003F`. Encoder evaluates gradient
residual alongside binary and picks lowest.

**Target**: smooth-gradient regions rendered as a grid of solid
cells with visible colour steps.

**Result**: gradients won residual too often — even on fine-detail
cells. Visual effect: details smeared, edges lost.

**Why it failed**: a gradient "average-fits" bimodal sub-pixels
with a fractional coverage, producing a moderate residual even
when the cell has a real hard edge. Binary residual for the same
cell is similar. Gradient wins marginally, but the perceived
result is worse because the edge is blurred.

Tried a `gradientBiasFactor = 0.65` to require gradients to beat
binary by 35%+. Result: gradients never won in practice, no visual
change from baseline. Removed entirely.

### 2a.2 — Soft-boundary shape variants (shipped)

**Idea**: for each class-1 / class-2 binary mask, generate a
"soft" variant where non-mask sub-pixels adjacent to the mask
boundary render at partial coverage (0.35 initially, 0.5 after
tuning). Encoder evaluates the matched binary shape AND its soft
variant; picks whichever has lower residual.

**Target**: hard-stepped fg↔bg transitions within a cell where the
source image has a smoother edge.

**Result**: shipped. Soft variants win ~10-45% of cells per image
depending on content. Cell-interior transitions visibly softer
without blurring structural edges. Kept.

**Why it worked**: soft variants share the *shape* of their
binary counterpart — they only modify the boundary sub-pixels.
Per-cell residual comparison correctly identifies which cells
benefit and which don't, without the "average-fit wins" failure
mode of pure gradients.

Note: soft variants do NOT address inter-cell colour steps (the
aurora halo artefact), because the step is between-cell not
within-cell.

### 2a.5 — F4: post-encoding cross-cell colour nudge (rejected)

**Idea**: after all cells are encoded, walk 4-neighbour pairs and
nudge fg↔fg and bg↔bg together when perceptually close. Threshold
+ nudge strength configurable via `SCROLL_V2_F4`.

**Target**: inter-cell luminance steps in smooth regions
(halos, skies, auroras).

**Result**: rejected. Produced blotchy, textured noise where the
input was smooth gradient. Visibly worse than baseline at any
setting.

**Why it failed**: positional matching (fg↔fg, bg↔bg) assumes
neighbouring cells' k-means clusters correspond positionally.
They don't. In a gradient, one cell's "fg" may be the next
cell's "bg" in absolute luminance terms. Forcing them together
destroys the gradient relationship the encoder was trying to
preserve.

Correct fix would need to respect luminance-relative roles
(brighter↔brighter, darker↔darker) or operate before encoding
(shared palette / colour error diffusion). Not straightforward.
Code removed; 2D cell-buffer refactor kept for future
post-processing passes.

### 2a.6 — Shared colour palette via median-cut + snap (rejected)

**Idea**: before per-cell encoding, build a shared colour palette
for the image (median-cut, configurable size 32/64/128/256). After
each cell's k-means, snap its (fg, bg) to nearest palette entries
so neighbouring cells coordinate their colour choices.

**Target**: same as 2a.5 — inter-cell colour steps in smooth
gradient regions.

**Result**: rejected. Output looks slightly worse than baseline
at 128 colours (close to neutral); actively worse at 64. Never
better.

**Why it failed**: palette is a *quantising* tool, not a
*smoothing* one. Binning colours to a palette sharpens
decisions: two adjacent cells whose source colours are barely
on opposite sides of a palette-entry boundary snap to
different entries → visible step, same as before, possibly
sharper. Neighbouring cells in a gradient may share a palette
entry by luck but aren't *forced* to coordinate.

### 2a.7 — Regional palettes (rejected)

**Idea**: divide the image into a tile grid (2×2, 3×3, 4×4, WxH),
build a separate palette per tile. Each tile's palette covers
that region's local colour range densely instead of sharing
budget with unrelated content.

**Target**: same as 2a.6, specifically to address the case where
a global palette underfits a narrow-colour-range region because
other regions dominate palette allocation.

**Result**: rejected. Higher contrast and more texture than
global palette (but closer to neutral than small global
palettes). Didn't produce smoothing; if anything sharpened.

**Why it failed**: same fundamental issue as 2a.6 — palette is
quantising, not smoothing. Regional palettes quantise each region
*more finely* within its local range, which makes colour
boundaries within each region sharper, not softer. Tile
boundaries also introduce their own seams.

### 2a.N — Still to try (candidates)

**Cross-cell colour coordination at encoding time.** Instead of
post-hoc snap, propagate colour decisions between cells *during*
k-means. E.g., initialise each cell's k-means centroids from
a blend of its own sub-pixels and the already-encoded neighbour's
colours. Would require sequential encoding (can't be parallel).
Conceptually sound; implementation non-trivial.

**Shared-palette with Floyd-Steinberg-style colour error
diffusion.** Builds palette; snaps each cell's (fg, bg); pushes
the snap-residual to neighbour cells' pre-k-means colour targets.
Avoids palette's sharpening failure mode in principle. Untried
because palette approach's quantising nature suggests this would
just diffuse *sharpening errors*; worth prototyping to verify.

**Higher-resolution grid (phase 2c, 4×6 or 5×6).** More
sub-pixels per cell → k-means sees more samples → colour
centroids more stable → adjacent cells' colour choices more
often coincide. Doesn't directly attack the colour-step
problem but should reduce its amplitude.

**Source-side smoothing before resample.** Apply bilateral
filter to the source image in low-variance regions only. Smooths
photo noise that gets amplified by per-cell encoding. Different
target: addresses noise in the source, not artefacts of
encoding.

### 2c — 4×6 grid (shipped)

**Idea**: bump sub-pixel grid from 3×5 (15 sub-pixels) to 4×6
(24 sub-pixels). Mask-width goes from 15 bits to 24 bits.
Aspect-ratio of sub-pixels improves (from 1.67:1 to 1.5:1 in a
2:1 terminal cell).

**Target**: finer spatial quantisation for detail preservation.
Secondary: more stable k-means colour clusters (more samples
per cluster) which indirectly helps the inter-cell step problem.

**Result**: shipped. Visually noticeable improvement in detail
clarity vs 3×5 with comparable content.

**Implementation**: the patcher is parameterised by `--grid WxH`;
emitting a Go constants file (`v2_grid.go`) that the encoder
reads at compile time. Only one grid is active at a time —
regenerating the vocab + patcher + rebuilding scroll switches
grids. v1 (fineblocks) implicitly expects 3×5 and will render
incorrectly at other grids; v2 adapts through the generated
constants.

**Corpus re-run**: we re-captured the pattern log at 4×6
(`~/patterns-v2-46.log`, 7,030 distinct canonical patterns from
2 image sets). Vocab generator takes the 4×6 corpus + procedural
fill for a 4,387-entry vocabulary (1 class-0 + 1,693 class-1 +
500 class-2 + 2,193 soft variants).

### Summary

**What works**: 4×6 grid (phase 2c) + soft-boundary shape
variants (2a.2). Both shipped.

**What doesn't work for the aurora inter-cell-step problem**:
anything that operates by post-hoc smoothing, colour nudging,
or palette quantisation of already-encoded cells. The failure
mode of each is the same: smoothing-shaped interventions produce
sharpening, because the cells' colour relationships are not
simply a function of per-channel proximity.

**Real fix direction**: cross-cell coordination at encoding
time (expensive). To be explored in later phases if the inter-
cell step remains problematic after 4×6 stabilises.
