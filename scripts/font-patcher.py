#!/usr/bin/env python3
"""font-patcher.py — extend a base TTF/OTF with PUA glyphs covering
every pattern of an N×M sub-pixel grid.

For scroll's `fineblocks` image renderer we want one glyph per
unique on/off pattern over a grid finer than what Unicode ships.
The standard tiers (quadrant, sextant, octant) max out at 8
sub-pixels per cell. A 4×4 grid is 16 sub-pixels = 65,536 patterns,
which fits exactly in Unicode's Supplementary Private Use Area A
(U+F0000..U+FFFFD = 65,534 codepoints, plus space and █ for
all-empty / all-full).

The base font's regular glyphs are kept untouched; we only add
new glyphs at the PUA codepoints. Once installed, fontconfig (or
Termux's single-font setup) picks the base font for normal text
and the PUA additions for our codepoints — with no overlap or
per-glyph configuration needed.

Usage:
    font-patcher.py --base FONT.ttf --output OUT.ttf
                    [--grid 4x4] [--pua-base 0xF0000]
                    [--name-suffix Scroll]

Run once per upstream base-font release. Re-run to pick up new base-
font updates.
"""

import argparse
import math
import os
import sys

from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont
from fontTools.ttLib.tables._n_a_m_e import makeName


def parse_grid(s):
    """Parse "WxH" e.g. "3x5" → (3, 5). Validates against PUA-A
    capacity (65,534 codepoints). The combined patched font must
    additionally stay under SFNT's 65,535-glyph total — we check
    that against the actual base font size in patch_font."""
    cols, rows = s.lower().split("x")
    cols, rows = int(cols), int(rows)
    n = 1 << (cols * rows)
    if n - 2 > 65534:
        raise SystemExit(
            f"grid {s} → {n} patterns; need {n-2} PUA codepoints "
            f"but PUA-A only has 65,534"
        )
    return cols, rows


def patched_name(family, suffix):
    """Insert suffix into a family name preserving italic/bold tags."""
    return f"{family} {suffix}".strip()


def _build_gradient_set(cols, rows):
    """Return a list of density functions representing a minimal
    gradient template set: 4 angles (0°, 45°, 90°, 135°) × 4 phases
    (where the 0.5 line crosses the cell along the gradient axis).

    Each density function maps (sx, sy) → [0, 1]. 0 = pure bg, 1 =
    pure fg. A template with density=0.5 at every sub-pixel would
    render as a uniform mid-tone; a density going from 0 on one side
    to 1 on the other renders as a visible ramp between fg and bg.
    """
    import math

    gradients = []

    def make_ramp(angle_deg, phase):
        """Linear ramp along `angle` direction. phase ∈ [0,1] sets
        where the 0.5 contour falls along the gradient axis. Takes
        normalised (nx, ny) in [0, 1] from the lattice point
        position — NOT per-sub-pixel quantised."""
        rad = math.radians(angle_deg)
        dx_unit = math.cos(rad)
        dy_unit = math.sin(rad)

        # Projection range over [0,1]×[0,1]. Min/max depend on sign
        # of the direction components.
        pmin = min(0.0, dx_unit) + min(0.0, dy_unit)
        pmax = max(0.0, dx_unit) + max(0.0, dy_unit)
        span = pmax - pmin if pmax > pmin else 1.0

        def density(nx, ny):
            t = (nx * dx_unit + ny * dy_unit - pmin) / span
            return max(0.0, min(1.0, 0.5 + (t - phase) / width))

        return density

    # Ramp width. Controls how sharp the fg→bg transition is. A
    # value of 1.0 means the transition spans the full cell
    # (smoothest mid-tones but no saturated ends); 0.5 gives a
    # sharper half-cell transition with saturated bands on either
    # side. Start with full-width smooth ramps — the encoder will
    # also have binary patterns available for sharp-edge cells.
    width = 1.0
    # 4 angles × 4 phase positions. Phase = where the 0.5 line
    # crosses along the gradient axis (0 through 1).
    for angle in (0, 45, 90, 135):
        for phase_idx in range(4):
            phase = (phase_idx + 0.5) / 4.0  # 0.125, 0.375, 0.625, 0.875
            gradients.append(make_ramp(angle, phase))
    return gradients


def build_dot_glyph(radius):
    """Octagon approximating a filled disk at origin. Used as the
    composite component for --halftone rendering (each on-bit emits
    N references to this one glyph at lattice positions)."""
    import math

    pen = TTGlyphPen(None)
    # CW in y-up (same as outer contours elsewhere). 8 vertices
    # starting at right-of-centre, going clockwise downward.
    n = 8
    for i in range(n + 1):
        # Rotate 22.5° so no vertex lies on an axis — flat sides
        # align with the axes, looking more like a filled square
        # from a distance at small sizes (which rasterises cleanly).
        ang = -(i / n) * 2 * math.pi + math.pi / n
        x = radius * math.cos(ang)
        y = radius * math.sin(ang)
        if i == 0:
            pen.moveTo((x, y))
        else:
            pen.lineTo((x, y))
    pen.closePath()
    return pen.glyph()


def build_gradient_glyph(density_fn, cols, rows, sub_w, sub_h, ascender,
                         lattice_pts, pitch, dot_glyph_name,
                         dot_radius_for_lsb):
    """Composite glyph whose per-lattice-point keep-probability is
    set by a continuous density function `density_fn(sx, sy) →
    [0, 1]`. A lattice point owned by sub-pixel (sx, sy) is kept
    with probability density(sx, sy), resolved against a stable
    per-lattice hash so the pattern is deterministic.

    Returns (glyph, xMin).
    """
    import math
    from fontTools.ttLib.tables._g_l_y_f import Glyph, GlyphComponent

    def centre(sx, sy):
        return ((sx + 0.5) * sub_w, ascender - (sy + 0.5) * sub_h)

    def threshold(ix, iy):
        h = (ix * 1999 + iy * 2999) & 0xFFFFFFFF
        h = ((h ^ (h >> 16)) * 0x85ebca6b) & 0xFFFFFFFF
        h = ((h ^ (h >> 13)) * 0xc2b2ae35) & 0xFFFFFFFF
        h = (h ^ (h >> 16)) & 0xFFFFFFFF
        return h / 0x100000000

    components = []
    xMin = None
    # Compute cell bounds so we can evaluate density at the
    # lattice point's exact normalised (nx, ny) coordinates rather
    # than quantising to a sub-pixel centre. With only cols=3
    # sub-pixels horizontally, per-sp density gives 3 visible
    # bands, not a smooth ramp.
    cell_w = cols * sub_w
    cell_h = rows * sub_h
    cell_top = ascender
    cell_bot = ascender - cell_h
    for (lx, ly, ix, iy) in lattice_pts:
        nx = lx / cell_w if cell_w else 0.5
        ny = (cell_top - ly) / cell_h if cell_h else 0.5
        nx = max(0.0, min(1.0, nx))
        ny = max(0.0, min(1.0, ny))
        d = density_fn(nx, ny)
        if d <= 0:
            continue
        if d >= 1 or threshold(ix, iy) < d:
            comp = GlyphComponent()
            comp.glyphName = dot_glyph_name
            comp.x = int(round(lx))
            comp.y = int(round(ly))
            comp.flags = 0x0004
            components.append(comp)
            ink_left = int(round(lx)) - int(round(dot_radius_for_lsb))
            if xMin is None or ink_left < xMin:
                xMin = ink_left

    if not components:
        g = Glyph()
        g.numberOfContours = 0
        g.coordinates = []
        g.flags = []
        g.endPtsOfContours = []
        g.program = None
        return g, 0
    g = Glyph()
    g.numberOfContours = -1
    g.components = components
    return g, (xMin if xMin is not None else 0)


def staggered_centres(cell_w, cell_h, ascender, odd_layout):
    """Return 15 (cx, cy) sub-pixel centres for the staggered
    layout. Even layout (odd_layout=False) has row widths
    3+2+3+2+3+2; odd has 2+3+2+3+2+3. Rows are equally spaced at
    cell_h/6. 3-centre rows place centres at x ∈ {w/6, 3w/6, 5w/6};
    2-centre rows at {2w/6, 4w/6}. Bit ordering: left-to-right,
    top-to-bottom across all 6 rows."""
    row_h = cell_h / 6
    centres = []
    # Row widths: 3 or 2 depending on row index and layout.
    if odd_layout:
        widths = [2, 3, 2, 3, 2, 3]
    else:
        widths = [3, 2, 3, 2, 3, 2]
    for row_i, n_in_row in enumerate(widths):
        cy = ascender - (row_i + 0.5) * row_h
        if n_in_row == 3:
            xs = [cell_w * 1/6, cell_w * 3/6, cell_w * 5/6]
        else:
            xs = [cell_w * 2/6, cell_w * 4/6]
        for cx in xs:
            centres.append((cx, cy))
    return centres  # len == 15


def is_canonical(p, n_bits=15):
    """True if pattern p is the canonical representative of the
    {p, ~p} pair. Lower popcount wins; tie-break on lower numeric
    value. With odd n_bits there are no self-inverse patterns so
    every pair has a unique canonical."""
    mask = (1 << n_bits) - 1
    inv = p ^ mask
    pop_p = bin(p).count("1")
    pop_i = bin(inv).count("1")
    if pop_p != pop_i:
        return pop_p < pop_i
    return p < inv


def build_staggered_glyph(pattern, centres, rx, ry, n_seg=24):
    """Non-halftone glyph: for each on-bit in pattern (bit i → 1
    iff sub-pixel at centres[i] is on), draw an ellipse of
    semi-axes (rx, ry) at that centre. Returns a TTGlyphPen glyph
    and its xMin.
    """
    import math

    pen = TTGlyphPen(None)
    glyph_xMin = None
    for i, (cx, cy) in enumerate(centres):
        if not (pattern & (1 << i)):
            continue
        for k in range(n_seg + 1):
            ang = -(k / n_seg) * 2 * math.pi
            x = cx + rx * math.cos(ang)
            y = cy + ry * math.sin(ang)
            if k == 0:
                pen.moveTo((x, y))
            else:
                pen.lineTo((x, y))
        pen.closePath()
        left = cx - rx
        if glyph_xMin is None or left < glyph_xMin:
            glyph_xMin = left
    return pen.glyph(), (glyph_xMin if glyph_xMin is not None else 0)


def build_psf_template(cols, rows, sub_w, sub_h, pitch, dot_glyph_name,
                       dot_radius_for_lsb):
    """One PSF centred at origin: solid hex-lattice core + 5
    concentric fade rings (2 @ 50%, 2 @ 33%, 1 @ 25%). Each
    pattern glyph references this PSF at every on sub-pixel centre
    instead of flattening dots per glyph. Returns (glyph, xMin)."""
    import math
    from fontTools.ttLib.tables._g_l_y_f import Glyph, GlyphComponent

    X = min(sub_w, sub_h)
    r_core = X / 3 + pitch / 2
    fade_rings = []
    for i in range(2):
        fade_rings.append((r_core + (i + 0.5) * pitch, 0.5))
    for i in range(2):
        fade_rings.append((r_core + (i + 2.5) * pitch, 1 / 3))
    fade_rings.append((r_core + 4.5 * pitch, 0.25))

    components = []
    xMin = None
    seen = set()

    def emit(x, y):
        nonlocal xMin
        ix_ = int(round(x))
        iy_ = int(round(y))
        key = (ix_, iy_)
        if key in seen:
            return
        seen.add(key)
        comp = GlyphComponent()
        comp.glyphName = dot_glyph_name
        comp.x = ix_
        comp.y = iy_
        comp.flags = 0x0004
        components.append(comp)
        ink_left = ix_ - int(round(dot_radius_for_lsb))
        if xMin is None or ink_left < xMin:
            xMin = ink_left

    # Hex-sample the core region.
    rmax = r_core + pitch
    iy = 0
    y = -rmax
    while y <= rmax:
        x_offset = (pitch / 2.0) if (iy % 2) else 0.0
        x = -rmax + x_offset
        while x <= rmax:
            if math.hypot(x, y) <= r_core:
                emit(x, y)
            x += pitch
        y += pitch * (math.sqrt(3) / 2.0)
        iy += 1

    # Concentric fade rings with alignment-breaking offsets.
    prev_n_kept = None
    theta0 = 0.0
    for ring_idx, (r, density) in enumerate(fade_rings):
        circumference = 2 * math.pi * r
        n_full = max(6, int(round(circumference / pitch)))
        n_kept = max(3, int(round(n_full * density)))
        if prev_n_kept is not None:
            theta0 += math.pi / n_kept
        prev_n_kept = n_kept
        for k in range(n_kept):
            theta = theta0 + k * 2 * math.pi / n_kept
            emit(r * math.cos(theta), r * math.sin(theta))

    g = Glyph()
    g.numberOfContours = -1
    g.components = components
    return g, (xMin if xMin is not None else 0)


def build_halftone_glyph_fast(pattern, cols, rows, sub_w, sub_h,
                              ascender, psf_glyph_name, psf_xmin_offset):
    """Pattern glyph as composite of PSF template refs at each on
    sp's centre. Much cheaper than flattening all dots into the
    glyph itself (~40× smaller file at typical sp counts)."""
    from fontTools.ttLib.tables._g_l_y_f import Glyph, GlyphComponent

    def is_on(sx, sy):
        return bool(pattern & (1 << (sy * cols + sx)))

    components = []
    xMin = None
    for sy in range(rows):
        for sx in range(cols):
            if not is_on(sx, sy):
                continue
            cx = int(round((sx + 0.5) * sub_w))
            cy = int(round(ascender - (sy + 0.5) * sub_h))
            comp = GlyphComponent()
            comp.glyphName = psf_glyph_name
            comp.x = cx
            comp.y = cy
            comp.flags = 0x0004
            components.append(comp)
            ink_left = cx + psf_xmin_offset  # psf_xmin_offset is the PSF's own xMin (negative for centred PSF)
            if xMin is None or ink_left < xMin:
                xMin = ink_left

    if not components:
        g = Glyph()
        g.numberOfContours = 0
        g.coordinates = []
        g.flags = []
        g.endPtsOfContours = []
        g.program = None
        return g, 0
    g = Glyph()
    g.numberOfContours = -1
    g.components = components
    return g, (xMin if xMin is not None else 0)


def build_halftone_glyph(pattern, cols, rows, sub_w, sub_h, ascender,
                         lattice_pts, pitch, dot_glyph_name,
                         dot_radius_for_lsb, penalty=2.5):
    """Composite glyph: one reference to the shared dot glyph at
    every kept lattice point. Kept points are those whose effective
    distance (to own or on-neighbour centre) is below the falloff
    threshold adjusted by a per-point dither mask.

    Returns (glyph, xMin) where xMin is the leftmost dot-centre x
    for hmtx lsb.
    """
    import math
    from fontTools.ttLib.tables._g_l_y_f import Glyph, GlyphComponent

    def is_on(sx, sy):
        if sx < 0 or sx >= cols or sy < 0 or sy >= rows:
            return False
        return bool(pattern & (1 << (sy * cols + sx)))

    # For each sub-pixel, its centre in font-units.
    def centre(sx, sy):
        cx = (sx + 0.5) * sub_w
        cy = ascender - (sy + 0.5) * sub_h
        return cx, cy

    # Keep a point if its min-distance to the centre of its own
    # sub-pixel OR any on cardinal neighbour (only sides that are
    # "on") is below the keep-radius, modulated by a Bayer-like
    # dither mask so outer points thin out gracefully.
    # Core (always kept) is a small blob at each sub-pixel centre.
    # The dither band extends from keep_base to keep_max and
    # determines the visible fade width. A wide band = visible
    # gradient; narrow band = hard edges.
    keep_base = 0.05 * min(sub_w, sub_h)
    # keep_max reaches 2 sub-pixels out in the min-dimension. With
    # the extended zero-out logic below (2nd-neighbour check), an
    # on sp's fade can extend visibly into the 2nd neighbour's
    # territory when that 2nd neighbour is also on.
    keep_max = 2.5 * min(sub_w, sub_h)

    # Per-lattice-point pseudorandom threshold in [0, 1). Hashed
    # from (ix, iy) via a low-discrepancy additive series (golden
    # ratios in 2D) so keeps/drops don't align into visible grid
    # rows or columns like the old 4×4 Bayer matrix did. Each
    # lattice point has the same threshold across all 32,768
    # glyphs so the overall dot distribution is stable as patterns
    # change (no scintillation at edges).
    def threshold(ix, iy):
        # Hash via bit-mixing (splitmix-style) on a linear combo
        # of ix and iy. Output uniformly distributed in [0, 1).
        h = (ix * 1999 + iy * 2999) & 0xFFFFFFFF
        h = ((h ^ (h >> 16)) * 0x85ebca6b) & 0xFFFFFFFF
        h = ((h ^ (h >> 13)) * 0xc2b2ae35) & 0xFFFFFFFF
        h = (h ^ (h >> 16)) & 0xFFFFFFFF
        return h / 0x100000000

    # Geometric PSF per on sp:
    # - Solid core: hex-lattice points within r_core, fully kept.
    # - Inner fade: 2 concentric rings at 50% density.
    # - Middle fade: 2 concentric rings at 33% density.
    # - Outer fade: 1 concentric ring at 25% density.
    # Each ring is rotated by a golden-angle offset so dots don't
    # align radially between rings.
    X = min(sub_w, sub_h)
    r_core = X / 3 + pitch / 2
    fade_rings = []
    for i in range(2):
        r = r_core + (i + 0.5) * pitch
        fade_rings.append((r, 0.5))
    for i in range(2):
        r = r_core + (i + 2.5) * pitch
        fade_rings.append((r, 1 / 3))
    fade_rings.append((r_core + 4.5 * pitch, 0.25))

    components = []
    xMin = None
    seen = set()  # dedupe dots at same integer (x, y)

    def emit(x, y):
        nonlocal xMin
        ix_ = int(round(x))
        iy_ = int(round(y))
        key = (ix_, iy_)
        if key in seen:
            return
        seen.add(key)
        comp = GlyphComponent()
        comp.glyphName = dot_glyph_name
        comp.x = ix_
        comp.y = iy_
        comp.flags = 0x0004
        components.append(comp)
        ink_left = ix_ - int(round(dot_radius_for_lsb))
        if xMin is None or ink_left < xMin:
            xMin = ink_left

    for sy in range(rows):
        for sx in range(cols):
            if not is_on(sx, sy):
                continue
            ox, oy = centre(sx, sy)
            # Core: hex-lattice sampling inside r_core.
            for (lx, ly, _ix, _iy) in lattice_pts:
                if math.hypot(lx - ox, ly - oy) <= r_core:
                    emit(lx, ly)
            # Fade rings: evenly-spaced dots on each ring, count
            # scaled by target density. Offset each ring's starting
            # angle so dots don't align radially between rings.
            # Strategy: offset ring N by half the dot spacing of
            # ring N-1, so ring N's dots sit between ring N-1's
            # dots radially. Cumulative offset builds in to break
            # alignments between all rings, not just adjacent ones.
            prev_n_kept = None
            theta0 = 0.0
            for ring_idx, (r, density) in enumerate(fade_rings):
                circumference = 2 * math.pi * r
                n_full = max(6, int(round(circumference / pitch)))
                n_kept = max(3, int(round(n_full * density)))
                if prev_n_kept is not None:
                    # Offset ring so kept dots land between
                    # previous ring's dots radially. Use current
                    # n_kept's spacing (so new offset lands at a
                    # ~half-way angular position for this ring).
                    theta0 += math.pi / n_kept
                prev_n_kept = n_kept
                for k in range(n_kept):
                    theta = theta0 + k * 2 * math.pi / n_kept
                    emit(ox + r * math.cos(theta), oy + r * math.sin(theta))

    if not components:
        # Empty glyph — MUST be a simple glyph, not a zero-component
        # composite (malformed in the TTF spec; crashes parsers).
        g = Glyph()
        g.numberOfContours = 0
        g.coordinates = []
        g.flags = []
        g.endPtsOfContours = []
        g.program = None
        return g, 0
    g = Glyph()
    g.numberOfContours = -1  # composite
    g.components = components
    return g, (xMin if xMin is not None else 0)


def patch_font(base_path, out_path, cols, rows, pua_base, name_suffix,
               halftone=False, dot_r_mult=0.75, penalty=2.5):
    font = TTFont(base_path)

    # --- Compute cell metrics in font units ----------------------------
    # All glyphs are monospace, advance-width carried by every glyph.
    # We use "space" as the canonical width (always present, always
    # one cell wide).
    hmtx = font["hmtx"]
    if "space" not in hmtx.metrics:
        raise SystemExit("base font has no 'space' glyph; cannot determine cell width")
    advance, _ = hmtx.metrics["space"]

    # Pango/VTE places glyphs in a cell whose vertical extent comes
    # from the LARGEST of several possible font metrics. Different
    # consumers use different combinations:
    #   - Some use hhea.ascent/descent.
    #   - Some use usWinAscent/usWinDescent.
    #   - Some use typoAscender + typoLineGap (linegap above).
    #   - VTE/cairo seems to use head.yMax/yMin — the bounding box
    #     of EVERY glyph in the font, including the deepest
    #     descenders (g/y/j/p) — which can be substantially larger.
    # Take the max of all of these so our glyphs fully fill whatever
    # cell box the renderer actually allocates. Any "over-extension"
    # past the visual cell is invisible (it's just outside the
    # rendered grid).
    hhea = font["hhea"]
    os2 = font["OS/2"]
    head = font["head"]
    ascender = max(
        hhea.ascent,
        os2.usWinAscent,
        os2.sTypoAscender + os2.sTypoLineGap,
        head.yMax,
    )
    descender = min(
        hhea.descent,
        -os2.usWinDescent,
        os2.sTypoDescender,
        head.yMin,
    )
    cell_height = ascender - descender

    sub_w = advance / cols
    sub_h = cell_height / rows

    # --- Build glyphs for every non-trivial pattern --------------------
    glyf = font["glyf"]
    cmap = font["cmap"]
    # fontTools lazily decompiles glyphs — `glyf.glyphs` only contains
    # glyphs that have been read, while `glyf.glyphOrder` lists all of
    # them. Access every original glyph once so both stay in sync when
    # we append new ones (otherwise the save-time assertion
    # `len(glyphOrder) == len(glyphs)` fires).
    for name in list(glyf.glyphOrder):
        _ = glyf[name]
    glyph_order = glyf.glyphOrder

    # Find a Unicode cmap subtable to update; prefer format 12 if
    # present (for codepoints > U+FFFF), otherwise add one.
    target_subtable = None
    for sub in cmap.tables:
        if sub.platformID == 3 and sub.platEncID == 10:
            target_subtable = sub
            break
    if target_subtable is None:
        from fontTools.ttLib.tables._c_m_a_p import CmapSubtable

        target_subtable = CmapSubtable.newSubtableClass(12)()
        target_subtable.platformID = 3
        target_subtable.platEncID = 10
        target_subtable.format = 12
        target_subtable.reserved = 0
        target_subtable.length = 0
        target_subtable.language = 0
        target_subtable.cmap = {}
        # Seed it with the BMP cmap so CJK / standard glyphs still
        # resolve when the OS picks this subtable.
        for sub in cmap.tables:
            if sub.isUnicode():
                target_subtable.cmap.update(sub.cmap)
                break
        cmap.tables.append(target_subtable)

    n_patterns = 1 << (cols * rows)
    base_glyph_count = len(glyf.glyphOrder)
    # Generate ALL patterns including 0 (all-empty) and allOn — using
    # the base font's space/█ would render with the base font's
    # smaller vertical extent, leaving visible gaps between
    # uniform-colour cells and the patched PUA cells. Generate
    # matching glyphs so the cell coverage is uniform regardless of
    # which pattern lands.
    new_glyph_count = n_patterns
    total = base_glyph_count + new_glyph_count
    if total > 65535:
        raise SystemExit(
            f"grid {cols}x{rows} → {new_glyph_count} new + "
            f"{base_glyph_count} base = {total} glyphs, exceeds "
            f"SFNT limit of 65,535. Try a smaller grid (e.g. 3x5 → "
            f"32,768 patterns) or a base font with fewer glyphs."
        )
    added = 0
    # Sub-pixel shapes use a point-spread-function approach: on sides
    # that face an "off" neighbour, the shape both shrinks inward
    # (falloff) and rounds its corners. Adjacent on-bits still merge
    # cleanly because merge-facing sides extend outward with overlap
    # and keep square corners.
    #
    # Tuned so isolated sub-pixels appear as near-circular blobs and
    # runs pool into smooth shapes.
    falloff = 0.18 * min(sub_w, sub_h)
    corner_r = 0.55 * min(sub_w, sub_h)
    const_inner = 50

    if halftone:
        # Hex lattice across the cell. Allow lattice points
        # arbitrarily close to cell edges (and let dots extend past
        # them). The overflow is covered by neighbour cells'
        # bg-fill during terminal rendering, so this is invisible —
        # but leaving gaps near edges was producing a clearly
        # visible white grid at cell boundaries.
        # Denser lattice for smoother PSF shapes. Each sub-pixel
        # gets ~30-40 lattice points instead of ~10-15 at pitch/4.
        # Trade: font size grows ~4× because each glyph has ~4× the
        # composite references.
        pitch = min(sub_w, sub_h) / 6.0
        # Radius > pitch/√3 ≈ 0.58P to close hex triangular gaps.
        # 0.75× gives clean overlap without being excessive.
        dot_radius = dot_r_mult * pitch
        bottom = ascender - cell_height
        lattice_pts = []
        y = ascender
        iy = 0
        while y >= bottom:
            x_offset = (pitch / 2.0) if (iy % 2) else 0.0
            x = x_offset
            ix = 0
            while x <= advance:
                lattice_pts.append((x, y, ix, iy))
                x += pitch
                ix += 1
            y -= pitch * (math.sqrt(3) / 2.0)
            iy += 1
        dot_name = "sbDot"
        glyf[dot_name] = build_dot_glyph(dot_radius)
        hmtx.metrics[dot_name] = (0, int(-dot_radius))
        # Build the PSF template glyph (all the dots for ONE on
        # sp centred at origin). Pattern glyphs reference this
        # template at each on sp's centre instead of flattening
        # all dots per glyph — dramatically shrinks the font file.
        psf_name = "sbPSF"
        glyf[psf_name], psf_xmin = build_psf_template(
            cols, rows, sub_w, sub_h, pitch, dot_name, dot_radius,
        )
        hmtx.metrics[psf_name] = (0, psf_xmin)
    if halftone:
        for pattern in range(n_patterns):
            name = f"sb{pattern:04X}"
            g, xMin = build_halftone_glyph_fast(
                pattern, cols, rows, sub_w, sub_h, ascender,
                psf_name, psf_xmin,
            )
            glyf[name] = g
            hmtx.metrics[name] = (advance, xMin)
            target_subtable.cmap[pua_base + pattern] = name
            added += 1
    else:
        # Regular 3x5 grid of ellipses. Each on sub-pixel draws a
        # filled ellipse at sub-pixel aspect. Adjacent on sub-
        # pixels also get bridging rectangles to fill the gaps
        # between ellipses so fg appears contiguous without bg
        # bleed at corners or boundaries.
        EL_SCALE = 1.18
        rx = EL_SCALE * sub_w / 2
        ry = EL_SCALE * sub_h / 2
        n_seg = 24

        def centre(sx, sy):
            return (sx + 0.5) * sub_w, ascender - (sy + 0.5) * sub_h

        for pattern in range(n_patterns):
            pen = TTGlyphPen(None)
            glyph_xMin = None

            def is_on(sx, sy):
                if sx < 0 or sx >= cols or sy < 0 or sy >= rows:
                    return False
                return bool(pattern & (1 << (sy * cols + sx)))

            def track_left(x):
                nonlocal glyph_xMin
                if glyph_xMin is None or x < glyph_xMin:
                    glyph_xMin = x

            # 1) Ellipses at each on sub-pixel centre.
            for sy in range(rows):
                for sx in range(cols):
                    if not is_on(sx, sy):
                        continue
                    cx, cy = centre(sx, sy)
                    for k in range(n_seg + 1):
                        ang = -(k / n_seg) * 2 * math.pi
                        x = cx + rx * math.cos(ang)
                        y = cy + ry * math.sin(ang)
                        if k == 0:
                            pen.moveTo((x, y))
                        else:
                            pen.lineTo((x, y))
                    pen.closePath()
                    track_left(cx - rx)

            # 2) Horizontal bridging rectangles: for each pair of
            # horizontally-adjacent on sub-pixels, fill the gap
            # between their centres vertically by ry.
            for sy in range(rows):
                for sx in range(cols - 1):
                    if is_on(sx, sy) and is_on(sx + 1, sy):
                        cx1, cy1 = centre(sx, sy)
                        cx2, _ = centre(sx + 1, sy)
                        # CW: BL → TL → TR → BR.
                        pen.moveTo((cx1, cy1 - ry))
                        pen.lineTo((cx1, cy1 + ry))
                        pen.lineTo((cx2, cy1 + ry))
                        pen.lineTo((cx2, cy1 - ry))
                        pen.closePath()
                        track_left(cx1)

            # 3) Vertical bridging rectangles.
            for sx in range(cols):
                for sy in range(rows - 1):
                    if is_on(sx, sy) and is_on(sx, sy + 1):
                        cx, cy1 = centre(sx, sy)
                        _, cy2 = centre(sx, sy + 1)
                        # cy2 < cy1 (y-up). Fill rect width 2*rx.
                        pen.moveTo((cx - rx, cy2))
                        pen.lineTo((cx - rx, cy1))
                        pen.lineTo((cx + rx, cy1))
                        pen.lineTo((cx + rx, cy2))
                        pen.closePath()
                        track_left(cx - rx)

            # 4) 2x2 corner fill: when a 2×2 block of sub-pixels
            # is fully on, fill the square between their four
            # centres so the 4-way corner gap closes completely.
            for sy in range(rows - 1):
                for sx in range(cols - 1):
                    if (is_on(sx, sy) and is_on(sx + 1, sy) and
                        is_on(sx, sy + 1) and is_on(sx + 1, sy + 1)):
                        cx1, cy1 = centre(sx, sy)
                        cx2, _ = centre(sx + 1, sy)
                        _, cy2 = centre(sx, sy + 1)
                        pen.moveTo((cx1, cy2))
                        pen.lineTo((cx1, cy1))
                        pen.lineTo((cx2, cy1))
                        pen.lineTo((cx2, cy2))
                        pen.closePath()
                        track_left(cx1)

            name = f"sb{pattern:04X}"
            glyf[name] = pen.glyph()
            lsb = glyph_xMin if glyph_xMin is not None else 0
            hmtx.metrics[name] = (advance, lsb)
            target_subtable.cmap[pua_base + pattern] = name
            added += 1

    # B2 prototype: half-intensity test glyphs at pua_base + 0xA000..
    # All three render the "all-on" binary pattern, but with
    # different ellipse area scales to test whether shape-area
    # modulation produces perceived intermediate density WITHOUT the
    # speckle that halftone's dot-cluster density produces.
    #
    # Each test glyph is the full 3x5 grid of ellipses at a reduced
    # scale, with NO bridging rectangles. The gaps between ellipses
    # let bg show through; the ellipse outlines themselves are
    # rasterizer-AA'd (no dithering), so edges should be smooth.
    #
    # Codepoints:
    #   pua_base + 0xA000  → reference: ellipses at EL_SCALE, WITH bridges
    #                        (identical to sb7FFF, for pipeline check)
    #   pua_base + 0xA001  → 70% ellipse scale (~49% area), no bridges
    #   pua_base + 0xA002  → 50% ellipse scale (~25% area), no bridges
    #
    # A2-B2 test strategy: set fg = target colour, bg = darker colour,
    # render the three test codepoints in sequence. The first should
    # look solid fg; the second should look like ~50% mix of fg/bg;
    # the third should look darker still. If 0xA001 looks smoothly
    # half-intensity (not speckled), B2 via shape-area modulation is
    # viable.
    if not halftone:
        # Micro-dot test glyphs at 0xA003, 0xA004. These fill the
        # ENTIRE cell with a grid of tiny filled squares at ~16-24
        # design unit scale (sub-output-pixel at any reasonable font
        # size, since 1 em ≈ 16-24px → 1 px ≈ 85-128 design units).
        # Density controlled by which grid positions are filled.
        # Goal: rasterizer AA converts dot coverage → smooth grey,
        # no visible structure (unlike ellipse-scaling which gave
        # a visible dot grid).
        # Uniform grid of tiny filled squares. The visible grey level
        # depends on INK COVERAGE (fraction of area that is ink),
        # which the rasterizer converts via sRGB gamma to perceived
        # lightness. For a target perceived lightness L in [0,1]
        # (0 = black, 1 = white), the required coverage is:
        #     coverage = (1 - L) ** 2.2  (approx sRGB gamma)
        # where coverage is fraction of area painted. Dot side
        # length d and grid pitch p give coverage = (d/p)².
        # So d/p = sqrt(coverage) = (1 - L)^1.1.
        #
        # Pitch ≈ one output pixel (128 units at 16pt). Each dot is
        # sized to occupy a fraction of its grid cell that matches
        # the target coverage. This mirrors how DejaVu's built-in
        # ▒/░/▓ glyphs are designed (~30 contours of output-pixel-
        # scale shapes, not thousands of sub-pixel features). The
        # rasterizer's AA converts partial-coverage pixels smoothly.
        grid_pitch = 128
        cell_w_units = cols * sub_w
        cell_h_units = rows * sub_h
        cell_y0 = ascender - cell_h_units

        def emit_microdot_glyph(coverage):
            """Fill cell edge-to-edge with a staggered grid of
            squares at the specified linear ink coverage (0..1+).
            coverage > 1 produces overlapping dots (used for very
            dark greys — matches how DejaVu's ▓ glyph is drawn)."""
            pen = TTGlyphPen(None)
            if coverage <= 0:
                return pen.glyph()
            dot_size = grid_pitch * math.sqrt(coverage)
            if dot_size < 0.5:
                return pen.glyph()
            x_max = cell_w_units
            y_max = cell_y0 + cell_h_units
            row = 0
            y = cell_y0
            while y < y_max:
                # Stagger every other row by half-pitch to break
                # straight-line alignment patterns.
                x_offset = (grid_pitch / 2) if (row % 2) else 0.0
                x = x_offset - grid_pitch  # start before left edge
                while x < x_max:
                    x0 = max(x, 0)
                    x1 = min(x + dot_size, x_max)
                    y0 = max(y, cell_y0)
                    y1 = min(y + dot_size, y_max)
                    if x1 > x0 and y1 > y0:
                        pen.moveTo((x0, y0))
                        pen.lineTo((x0, y1))
                        pen.lineTo((x1, y1))
                        pen.lineTo((x1, y0))
                        pen.closePath()
                    x += grid_pitch
                y += grid_pitch
                row += 1
            return pen.glyph()

        # Test variants matched to DejaVu built-in shade glyph
        # coverages (measured: ░=21.6%, ▒=58.4%, ▓≈100%). If these
        # three render as smooth greys matching ░/▒/▓ visually,
        # the micro-dot technique is validated and coverage-to-
        # lightness is calibrated.
        microdot_variants = [
            (0xA003, 0.22),  # should look like ░
            (0xA004, 0.58),  # should look like ▒
            (0xA005, 0.90),  # should look like ▓ (cap at 0.9 to
                             # stay within a single grid layer)
        ]
        for cp_offset, coverage in microdot_variants:
            g = emit_microdot_glyph(coverage)
            name = f"sbt{cp_offset:04X}"
            glyf[name] = g
            hmtx.metrics[name] = (advance, 0)
            target_subtable.cmap[pua_base + cp_offset] = name
            added += 1
        print(f"  (+ 3 B2 micro-dot variants at +0xA003..0xA005)")

        # Micro-dot-PSF pattern glyphs. Each sub-pixel of a pattern
        # is rendered as a micro-dot field within its sub-pixel
        # rectangle, at a specified coverage. At coverage=1.0 the
        # sub-pixel is fully inked (same perceived intensity as a
        # solid fill, but with rasterizer-AA'd edges from many
        # small features instead of one large ellipse outline).
        # At coverage<1.0 the sub-pixel is partially lit — gives
        # genuine intermediate intensity per sub-pixel.
        #
        # Goal: compare against the ellipse-based patterns to see
        # if this approach gives smoother cell-boundary behaviour.
        sp_pitch = 96  # design units per micro-dot grid cell within a sub-pixel
        def emit_subpixel_microdots(pen, sx, sy, coverage):
            """Paint sub-pixel (sx, sy) with a micro-dot field at
            specified coverage. Dots are placed at sp_pitch grid
            spacing inside the sub-pixel's rectangle, sized by
            sqrt(coverage) of pitch."""
            if coverage <= 0:
                return
            dot_size = sp_pitch * math.sqrt(min(coverage, 1.0))
            if dot_size < 0.5:
                return
            # Sub-pixel rectangle in font coordinates
            sp_x0 = sx * sub_w
            sp_x1 = (sx + 1) * sub_w
            sp_y1 = ascender - sy * sub_h
            sp_y0 = sp_y1 - sub_h
            # Grid inside the sub-pixel, centred so dots are
            # distributed symmetrically.
            dots_x = max(1, int((sp_x1 - sp_x0) / sp_pitch))
            dots_y = max(1, int((sp_y1 - sp_y0) / sp_pitch))
            step_x = (sp_x1 - sp_x0) / dots_x
            step_y = (sp_y1 - sp_y0) / dots_y
            for gy in range(dots_y):
                for gx in range(dots_x):
                    cx = sp_x0 + (gx + 0.5) * step_x
                    cy = sp_y0 + (gy + 0.5) * step_y
                    x0 = cx - dot_size / 2
                    y0 = cy - dot_size / 2
                    x1 = x0 + dot_size
                    y1 = y0 + dot_size
                    pen.moveTo((x0, y0))
                    pen.lineTo((x0, y1))
                    pen.lineTo((x1, y1))
                    pen.lineTo((x1, y0))
                    pen.closePath()

        # A: all-on micro-dot-PSF pattern at per-sub-pixel coverages
        # 1.0, 0.75, 0.50, 0.25 — to see how per-sub-pixel density
        # looks, and whether coverage=1.0 matches ellipse visually.
        microdot_psf_variants = [
            (0xA010, 1.00),
            (0xA011, 0.75),
            (0xA012, 0.50),
            (0xA013, 0.25),
        ]
        for cp_offset, sp_cov in microdot_psf_variants:
            pen = TTGlyphPen(None)
            for sy in range(rows):
                for sx in range(cols):
                    emit_subpixel_microdots(pen, sx, sy, sp_cov)
            name = f"sbt{cp_offset:04X}"
            glyf[name] = pen.glyph()
            hmtx.metrics[name] = (advance, 0)
            target_subtable.cmap[pua_base + cp_offset] = name
            added += 1

        # B: linear gradient glyphs — fill the whole cell with a
        # micro-dot density that varies across the cell. Four
        # directions (L→R, T→B, TL→BR, TR→BL) × 3 intensity spans
        # (0→50%, 0→100%, 50→100%). 12 glyphs at 0xA020..0xA02B.
        def emit_gradient_glyph(dir_vec, cov_lo, cov_hi, pitch=96):
            """Fill the whole cell with micro-dots whose coverage
            varies linearly along dir_vec ((dx, dy), unit vector).
            At one end (dir=0) coverage is cov_lo, at the other
            (dir=1) it is cov_hi."""
            pen = TTGlyphPen(None)
            # Cell bounds
            cx_span = cols * sub_w
            cy_span = rows * sub_h
            cy_top = ascender
            # Walk a micro-dot grid across the whole cell
            dots_x = max(1, int(cx_span / pitch))
            dots_y = max(1, int(cy_span / pitch))
            step_x = cx_span / dots_x
            step_y = cy_span / dots_y
            for gy in range(dots_y):
                for gx in range(dots_x):
                    cx = (gx + 0.5) * step_x
                    cy_center_from_top = (gy + 0.5) * step_y
                    cy_center = cy_top - cy_center_from_top
                    # Normalised position in cell [0, 1]
                    u = (gx + 0.5) / dots_x
                    v = (gy + 0.5) / dots_y
                    # Project onto dir_vec to get gradient t in [0, 1]
                    t = u * dir_vec[0] + v * dir_vec[1]
                    # Clamp
                    if t < 0: t = 0
                    if t > 1: t = 1
                    coverage = cov_lo + t * (cov_hi - cov_lo)
                    if coverage <= 0:
                        continue
                    dot_size = pitch * math.sqrt(min(coverage, 1.0))
                    if dot_size < 0.5:
                        continue
                    x0 = cx - dot_size / 2
                    y0 = cy_center - dot_size / 2
                    x1 = x0 + dot_size
                    y1 = y0 + dot_size
                    pen.moveTo((x0, y0))
                    pen.lineTo((x0, y1))
                    pen.lineTo((x1, y1))
                    pen.lineTo((x1, y0))
                    pen.closePath()
            return pen.glyph()

        # Directions as (dx, dy) where +dx = right, +dy = down (in
        # grid-u/v). Since rows grow downward from top, we express
        # gradients in u,v ∈ [0,1] with v=0 at cell top.
        inv_sqrt2 = 1.0 / math.sqrt(2.0)
        gradient_specs = [
            # (cp_offset, dir_vec, cov_lo, cov_hi, label)
            (0xA020, (1.0, 0.0), 0.0, 0.5, "L→R 0→0.5"),
            (0xA021, (1.0, 0.0), 0.0, 1.0, "L→R 0→1.0"),
            (0xA022, (1.0, 0.0), 0.5, 1.0, "L→R 0.5→1.0"),
            (0xA023, (0.0, 1.0), 0.0, 0.5, "T→B 0→0.5"),
            (0xA024, (0.0, 1.0), 0.0, 1.0, "T→B 0→1.0"),
            (0xA025, (0.0, 1.0), 0.5, 1.0, "T→B 0.5→1.0"),
            (0xA026, (inv_sqrt2, inv_sqrt2), 0.0, 0.5, "TL→BR 0→0.5"),
            (0xA027, (inv_sqrt2, inv_sqrt2), 0.0, 1.0, "TL→BR 0→1.0"),
            (0xA028, (inv_sqrt2, inv_sqrt2), 0.5, 1.0, "TL→BR 0.5→1.0"),
            (0xA029, (-inv_sqrt2, inv_sqrt2), 0.0, 0.5, "TR→BL 0→0.5"),
            (0xA02A, (-inv_sqrt2, inv_sqrt2), 0.0, 1.0, "TR→BL 0→1.0"),
            (0xA02B, (-inv_sqrt2, inv_sqrt2), 0.5, 1.0, "TR→BL 0.5→1.0"),
        ]
        for cp_offset, dir_vec, cov_lo, cov_hi, _label in gradient_specs:
            # For TR→BL the dir_vec's x is negative; we want t in
            # [0, 1] across the cell, so shift by adding -dx*0 + 1
            # when dx<0 (so t=0 at top-right, t=1 at bottom-left).
            if dir_vec[0] < 0:
                # Remap: t = (1 - u)*|dx| + v*dy, unit-normalised
                # — this is equivalent to using u' = 1-u in the
                # original formula. Implement by passing adjusted vec.
                adj_dir = (-dir_vec[0], dir_vec[1])
                # But use u' = 1-u manually in a custom emit:
                pen = TTGlyphPen(None)
                pitch = 96
                cx_span = cols * sub_w
                cy_span = rows * sub_h
                cy_top = ascender
                dots_x = max(1, int(cx_span / pitch))
                dots_y = max(1, int(cy_span / pitch))
                step_x = cx_span / dots_x
                step_y = cy_span / dots_y
                for gy in range(dots_y):
                    for gx in range(dots_x):
                        cx = (gx + 0.5) * step_x
                        cy_center = cy_top - (gy + 0.5) * step_y
                        u = (gx + 0.5) / dots_x
                        v = (gy + 0.5) / dots_y
                        t = (1.0 - u) * adj_dir[0] + v * adj_dir[1]
                        if t < 0: t = 0
                        if t > 1: t = 1
                        coverage = cov_lo + t * (cov_hi - cov_lo)
                        if coverage <= 0:
                            continue
                        dot_size = pitch * math.sqrt(min(coverage, 1.0))
                        if dot_size < 0.5:
                            continue
                        x0 = cx - dot_size / 2
                        y0 = cy_center - dot_size / 2
                        x1 = x0 + dot_size
                        y1 = y0 + dot_size
                        pen.moveTo((x0, y0))
                        pen.lineTo((x0, y1))
                        pen.lineTo((x1, y1))
                        pen.lineTo((x1, y0))
                        pen.closePath()
                g = pen.glyph()
            else:
                g = emit_gradient_glyph(dir_vec, cov_lo, cov_hi)
            name = f"sbt{cp_offset:04X}"
            glyf[name] = g
            hmtx.metrics[name] = (advance, 0)
            target_subtable.cmap[pua_base + cp_offset] = name
            added += 1
        print(f"  (+ 4 micro-dot PSF patterns at +0xA010..0xA013)")
        print(f"  (+ 12 gradient glyphs at +0xA020..0xA02B)")

        test_variants = [
            (0xA000, 1.0, True),   # reference: full scale, with bridges
            (0xA001, 0.70, False), # ~50% area, no bridges
            (0xA002, 0.50, False), # ~25% area, no bridges
        ]
        for cp_offset, area_mult, with_bridges in test_variants:
            pen = TTGlyphPen(None)
            glyph_xMin = None
            t_rx = EL_SCALE * area_mult * sub_w / 2
            t_ry = EL_SCALE * area_mult * sub_h / 2
            for sy in range(rows):
                for sx in range(cols):
                    cx, cy = (sx + 0.5) * sub_w, ascender - (sy + 0.5) * sub_h
                    for k in range(n_seg + 1):
                        ang = -(k / n_seg) * 2 * math.pi
                        x = cx + t_rx * math.cos(ang)
                        y = cy + t_ry * math.sin(ang)
                        if k == 0:
                            pen.moveTo((x, y))
                        else:
                            pen.lineTo((x, y))
                    pen.closePath()
                    left = cx - t_rx
                    if glyph_xMin is None or left < glyph_xMin:
                        glyph_xMin = left
            if with_bridges:
                for sy in range(rows):
                    for sx in range(cols - 1):
                        cx1, cy1 = (sx + 0.5) * sub_w, ascender - (sy + 0.5) * sub_h
                        cx2 = (sx + 1.5) * sub_w
                        pen.moveTo((cx1, cy1 - t_ry))
                        pen.lineTo((cx1, cy1 + t_ry))
                        pen.lineTo((cx2, cy1 + t_ry))
                        pen.lineTo((cx2, cy1 - t_ry))
                        pen.closePath()
                for sx in range(cols):
                    for sy in range(rows - 1):
                        cx, cy1 = (sx + 0.5) * sub_w, ascender - (sy + 0.5) * sub_h
                        cy2 = ascender - (sy + 1.5) * sub_h
                        pen.moveTo((cx - t_rx, cy2))
                        pen.lineTo((cx - t_rx, cy1))
                        pen.lineTo((cx + t_rx, cy1))
                        pen.lineTo((cx + t_rx, cy2))
                        pen.closePath()
            name = f"sbt{cp_offset:04X}"
            glyf[name] = pen.glyph()
            lsb = glyph_xMin if glyph_xMin is not None else 0
            hmtx.metrics[name] = (advance, lsb)
            target_subtable.cmap[pua_base + cp_offset] = name
            added += 1
        print(f"  (of which 3 B2 test variants at +0xA000..0xA002)")

    # Gradient templates (halftone only). Each gradient occupies a
    # codepoint in the reserved range pua_base + 0x8000 + i. The
    # encoder matches source cells against these in addition to the
    # binary patterns — gradients reproduce smooth ramps that no
    # 2-colour binary pattern can express.
    if halftone:
        gradients = _build_gradient_set(cols, rows)
        for i, density_fn in enumerate(gradients):
            name = f"sg{i:02X}"
            g, xMin = build_gradient_glyph(
                density_fn, cols, rows, sub_w, sub_h, ascender,
                lattice_pts, pitch, dot_name, dot_radius,
            )
            glyf[name] = g
            hmtx.metrics[name] = (advance, xMin)
            target_subtable.cmap[pua_base + 0x8000 + i] = name
            added += 1
        print(f"  (of which {len(gradients)} gradient templates)")

    # glyph_order is glyf.glyphOrder by reference; propagate to the
    # font-level order so all other tables see the new glyph names.
    font.setGlyphOrder(glyph_order)

    # --- Rename so the patched font shows up as a distinct family -----
    rename_font(font, name_suffix)

    font.save(out_path)
    print(f"wrote {out_path} (+{added} new glyphs)")


def rename_font(font, suffix):
    """Append a suffix to family/full/PostScript names so the patched
    font shows up alongside the original instead of replacing it in
    fontconfig's index."""
    name_table = font["name"]
    new_records = []
    for record in name_table.names:
        if record.nameID in (1, 4, 6, 16, 21):
            try:
                value = record.toUnicode()
            except Exception:
                continue
            if record.nameID == 6:
                # PostScript name — no spaces allowed, append suffix
                # camel-cased.
                value = value + suffix.replace(" ", "")
            else:
                value = patched_name(value, suffix)
            new_records.append(
                makeName(
                    value,
                    record.nameID,
                    record.platformID,
                    record.platEncID,
                    record.langID,
                )
            )
        else:
            new_records.append(record)
    name_table.names = new_records


def main():
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    p.add_argument("--base", required=True, help="path to base TTF/OTF")
    p.add_argument(
        "--output",
        help="output TTF path. Defaults to <base-stem><name-suffix>.ttf "
        "next to the base font (e.g. DejaVuSansMono.ttf → "
        "DejaVuSansMonoScroll.ttf).",
    )
    p.add_argument(
        "--grid",
        default="3x5",
        help="sub-pixel grid as WxH. Default 3x5 (15 sub-pixels per "
        "cell, 32,768 patterns, near-square sub-cells, fits SFNT). "
        "Other useful options: 3x4 (4,096 patterns, easier on the "
        "patcher) or 2x4 (octant — 256 patterns).",
    )
    p.add_argument(
        "--pua-base",
        default="0x100000",
        help="first PUA codepoint to use (default 0x100000 = PUA-B "
        "start; chosen over PUA-A because Nerd Fonts clash heavily "
        "with PUA-A and would override our glyphs in fontconfig "
        "fallback)",
    )
    p.add_argument(
        "--name-suffix",
        default="Scroll",
        help="appended to family / full / PS names so the patched font "
        "shows up distinctly (default 'Scroll')",
    )
    p.add_argument(
        "--halftone",
        action="store_true",
        help="experimental: render each sub-pixel as a halftone dot "
        "cluster on a shared hex lattice (smoother gradients, larger "
        "font file). Default is the filled PSF-style shape.",
    )
    p.add_argument(
        "--halftone-dot-r", type=float, default=0.75,
        help="halftone dot radius as multiple of lattice pitch. "
        "Higher = more overlap/denser fill. Default 0.75.",
    )
    p.add_argument(
        "--halftone-penalty", type=float, default=2.5,
        help="halftone off-neighbour axis penalty. Higher = sharper "
        "cutoff at sub-pixel boundaries against off neighbours. "
        "Default 2.5.",
    )
    args = p.parse_args()

    cols, rows = parse_grid(args.grid)
    pua_base = int(args.pua_base, 0)
    if not os.path.exists(args.base):
        sys.exit(f"base font not found: {args.base}")

    output = args.output
    if not output:
        base_dir = os.path.dirname(os.path.abspath(args.base))
        base_stem, base_ext = os.path.splitext(os.path.basename(args.base))
        suffix_for_filename = args.name_suffix.replace(" ", "")
        filename = f"{base_stem}{suffix_for_filename}{base_ext or '.ttf'}"
        # Prefer next to the base font; fall back to CWD if that dir
        # isn't writable (typical for system font dirs like
        # /usr/share/fonts).
        if os.access(base_dir, os.W_OK):
            output = os.path.join(base_dir, filename)
        else:
            output = os.path.join(os.getcwd(), filename)
            print(
                f"note: {base_dir} is not writable, using CWD for output",
                file=sys.stderr,
            )
        print(f"output (default): {output}")

    patch_font(args.base, output, cols, rows, pua_base,
               args.name_suffix, halftone=args.halftone,
               dot_r_mult=args.halftone_dot_r,
               penalty=args.halftone_penalty)


if __name__ == "__main__":
    main()
