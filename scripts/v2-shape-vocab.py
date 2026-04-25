#!/usr/bin/env python3
"""Generate the fineblocks v2 shape vocabulary as binary masks on
a configurable sub-pixel grid (default 3x5, also supports e.g.
4x6 for phase 2c).

Per phase 1 defaults in docs/fine-blocks-v2.md:
  - D3: 3x5 grid (or --grid WxH for other resolutions)
  - D4: hybrid — corpus-driven base + procedural augmentation
  - D5: target ~1,500 class-1 shapes

Algorithm:
  1. (Optional) Read per-pattern usage counts from corpus log
     (~/patterns.log or per-width logs). Skipped for grids where
     the corpus format doesn't match. Canonicalise each pattern
     under fg/bg swap. Classify by effective island count.
  2. Take top-N canonical class-1 patterns from corpus (by usage)
     until the target vocabulary size is reached.
  3. Augment with procedural templates for coverage: lines, blobs,
     wedges, row/col fills. Deduplicate against the base set.
  4. Include class-0 uniform.
  5. Emit JSON: mask, class, source (corpus|procedural), usage count.

Usage:
  v2-shape-vocab.py [--grid WxH] [--corpus PATH ...] [--target N]
                    [--include-class2] > vocab.json
"""

import argparse
import json
import math
import sys
from collections import Counter
from pathlib import Path

# Grid dimensions — set by main() after arg parse. Modules
# throughout refer to these globals.
COLS = 3
ROWS = 5
N_BITS = COLS * ROWS
N_PATTERNS = 1 << N_BITS


def set_grid(cols, rows):
    global COLS, ROWS, N_BITS, N_PATTERNS
    COLS = cols
    ROWS = rows
    N_BITS = cols * rows
    if N_BITS > 30:
        sys.exit(f"grid {cols}x{rows} = {N_BITS} bits exceeds 30-bit "
                 "practical limit for pattern bitmasks")
    N_PATTERNS = 1 << N_BITS


def bit(p, sx, sy): return (p >> (sy * COLS + sx)) & 1
def popcount(p): return bin(p).count('1')


def neighbours(sx, sy):
    for dx, dy in ((1, 0), (-1, 0), (0, 1), (0, -1)):
        nx, ny = sx + dx, sy + dy
        if 0 <= nx < COLS and 0 <= ny < ROWS:
            yield nx, ny


def components_of(p):
    visited = set()
    comps = []
    for sy in range(ROWS):
        for sx in range(COLS):
            if bit(p, sx, sy) and (sx, sy) not in visited:
                stack = [(sx, sy)]
                comp = set()
                while stack:
                    cx, cy = stack.pop()
                    if (cx, cy) in comp:
                        continue
                    comp.add((cx, cy))
                    visited.add((cx, cy))
                    for nx, ny in neighbours(cx, cy):
                        if bit(p, nx, ny) and (nx, ny) not in comp:
                            stack.append((nx, ny))
                comps.append(comp)
    return comps


def effective_islands(p):
    on = len(components_of(p))
    inv = p ^ (N_PATTERNS - 1)
    off = len(components_of(inv))
    if on == 0 or off == 0:
        return 0
    return min(on, off)


def canonical(p):
    """Canonical form under fg/bg swap.

    Keep pattern with smaller popcount; tie-break by lower value."""
    inv = p ^ (N_PATTERNS - 1)
    if popcount(p) < popcount(inv):
        return p
    if popcount(p) > popcount(inv):
        return inv
    return min(p, inv)


# --------- Corpus loading ----------------------------------------

def load_corpus(paths):
    """Return a Counter of canonical pattern -> usage count."""
    counts = Counter()
    for path in paths:
        for line in Path(path).open():
            line = line.strip()
            if not line:
                continue
            try:
                pat_str = line.split('\t')[0]
                p = int(pat_str, 16)
            except (ValueError, IndexError):
                continue
            counts[canonical(p)] += 1
    return counts


# --------- Procedural templates ----------------------------------

def emit_from_templates():
    """Yield (family, params, pattern) for procedural templates.
    Deduplication happens at canonical-form level by the caller."""
    # Uniform (class 0)
    yield ('uniform', {}, 0)

    # Single-sub-pixel patterns (1-bit): canonical is the 15 patterns
    # with exactly one on-bit.
    for sy in range(ROWS):
        for sx in range(COLS):
            p = 1 << (sy * COLS + sx)
            yield ('single-subpixel', {'sx': sx, 'sy': sy}, p)

    # Row fills (top/bottom)
    for n in range(1, ROWS + 1):
        p_top = 0
        for sy in range(n):
            for sx in range(COLS):
                p_top |= 1 << (sy * COLS + sx)
        yield ('rows-top', {'n': n}, p_top)
        p_bot = 0
        for sy in range(ROWS - n, ROWS):
            for sx in range(COLS):
                p_bot |= 1 << (sy * COLS + sx)
        yield ('rows-bottom', {'n': n}, p_bot)

    # Column fills
    for n in range(1, COLS + 1):
        p_l = 0
        for sx in range(n):
            for sy in range(ROWS):
                p_l |= 1 << (sy * COLS + sx)
        yield ('cols-left', {'n': n}, p_l)
        p_r = 0
        for sx in range(COLS - n, COLS):
            for sy in range(ROWS):
                p_r |= 1 << (sy * COLS + sx)
        yield ('cols-right', {'n': n}, p_r)

    # Row fills with centre column cut — partial row patterns
    for n in range(1, ROWS + 1):
        for cut_col in range(COLS):
            p = 0
            for sy in range(n):
                for sx in range(COLS):
                    if sx != cut_col:
                        p |= 1 << (sy * COLS + sx)
            yield ('rows-top-cut', {'n': n, 'cut': cut_col}, p)

    # Manhattan-distance wedges from each corner
    for corner in ('TL', 'TR', 'BL', 'BR'):
        for cut in range(1, COLS + ROWS):
            p = 0
            for sy in range(ROWS):
                for sx in range(COLS):
                    if corner == 'TL':
                        d = sx + sy
                    elif corner == 'TR':
                        d = (COLS - 1 - sx) + sy
                    elif corner == 'BL':
                        d = sx + (ROWS - 1 - sy)
                    else:
                        d = (COLS - 1 - sx) + (ROWS - 1 - sy)
                    if d < cut:
                        p |= 1 << (sy * COLS + sx)
            yield ('wedge', {'corner': corner, 'cut': cut}, p)

    # Lines at many angles × many offsets × two thicknesses
    angles = list(range(0, 180, 10))  # 18 angles
    thicknesses = [0.5, 0.9]
    for ang in angles:
        rad = math.radians(ang)
        nx, ny = -math.sin(rad), math.cos(rad)
        corners = [(0, 0), (COLS, 0), (0, ROWS), (COLS, ROWS)]
        dists = [cx * nx + cy * ny for cx, cy in corners]
        dmin, dmax = min(dists), max(dists)
        n_steps = 12
        for thickness in thicknesses:
            for step in range(n_steps + 1):
                d = dmin + (dmax - dmin) * step / n_steps
                p = 0
                for sy in range(ROWS):
                    for sx in range(COLS):
                        cx, cy = sx + 0.5, sy + 0.5
                        sd = cx * nx + cy * ny - d
                        if abs(sd) <= thickness:
                            p |= 1 << (sy * COLS + sx)
                yield ('line', {'angle': ang, 'step': step, 'thickness': thickness}, p)

    # Blobs: centres × radii (richer sweep)
    centres = []
    for cy in [0.2, 0.8, 1.5, 2.5, 3.5, 4.2, 4.8]:
        for cx in [0.2, 0.8, 1.5, 2.2, 2.8]:
            centres.append((cx, cy))
    radii = [0.4, 0.7, 1.0, 1.3, 1.6, 1.9, 2.2, 2.5]
    for cx, cy in centres:
        for r in radii:
            p = 0
            for sy in range(ROWS):
                for sx in range(COLS):
                    dx = sx + 0.5 - cx
                    dy = sy + 0.5 - cy
                    if dx * dx + dy * dy <= r * r:
                        p |= 1 << (sy * COLS + sx)
            yield ('blob', {'cx': cx, 'cy': cy, 'r': r}, p)

    # Ellipses (axis-aligned stretch)
    ellipse_centres = [(1.5, 2.5), (0.8, 2.5), (2.2, 2.5),
                       (1.5, 1.0), (1.5, 4.0),
                       (0.5, 1.0), (2.5, 1.0), (0.5, 4.0), (2.5, 4.0)]
    semi_axes = [(0.6, 1.5), (0.6, 2.0), (1.2, 0.7), (1.5, 0.9),
                 (0.9, 1.8), (1.8, 0.9), (1.0, 1.3)]
    for cx, cy in ellipse_centres:
        for a, b in semi_axes:
            p = 0
            for sy in range(ROWS):
                for sx in range(COLS):
                    dx = sx + 0.5 - cx
                    dy = sy + 0.5 - cy
                    if (dx / a) ** 2 + (dy / b) ** 2 <= 1:
                        p |= 1 << (sy * COLS + sx)
            yield ('ellipse', {'cx': cx, 'cy': cy, 'a': a, 'b': b}, p)


# --------- Main ---------------------------------------------------

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--grid', default='3x5',
                    help='sub-pixel grid as WxH (default 3x5; try 4x6 for 2c)')
    ap.add_argument('--corpus', nargs='*', default=[],
                    help='corpus log paths (from SCROLL_FB_DEBUG_PATTERNS). '
                    'If unset, auto-detect ~/patterns*.log. Ignored when '
                    'the grid is not the default 3x5 (corpus was captured '
                    'at that resolution).')
    ap.add_argument('--target', type=int, default=1500,
                    help='target number of class-1 shapes (default: 1500)')
    ap.add_argument('--include-class2', action='store_true',
                    help='also emit class-2 patterns from corpus (phase 2)')
    args = ap.parse_args()

    # Parse grid and set module globals
    try:
        gw, gh = args.grid.lower().split('x')
        set_grid(int(gw), int(gh))
    except (ValueError, IndexError):
        sys.exit(f"bad --grid {args.grid!r}; expected WxH like 3x5 or 4x6")
    print(f'Grid: {COLS}x{ROWS} ({N_BITS} bits, {N_PATTERNS:,} patterns)',
          file=sys.stderr)

    # Corpus loading. Masks in the corpus must fit in the current
    # grid's bit width — filter anything that doesn't. This lets us
    # point at either a 3x5 corpus (for 3x5 vocab) or a 4x6 corpus
    # (for 4x6 vocab) without mixing them up.
    corpus_paths = args.corpus or []
    if not corpus_paths:
        home = Path.home()
        # Prefer a grid-specific log name if one exists; fall back to
        # generic patterns*.log globs. For 4x6 we look for
        # patterns-v2-46.log; for other grids, patterns-v2-<cols><rows>.log.
        preferred = home / f'patterns-v2-{COLS}{ROWS}.log'
        if preferred.exists():
            corpus_paths = [str(preferred)]
        elif (COLS, ROWS) == (3, 5):
            candidates = sorted(home.glob('patterns*.log'))
            # Exclude v2-specific logs from the generic glob.
            candidates = [p for p in candidates
                          if not p.name.startswith('patterns-v2-')]
            corpus_paths = [str(p) for p in candidates]
        if corpus_paths:
            print(f'Auto-detected corpus: {corpus_paths}', file=sys.stderr)

    if not corpus_paths:
        print('Warning: no corpus logs found; using procedural-only vocab',
              file=sys.stderr)
        usage = Counter()
    else:
        usage_raw = load_corpus(corpus_paths)
        # Filter to patterns that fit the current grid
        mask = (1 << N_BITS) - 1
        usage = Counter()
        dropped = 0
        for p, c in usage_raw.items():
            if p <= mask:
                usage[p] += c
            else:
                dropped += c
        print(f'Loaded {sum(usage.values()):,} cells from corpus '
              f'({dropped:,} cells dropped as out-of-grid), '
              f'{len(usage):,} distinct canonical patterns',
              file=sys.stderr)

    # ----- Step 0: emit EVERY binary pattern -----
    # The patcher assigns codepoints as V2_BASE + mask, so every
    # pattern in [0, 2^bits) gets an exact-match glyph. No Hamming
    # approximation at encode time. Must stay within the patcher's
    # budget check (2^bits ≤ 65534 = PUA-B size).
    class0_entries = []  # kept for backward compat (unused by patcher now)
    all_binary_entries = []
    for p in range(N_PATTERNS):
        # Classify for downstream variant generation
        cls_n = effective_islands(p)
        cls_name = {0: 'class0', 1: 'class1', 2: 'class2',
                    3: 'class3', 4: 'class3', 5: 'class3'}.get(cls_n, 'class3')
        all_binary_entries.append({
            'mask': p,
            'kind': 'binary',
            'family': 'all',
            'class': cls_name,
            'source': 'procedural',
            'usage': usage.get(p, 0),
            'params': {},
        })
    print(f'Full binary set: {len(all_binary_entries)} '
          f'(one per pattern in 0..{N_PATTERNS - 1})',
          file=sys.stderr)

    # ----- Step 1: corpus-driven class-1 base -----
    class1_usage = [(p, c) for p, c in usage.items()
                    if effective_islands(p) == 1]
    class1_usage.sort(key=lambda t: -t[1])
    class1_base = []
    for p, c in class1_usage[:args.target]:
        class1_base.append({'mask': p, 'kind': 'binary', 'family': 'corpus',
                            'class': 'class1', 'source': 'corpus',
                            'usage': c, 'params': {}})
    seen_masks = {e['mask'] for e in class1_base}
    print(f'Corpus-driven class-1 shapes: {len(class1_base)}', file=sys.stderr)

    # ----- Step 2: procedural augmentation for class-1 -----
    # Class 0 is handled in Step 0 (uniform + gradients); we skip any
    # class-0 templates here to avoid duplicating the uniform glyph.
    proc_added = 0
    for (family, params, p) in emit_from_templates():
        cp = canonical(p)
        if cp in seen_masks:
            continue
        cls = effective_islands(cp)
        if cls == 0:
            continue  # Already handled in Step 0.
        elif cls == 1:
            class1_base.append({
                'mask': cp, 'kind': 'binary', 'family': family,
                'class': 'class1', 'source': 'procedural',
                'usage': usage.get(cp, 0), 'params': params,
            })
            seen_masks.add(cp)
            proc_added += 1
    print(f'Procedural class-1 additions: {proc_added}', file=sys.stderr)

    # ----- Step 3: optional class-2 corpus entries -----
    class2_entries = []
    if args.include_class2:
        class2_usage = [(p, c) for p, c in usage.items()
                        if effective_islands(p) == 2]
        class2_usage.sort(key=lambda t: -t[1])
        for p, c in class2_usage[:500]:
            class2_entries.append({'mask': p, 'kind': 'binary',
                                   'family': 'corpus', 'class': 'class2',
                                   'source': 'corpus', 'usage': c,
                                   'params': {}})
        print(f'Class-2 from corpus: {len(class2_entries)}', file=sys.stderr)

    # ----- Step 4: soft-boundary variants -----
    # For each binary class-1 and class-2 entry, emit a "soft" variant
    # (same shape, but non-mask sub-pixels adjacent to the mask
    # boundary get partial coverage). Rendered with fg/bg colours,
    # boundary sub-pixels appear as a mix — 1-sub-pixel anti-alias
    # halo around the fg region. Encoder picks sharp vs soft per
    # cell based on which has lower residual.
    soft_boundary_coverage = 0.50
    soft_entries = []
    for e in class1_base + class2_entries:
        mask = e['mask']
        coverages = []
        for sy in range(ROWS):
            for sx in range(COLS):
                i = sy * COLS + sx
                if mask & (1 << i):
                    coverages.append(1.0)
                else:
                    # Is any 4-neighbour an on-bit of the mask?
                    is_boundary = False
                    for dx, dy in ((1, 0), (-1, 0), (0, 1), (0, -1)):
                        nx, ny = sx + dx, sy + dy
                        if 0 <= nx < COLS and 0 <= ny < ROWS:
                            if mask & (1 << (ny * COLS + nx)):
                                is_boundary = True
                                break
                    coverages.append(soft_boundary_coverage if is_boundary else 0.0)
        soft_entries.append({
            'mask': mask, 'kind': 'soft', 'family': e['family'] + '-soft',
            'class': e['class'], 'source': e['source'],
            'usage': e['usage'], 'params': e['params'],
            'coverages': coverages,
        })
    print(f'Soft-boundary variants: {len(soft_entries)}', file=sys.stderr)

    # ----- Step 5: wide-soft variants -----
    # Soft halos extended one more sub-pixel out, at half the soft
    # coverage. Gives a smoother fade than soft for cells where the
    # transition from fg to bg is actually a few sub-pixels wide
    # (common in photos with low-contrast gradients).
    #
    # Coverage profile:
    #   mask bit              → 1.0 (fg)
    #   1-adjacent non-mask   → 0.50 (same as soft's inner halo)
    #   2-adjacent non-mask   → 0.25 (new outer halo)
    #   other                 → 0.0
    wsoft_entries = []
    for e in class1_base + class2_entries:
        mask = e['mask']

        def is_on(sx, sy):
            return 0 <= sx < COLS and 0 <= sy < ROWS and bool(mask & (1 << (sy * COLS + sx)))

        def distance_to_mask(sx, sy):
            # Manhattan distance in sub-pixels to nearest mask bit.
            # Returns 0 if this cell is itself a mask bit.
            # Capped at 3 (we only care about 0, 1, 2, >2).
            if is_on(sx, sy):
                return 0
            for d in (1, 2):
                for dx in range(-d, d + 1):
                    for dy in range(-d, d + 1):
                        if abs(dx) + abs(dy) != d:
                            continue
                        if is_on(sx + dx, sy + dy):
                            return d
            return 3

        coverages = []
        has_halo2 = False
        for sy in range(ROWS):
            for sx in range(COLS):
                d = distance_to_mask(sx, sy)
                if d == 0:
                    coverages.append(1.0)
                elif d == 1:
                    coverages.append(0.50)
                elif d == 2:
                    coverages.append(0.25)
                    has_halo2 = True
                else:
                    coverages.append(0.0)

        # Skip this wsoft if the shape has no 2-adjacent non-mask
        # sub-pixels (i.e. mask is so large there's no room for an
        # outer halo) — that wsoft would be identical to soft and
        # wastes a codepoint.
        if not has_halo2:
            continue
        wsoft_entries.append({
            'mask': mask, 'kind': 'wsoft', 'family': e['family'] + '-wsoft',
            'class': e['class'], 'source': e['source'],
            'usage': e['usage'], 'params': e['params'],
            'coverages': coverages,
        })
    print(f'Wide-soft variants: {len(wsoft_entries)}', file=sys.stderr)

    # ----- Step 6: shape-interior gradient variants (phase 2b step 2) -----
    # Gradient variants are generated for the TOP-N most-common
    # parent shapes (by corpus usage) to stay within the codepoint
    # budget. Rare shapes don't get gradient variants; they rely on
    # plain binary + soft/wsoft for rendering.
    max_grad_parents = 3000  # roughly fits within PUA-B after other classes
    # For each class-1 / class-2 binary mask, produce 4 gradient
    # variants where the fg region has a coverage gradient across
    # it: one corner/edge of the shape renders at ~1.0 (full fg),
    # the opposite end at ~0.6 (60% fg → mixed with bg). Lets the
    # encoder pick a variant whose gradient direction matches the
    # cell's colour drift, instead of flattening fg to one colour.
    #
    # Directions are axis-aligned across the SHAPE'S bounding box
    # (not the cell). A shape that fills only the right half of the
    # cell gets gradients that span that half, not the whole cell.
    # This way small shapes don't waste their gradient range on
    # empty regions.
    #
    # Non-mask sub-pixels: 0.0 coverage (no halo). Gradient variants
    # only modify the fg region.
    grad_low, grad_high = 0.6, 1.0
    gradient_entries = []
    # Select top-N parents by usage (rare shapes don't get gradients).
    grad_parents = sorted(class1_base + class2_entries,
                          key=lambda e: -e.get('usage', 0))[:max_grad_parents]
    for e in grad_parents:
        mask = e['mask']
        # Bounding box of the fg region
        mask_bits = [(sx, sy) for sy in range(ROWS) for sx in range(COLS)
                     if mask & (1 << (sy * COLS + sx))]
        if not mask_bits:
            continue
        min_sx = min(b[0] for b in mask_bits)
        max_sx = max(b[0] for b in mask_bits)
        min_sy = min(b[1] for b in mask_bits)
        max_sy = max(b[1] for b in mask_bits)
        width = max_sx - min_sx
        height = max_sy - min_sy

        # Four directions: L (fade right→left, high at right), R (left→right),
        # T (bottom→top, high at top), B (top→bottom, high at bottom).
        # For each direction compute t per mask bit.
        directions = [
            ('L', lambda sx, sy: (max_sx - sx) / width if width > 0 else 0.5),
            ('R', lambda sx, sy: (sx - min_sx) / width if width > 0 else 0.5),
            ('T', lambda sx, sy: (max_sy - sy) / height if height > 0 else 0.5),
            ('B', lambda sx, sy: (sy - min_sy) / height if height > 0 else 0.5),
        ]
        for dir_name, t_fn in directions:
            # Skip directions with no gradient span (single-row/col shapes
            # have degenerate width/height and produce flat t=0.5 which
            # is useless).
            if dir_name in ('L', 'R') and width == 0:
                continue
            if dir_name in ('T', 'B') and height == 0:
                continue
            coverages = []
            for sy in range(ROWS):
                for sx in range(COLS):
                    if mask & (1 << (sy * COLS + sx)):
                        t = t_fn(sx, sy)
                        # Clamp t just in case
                        if t < 0: t = 0
                        if t > 1: t = 1
                        coverages.append(grad_low + t * (grad_high - grad_low))
                    else:
                        coverages.append(0.0)
            gradient_entries.append({
                'mask': mask,
                'kind': 'shapegrad',
                'family': e['family'] + f'-grad{dir_name}',
                'class': e['class'],
                'source': e['source'],
                'usage': e['usage'],
                'params': {'direction': dir_name},
                'coverages': coverages,
            })
    print(f'Shape-gradient variants: {len(gradient_entries)}', file=sys.stderr)

    # Binary entries are the full 2^N set (from Step 0). Class-1/
    # Class-2 parent lists were used as variant-parent sources only
    # and are NOT emitted separately — their masks already appear
    # in all_binary_entries.
    all_entries = (all_binary_entries
                   + soft_entries + wsoft_entries + gradient_entries)
    all_entries.sort(key=lambda e: (e['class'], e['kind'], -e['usage'], e['mask']))

    # Serialize. Mask width depends on grid.
    hex_width = (N_BITS + 3) // 4
    mask_fmt = f'0x{{:0{hex_width}x}}'
    for e in all_entries:
        e['mask'] = mask_fmt.format(e["mask"])
    out = {'meta': {'cols': COLS, 'rows': ROWS, 'count': len(all_entries)},
           'entries': all_entries}
    json.dump(out, sys.stdout, indent=2)
    print(f'Total vocabulary: {len(all_entries)}', file=sys.stderr)


if __name__ == '__main__':
    main()
