#!/usr/bin/env python3
"""fineblocks v2 patcher — extend a base TTF/OTF with v2 structural
glyphs according to the vocabulary JSON from v2-shape-vocab.py.

Per phase 1 defaults:
  - D1: emit Go codegen file with codepoint<->mask table
  - D3: 3x5 grid
  - D6: separate TTF (family suffix "ScrollV2") so v1 and v2 can coexist

The glyph geometry uses the same ellipse-with-bridges style as
v1 (visually consistent); only the codepoint layout and the
curated glyph set differ.

Usage:
  v2-patcher.py --base <font.ttf> --vocab <vocab.json>
                [--output <font.ttf>] [--go-out <file.go>]

If --output is omitted, writes to <base-stem>ScrollV2.ttf next to
the base font (falling back to CWD if that dir isn't writable).
If --go-out is omitted, writes to scroll/internal/imgproto/v2_patterns.go.
"""

import argparse
import json
import math
import os
import sys
from pathlib import Path

from fontTools.ttLib import TTFont, newTable
from fontTools.ttLib.tables._n_a_m_e import makeName
from fontTools.pens.ttGlyphPen import TTGlyphPen

# Grid — set from CLI --grid or vocab meta.
COLS = 3
ROWS = 5

# Single codepoint layout. Only one grid is active at a time —
# regenerate vocab + patcher + encoder to switch. Sizes chosen
# to stay within PUA-B (plane 16 ends at 0x10FFFD). Phase 1/2a
# observed usage guided the budget per class.
# v2 replaces v1 in PUA-B (they can't coexist at 3x5 with variants;
# 32,768 binary patterns + variants doesn't fit from 0x108100).
# Binary uses pattern-indexed codepoints 0x100000..0x107FFF; variants
# live above at 0x108000+.
V2_BASE = 0x100000

# Binary entries: codepoint = V2_BASE + pattern (direct indexing,
# same as v1). For 3x5: 0x100000..0x107FFF.
# Variants: start at BINARY_END = V2_BASE + 2^bits.
V2_OFFSETS = {
    'class0':    None,  # not used — class-0 entries ship as binary masks
    'class1':    None,  # not used — class-1 entries ship as binary masks
    'class2':    None,  # not used — class-2 entries ship as binary masks
    # Variant ranges start at BINARY_END and are computed per-grid in main().
    'soft':      None,
    'wsoft':     None,
    'shapegrad': None,
}


def get_class_bases(cols, rows):
    """Return codepoint layout for the given grid.

    Binary entries use direct pattern-indexed codepoints:
        cp = V2_BASE + pattern  for any pattern in [0, 2^bits)
    Variant ranges start just above the binary block and are
    sized to fit within PUA-B (plane 16, ending at 0x10FFFD).

    Layout check: binary_end + total_variants must be <= 0x10FFFE.
    For 3x5: binary_end = 0x108000. Available for variants: 32,766.
    """
    n_bits = cols * rows
    binary_size = 1 << n_bits
    binary_end = V2_BASE + binary_size
    pua_b_cap = 0x10FFFE
    if binary_end > pua_b_cap:
        sys.exit(f"error: grid {cols}x{rows} has 2^{n_bits} = {binary_size:,} "
                 f"binary patterns; binary block alone overflows PUA-B "
                 f"(ends at 0x{pua_b_cap:x}). Only 3x5 (32,768) fits.")
    # Variants share the space from binary_end to pua_b_cap.
    # Allocate by expected size at 3x5 (~4K soft, ~4K wsoft, ~12K sgrad).
    # Leave room for each to grow modestly.
    variant_budget = pua_b_cap - binary_end
    soft_slots = 0x1800      # 6144
    wsoft_slots = 0x1800     # 6144
    # Remaining for shapegrad; fail if it goes negative
    sgrad_slots = variant_budget - soft_slots - wsoft_slots
    if sgrad_slots < 0x2000:
        sys.exit(f"error: insufficient PUA-B space for variants at "
                 f"{cols}x{rows} grid")
    return {
        'binary':     V2_BASE,
        'binary_end': binary_end,
        'soft':       binary_end,
        'wsoft':      binary_end + soft_slots,
        'shapegrad':  binary_end + soft_slots + wsoft_slots,
        'shapegrad_end': pua_b_cap,  # hard boundary check at emit time
    }


def patched_name(value, suffix):
    # Same strategy as v1 patcher: append suffix to the family / full
    # names so v1 and v2 coexist.
    suffix = suffix.strip()
    if suffix in value:
        return value
    return f"{value} {suffix}"


def rename_font(font, suffix):
    name_table = font["name"]
    new_records = []
    for record in name_table.names:
        if record.nameID in (1, 4, 6, 16, 21):
            try:
                value = record.toUnicode()
            except Exception:
                continue
            if record.nameID == 6:
                value = value + suffix.replace(" ", "")
            else:
                value = patched_name(value, suffix)
            new_records.append(
                makeName(value, record.nameID, record.platformID,
                         record.platEncID, record.langID)
            )
        else:
            new_records.append(record)
    name_table.names = new_records


def build_pattern_glyph(pattern, cols, rows, sub_w, sub_h, ascender,
                       el_scale=1.18, n_seg=24):
    """Render a 3x5 binary pattern as ellipse-and-bridges geometry.
    Returns (glyph, xMin)."""
    rx = el_scale * sub_w / 2
    ry = el_scale * sub_h / 2
    pen = TTGlyphPen(None)
    glyph_xMin = None

    def centre(sx, sy):
        return (sx + 0.5) * sub_w, ascender - (sy + 0.5) * sub_h

    def is_on(sx, sy):
        if sx < 0 or sx >= cols or sy < 0 or sy >= rows:
            return False
        return bool(pattern & (1 << (sy * cols + sx)))

    def track_left(x):
        nonlocal glyph_xMin
        if glyph_xMin is None or x < glyph_xMin:
            glyph_xMin = x

    # 1) Ellipses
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

    # 2) Horizontal bridges
    for sy in range(rows):
        for sx in range(cols - 1):
            if is_on(sx, sy) and is_on(sx + 1, sy):
                cx1, cy1 = centre(sx, sy)
                cx2, _ = centre(sx + 1, sy)
                pen.moveTo((cx1, cy1 - ry))
                pen.lineTo((cx1, cy1 + ry))
                pen.lineTo((cx2, cy1 + ry))
                pen.lineTo((cx2, cy1 - ry))
                pen.closePath()
                track_left(cx1)

    # 3) Vertical bridges
    for sx in range(cols):
        for sy in range(rows - 1):
            if is_on(sx, sy) and is_on(sx, sy + 1):
                cx, cy1 = centre(sx, sy)
                _, cy2 = centre(sx, sy + 1)
                pen.moveTo((cx - rx, cy2))
                pen.lineTo((cx - rx, cy1))
                pen.lineTo((cx + rx, cy1))
                pen.lineTo((cx + rx, cy2))
                pen.closePath()
                track_left(cx - rx)

    # 4) 2x2 corner fills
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

    return pen.glyph(), (glyph_xMin if glyph_xMin is not None else 0)


def build_gradient_glyph(coverages, cols, rows, sub_w, sub_h, ascender,
                          grid_pitch=128, dot_overlap=1.0,
                          dot_shape='square'):
    """Render a per-sub-pixel-coverage glyph as a uniform micro-dot
    field where each sub-pixel's grid cells get dots sized for its
    target coverage. The rasterizer's alpha AA converts local
    coverage → perceived intensity, giving smooth intermediate
    greys when the glyph is drawn with fg≠bg.

    coverages: list of floats, length = cols*rows, each in [0, 1]
    grid_pitch: in font units — ~128 at 16pt rendering keeps dots
                at ~1 output pixel (validated by B2 prototype).
    dot_overlap: multiplier on dot_size. 1.0 = dots just touch at
                 coverage=1.0 (current behaviour). >1.0 = dots
                 overlap their neighbours, eliminating the visible
                 grid texture by producing continuous ink at
                 solid regions. 1.15-1.3 is a typical range for
                 softer rendering without blurring detail.
    Returns (glyph, xMin).
    """
    pen = TTGlyphPen(None)
    glyph_xMin = None

    for sy in range(rows):
        for sx in range(cols):
            c = coverages[sy * cols + sx]
            if c <= 0:
                continue
            # Sub-pixel bounding box in font coordinates
            sp_x0 = sx * sub_w
            sp_x1 = (sx + 1) * sub_w
            sp_y1 = ascender - sy * sub_h
            sp_y0 = sp_y1 - sub_h
            # How many dot-grid cells fit in this sub-pixel
            nx_cells = max(1, int((sp_x1 - sp_x0) / grid_pitch))
            ny_cells = max(1, int((sp_y1 - sp_y0) / grid_pitch))
            step_x = (sp_x1 - sp_x0) / nx_cells
            step_y = (sp_y1 - sp_y0) / ny_cells
            dot_size = min(step_x, step_y) * math.sqrt(min(c, 1.0))
            dot_size *= dot_overlap
            if dot_size < 0.5:
                continue
            r = dot_size / 2
            for iy in range(ny_cells):
                for ix in range(nx_cells):
                    cx = sp_x0 + (ix + 0.5) * step_x
                    cy = sp_y0 + (iy + 0.5) * step_y
                    if dot_shape == 'circle':
                        # Approximate circle with 8-segment polygon.
                        # Cheaper than Bézier (fewer points) but still
                        # round enough to visibly differ from squares.
                        # 8 segments: ~2.5× square's 4 points vs ~3×
                        # for Béziers.
                        import math as _math
                        n_seg = 8
                        for k in range(n_seg):
                            ang = -k * 2 * _math.pi / n_seg
                            x = cx + r * _math.cos(ang)
                            y = cy + r * _math.sin(ang)
                            if k == 0:
                                pen.moveTo((x, y))
                            else:
                                pen.lineTo((x, y))
                        pen.closePath()
                    else:  # square
                        x0 = cx - r
                        y0 = cy - r
                        x1 = cx + r
                        y1 = cy + r
                        pen.moveTo((x0, y0))
                        pen.lineTo((x0, y1))
                        pen.lineTo((x1, y1))
                        pen.lineTo((x1, y0))
                        pen.closePath()
                    if glyph_xMin is None or (cx - r) < glyph_xMin:
                        glyph_xMin = cx - r
    return pen.glyph(), (glyph_xMin if glyph_xMin is not None else 0)


def mask_to_coverages(mask, cols, rows):
    """Convert a binary mask to a coverage array: on bits → 1.0,
    off bits → 0.0. Used by --micro-dots to render binary glyphs
    via the same micro-dot path as soft/gradient glyphs."""
    return [1.0 if mask & (1 << i) else 0.0 for i in range(cols * rows)]


def patch_font(base_path, out_path, vocab, name_suffix="ScrollV2",
               micro_dots=False, grid_pitch=128, dot_overlap=1.0,
               dot_shape='square'):
    font = TTFont(base_path)
    glyf = font["glyf"]
    hmtx = font["hmtx"]
    cmap = font["cmap"]
    hhea = font["hhea"]
    os2 = font["OS/2"]
    head = font["head"]

    ascender = max(hhea.ascent, os2.usWinAscent,
                   os2.sTypoAscender + os2.sTypoLineGap, head.yMax)
    descender = min(hhea.descent, -os2.usWinDescent,
                    os2.sTypoDescender, head.yMin)
    cell_height = ascender - descender

    # Advance width — copy from base font's '0' glyph
    advance = hmtx.metrics.get("zero", hmtx.metrics.get("space"))
    if advance is None:
        print("warning: couldn't find baseline advance; using 600", file=sys.stderr)
        advance = (600, 0)
    advance = advance[0]

    # Grid comes from vocab meta (written by v2-shape-vocab.py).
    global COLS, ROWS
    meta = vocab.get('meta', {})
    if 'cols' in meta and 'rows' in meta:
        COLS = meta['cols']
        ROWS = meta['rows']
    class_bases = get_class_bases(COLS, ROWS)

    sub_w = advance / COLS
    sub_h = cell_height / ROWS

    # Ensure a format-12 cmap subtable (supports supplementary planes)
    target_subtable = None
    for st in cmap.tables:
        if st.format == 12:
            target_subtable = st
            break
    if target_subtable is None:
        from fontTools.ttLib.tables._c_m_a_p import CmapSubtable
        new_st = CmapSubtable.newSubtableClass(12)()
        new_st.format = 12
        new_st.reserved = 0
        new_st.length = 0
        new_st.language = 0
        new_st.cmap = {}
        new_st.platformID = 3
        new_st.platEncID = 10
        # Seed with all existing BMP+PUA mappings so we don't lose them
        merged = {}
        for st in cmap.tables:
            if hasattr(st, 'cmap'):
                merged.update(st.cmap)
        new_st.cmap = merged
        cmap.tables.append(new_st)
        target_subtable = new_st

    # Ensure glyph order
    glyph_order = font.getGlyphOrder().copy()

    # Track the cmap entries we'll add
    added_entries = []  # list of (codepoint, mask)

    # Assign codepoints.
    #   binary: cp = V2_BASE + mask (direct pattern indexing, same as v1).
    #   variants: sequential indices within their reserved ranges.
    soft_index = 0
    wsoft_index = 0
    shapegrad_index = 0
    soft_base = class_bases['soft']
    wsoft_base = class_bases['wsoft']
    shapegrad_base = class_bases['shapegrad']
    seen_binary_cps = set()  # detect duplicate binary masks in vocab

    for entry in vocab['entries']:
        kind = entry.get('kind', 'binary')
        mask = int(entry['mask'], 16) if 'mask' in entry else 0
        cls = entry['class']

        if kind == 'soft':
            cp = soft_base + soft_index
            soft_index += 1
            if cp >= wsoft_base:
                sys.exit(f"error: soft variants overflow their codepoint "
                         f"range at 0x{cp:x} (wsoft_base=0x{wsoft_base:x}). "
                         f"Reduce vocab target or expand soft range in "
                         f"get_class_bases().")
            coverages = entry['coverages']
            g, x_min = build_gradient_glyph(coverages, COLS, ROWS,
                                            sub_w, sub_h, ascender,
                                            grid_pitch=grid_pitch, dot_overlap=dot_overlap, dot_shape=dot_shape)
            name = f"v2_soft_{soft_index - 1:04X}"
        elif kind == 'wsoft':
            cp = wsoft_base + wsoft_index
            wsoft_index += 1
            if cp >= shapegrad_base:
                sys.exit(f"error: wsoft overflow at 0x{cp:x} "
                         f"(shapegrad_base=0x{shapegrad_base:x})")
            coverages = entry['coverages']
            g, x_min = build_gradient_glyph(coverages, COLS, ROWS,
                                            sub_w, sub_h, ascender,
                                            grid_pitch=grid_pitch, dot_overlap=dot_overlap, dot_shape=dot_shape)
            name = f"v2_wsoft_{wsoft_index - 1:04X}"
        elif kind == 'shapegrad':
            cp = shapegrad_base + shapegrad_index
            shapegrad_index += 1
            if cp >= class_bases['shapegrad_end']:
                sys.exit(f"error: shapegrad overflow at 0x{cp:x} "
                         f"(cap=0x{class_bases['shapegrad_end']:x}). "
                         f"Reduce max_grad_parents in vocab script.")
            coverages = entry['coverages']
            g, x_min = build_gradient_glyph(coverages, COLS, ROWS,
                                            sub_w, sub_h, ascender,
                                            grid_pitch=grid_pitch, dot_overlap=dot_overlap, dot_shape=dot_shape)
            name = f"v2_sgrad_{shapegrad_index - 1:05X}"
        else:  # binary
            cp = V2_BASE + mask
            if cp in seen_binary_cps:
                continue  # already emitted this mask
            seen_binary_cps.add(cp)
            if micro_dots:
                coverages = mask_to_coverages(mask, COLS, ROWS)
                g, x_min = build_gradient_glyph(coverages, COLS, ROWS,
                                                sub_w, sub_h, ascender,
                                                grid_pitch=grid_pitch, dot_overlap=dot_overlap, dot_shape=dot_shape)
            else:
                g, x_min = build_pattern_glyph(mask, COLS, ROWS,
                                               sub_w, sub_h, ascender)
            name = f"v2_bin_{mask:06X}"

        glyf[name] = g
        glyph_order.append(name)
        hmtx.metrics[name] = (advance, x_min)
        target_subtable.cmap[cp] = name
        added_entries.append({
            'codepoint': cp, 'kind': kind, 'mask': mask,
            'class': cls, 'usage': entry.get('usage', 0),
            'coverages': entry.get('coverages'),
            'params': entry.get('params', {}),
        })

    font.setGlyphOrder(glyph_order)

    # Sanity: don't exceed SFNT glyph cap
    if font["maxp"].numGlyphs > 65535:
        # numGlyphs is recomputed at save; check the manual count
        pass
    total_glyphs = len(glyph_order)
    if total_glyphs > 65535:
        sys.exit(f"error: total glyphs {total_glyphs} exceeds 65,535 SFNT limit")

    rename_font(font, name_suffix)
    font.save(out_path)
    print(f"Wrote {out_path}")
    kind_counts = {}
    for e in added_entries:
        kind_counts[e['kind']] = kind_counts.get(e['kind'], 0) + 1
    print(f"  + {len(added_entries)} v2 glyphs: {kind_counts}")
    print(f"  total glyphs in font: {total_glyphs}")
    return added_entries


def write_go_table(entries, out_path, cols, rows):
    """Emit Go source for the v2 tables at the active grid.

    Only one grid is active at a time. Symbol names are canonical
    (FineBlocksV2 / FineBlocksV2Soft) regardless of grid — the
    encoder uses them via fineBlocksCols / fineBlocksRows which
    are re-emitted by the patcher to match the vocab.
    """
    binary_entries = [e for e in entries if e['kind'] == 'binary']
    soft_entries = [e for e in entries if e['kind'] == 'soft']
    wsoft_entries = [e for e in entries if e['kind'] == 'wsoft']
    shapegrad_entries = [e for e in entries if e['kind'] == 'shapegrad']
    n_subpixels = cols * rows

    binary_type = 'FineBlocksV2Entry'
    binary_var = 'FineBlocksV2'
    soft_type = 'FineBlocksV2SoftEntry'
    soft_var = 'FineBlocksV2Soft'
    wsoft_type = 'FineBlocksV2WSoftEntry'
    wsoft_var = 'FineBlocksV2WSoft'
    sgrad_type = 'FineBlocksV2ShapeGradEntry'
    sgrad_var = 'FineBlocksV2ShapeGrad'

    by_class = {'class0': [], 'class1': [], 'class2': [], 'class3': []}
    for e in binary_entries:
        by_class[e['class']].append(e)

    lines = []
    lines.append('// Code generated by scripts/v2-patcher.py. DO NOT EDIT.')
    lines.append('')
    lines.append('package imgproto')
    lines.append('')
    # --- Binary entries ---
    lines.append(f'// {binary_type} is one v2 binary glyph at the {cols}x{rows}')
    lines.append(f'// sub-pixel grid: a PUA codepoint paired with its {n_subpixels}-bit')
    lines.append(f'// binary mask (bit sy*{cols}+sx). Encoder matches by Hamming')
    lines.append('// distance to the k-means mask.')
    lines.append(f'type {binary_type} struct {{')
    lines.append('\tCodepoint rune')
    lines.append('\tMask      uint32')
    lines.append('\tClass     uint8 // 0, 1, or 2')
    lines.append('}')
    lines.append('')
    lines.append(f'var {binary_var} = [...]{binary_type}{{')
    for cls_name, class_num in (('class0', 0), ('class1', 1), ('class2', 2), ('class3', 3)):
        items = by_class[cls_name]
        if not items:
            continue
        lines.append(f'\t// {cls_name}: {len(items)} binary entries')
        for e in items:
            comment = f' // usage={e["usage"]}' if e['usage'] else ''
            lines.append(f'\t{{{e["codepoint"]:#08x}, 0x{e["mask"]:06x}, {class_num}}},{comment}')
    lines.append('}')
    lines.append('')
    # --- Soft-boundary variants ---
    lines.append(f'// {soft_type} is a soft-boundary variant of a class-1 /')
    lines.append(f'// class-2 binary shape on the {cols}x{rows} grid. Mask identifies')
    lines.append('// the parent shape; Coverages holds per-sub-pixel ink coverage')
    lines.append('// (boundary non-mask bits get partial ink for a 1-sub-pixel AA')
    lines.append('// halo). Rendered colour: bg + Coverages[i] * (fg - bg).')
    lines.append(f'type {soft_type} struct {{')
    lines.append('\tCodepoint rune')
    lines.append('\tMask      uint32 // parent binary mask')
    lines.append(f'\tCoverages [{n_subpixels}]float32')
    lines.append('}')
    lines.append('')
    lines.append(f'var {soft_var} = [...]{soft_type}{{')
    for e in soft_entries:
        cov_str = ', '.join(f'{c:.4f}' for c in e['coverages'])
        lines.append(f'\t{{{e["codepoint"]:#08x}, 0x{e["mask"]:06x}, '
                     f'[{n_subpixels}]float32{{{cov_str}}}}},')
    lines.append('}')
    lines.append('')
    # --- Wide-soft-boundary variants ---
    lines.append(f'// {wsoft_type} is a wide-halo soft variant of a class-1')
    lines.append(f'// or class-2 binary shape. Same as the soft variant but')
    lines.append('// with a 2-sub-pixel halo instead of 1: the inner ring')
    lines.append('// (1-adjacent to mask) is 0.5 coverage, outer ring')
    lines.append('// (2-adjacent) is 0.25. Gives smoother transitions on')
    lines.append('// cells with wider natural fg-bg fades.')
    lines.append(f'type {wsoft_type} struct {{')
    lines.append('\tCodepoint rune')
    lines.append('\tMask      uint32 // parent binary mask')
    lines.append(f'\tCoverages [{n_subpixels}]float32')
    lines.append('}')
    lines.append('')
    lines.append(f'var {wsoft_var} = [...]{wsoft_type}{{')
    for e in wsoft_entries:
        cov_str = ', '.join(f'{c:.4f}' for c in e['coverages'])
        lines.append(f'\t{{{e["codepoint"]:#08x}, 0x{e["mask"]:06x}, '
                     f'[{n_subpixels}]float32{{{cov_str}}}}},')
    lines.append('}')
    lines.append('')
    # --- Shape-interior gradient variants (phase 2b step 2) ---
    lines.append(f'// {sgrad_type} is a shape-interior gradient variant:')
    lines.append('// the fg region of a class-1 or class-2 shape renders')
    lines.append('// with a coverage gradient across its bounding box')
    lines.append('// (0.6..1.0 linear) in one of 4 directions: 0=L (fade')
    lines.append('// right-to-left, high at right edge), 1=R (mirror),')
    lines.append('// 2=T (fade bottom-to-top, high at top), 3=B (mirror).')
    lines.append('// Non-mask sub-pixels = 0.0 (no halo). Rendered colour:')
    lines.append('// bg + Coverages[i] * (fg - bg).')
    lines.append(f'type {sgrad_type} struct {{')
    lines.append('\tCodepoint rune')
    lines.append('\tMask      uint32 // parent binary mask')
    lines.append('\tDirection uint8  // 0=L 1=R 2=T 3=B')
    lines.append(f'\tCoverages [{n_subpixels}]float32')
    lines.append('}')
    lines.append('')
    lines.append(f'var {sgrad_var} = [...]{sgrad_type}{{')
    dir_to_code = {'L': 0, 'R': 1, 'T': 2, 'B': 3}
    for e in shapegrad_entries:
        d = dir_to_code[e['params']['direction']]
        cov_str = ', '.join(f'{c:.4f}' for c in e['coverages'])
        lines.append(f'\t{{{e["codepoint"]:#08x}, 0x{e["mask"]:06x}, '
                     f'{d}, [{n_subpixels}]float32{{{cov_str}}}}},')
    lines.append('}')
    lines.append('')

    Path(out_path).write_text('\n'.join(lines))
    print(f"Wrote {out_path} "
          f"({len(binary_entries)} binary + {len(soft_entries)} soft"
          f" + {len(wsoft_entries)} wsoft + {len(shapegrad_entries)} sgrad)")


def write_go_grid_constants(cols, rows, out_path):
    """Emit the grid constants file (grid.go) so the encoder uses
    the same cols/rows as the patched font. Replaces the hand-
    maintained fineBlocksCols/Rows constants in imgproto.go.
    """
    lines = [
        '// Code generated by scripts/v2-patcher.py. DO NOT EDIT.',
        '//',
        '// Active grid for the v2 fineblocks encoder. Regenerate',
        '// vocab + patcher when you change the grid; encoder picks',
        '// up the new dimensions through these constants.',
        '',
        'package imgproto',
        '',
        f'const fineBlocksV2Cols = {cols}',
        f'const fineBlocksV2Rows = {rows}',
        '',
        f'// v2BaseCodepoint: binary entries live at v2BaseCodepoint + pattern.',
        f'const v2BaseCodepoint = {V2_BASE:#x}',
        '',
    ]
    Path(out_path).write_text('\n'.join(lines))
    print(f"Wrote {out_path} ({cols}x{rows})")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', required=True, help='base TTF path')
    ap.add_argument('--vocab', required=True, help='vocab JSON from v2-shape-vocab.py')
    ap.add_argument('--output', help='output TTF path (default: next to base)')
    ap.add_argument('--go-out', help='Go codegen output path '
                    '(default: scroll/internal/imgproto/v2_patterns.go)')
    ap.add_argument('--name-suffix', default='ScrollV2',
                    help='font family suffix (default: ScrollV2). Only one '
                    'grid is installed at a time; same font family is used.')
    ap.add_argument('--micro-dots', action='store_true',
                    help='render binary glyphs as micro-dot fields '
                    '(phase 2b): on sub-pixels = full-density dot field, '
                    'off sub-pixels = empty. Smoother sub-pixel textures '
                    'than the default ellipse+bridges path.')
    ap.add_argument('--grid-pitch', type=int, default=128,
                    help='micro-dot grid pitch in font design units '
                    '(default: 128 ≈ 1 output pixel at 16pt). Smaller → '
                    'denser dots → smoother rendering but larger font. '
                    'Try 96 for moderate or 64 for dense.')
    ap.add_argument('--dot-overlap', type=float, default=1.0,
                    help='micro-dot overlap factor (default: 1.0 = dots '
                    'just touch at coverage=1.0). Values >1.0 enlarge '
                    'each dot so neighbours overlap, eliminating '
                    'inter-dot grid texture. Try 1.15 for subtle '
                    'softening or 1.3 for more rounded edges. '
                    'Values too high will blur detail.')
    ap.add_argument('--dot-shape', choices=('square', 'circle'),
                    default='square',
                    help='micro-dot shape. "square" (default): axis-'
                    'aligned filled rectangles, simplest outlines. '
                    '"circle": 8-segment polygon approximation of a '
                    'circle. Softer region perimeters at ~2.5× the '
                    'glyph contour-point count.')
    args = ap.parse_args()

    vocab = json.loads(Path(args.vocab).read_text())
    meta = vocab.get('meta', {})
    gcols, grows = meta.get('cols', 3), meta.get('rows', 5)

    # Resolve defaults
    base_abs = os.path.abspath(args.base)
    if args.output:
        out_path = args.output
    else:
        base_dir = os.path.dirname(base_abs)
        base_stem, base_ext = os.path.splitext(os.path.basename(args.base))
        filename = f"{base_stem}{args.name_suffix.replace(' ', '')}{base_ext}"
        if os.access(base_dir, os.W_OK):
            out_path = os.path.join(base_dir, filename)
        else:
            out_path = os.path.join(os.getcwd(), filename)
            print(f'note: {base_dir} not writable, using {out_path}',
                  file=sys.stderr)

    script_dir = Path(__file__).resolve().parent
    imgproto_dir = script_dir.parent / 'scroll' / 'internal' / 'imgproto'
    go_out = args.go_out or str(imgproto_dir / 'v2_patterns.go')
    grid_go_out = str(imgproto_dir / 'v2_grid.go')

    entries = patch_font(base_abs, out_path, vocab, args.name_suffix,
                         micro_dots=args.micro_dots,
                         grid_pitch=args.grid_pitch,
                         dot_overlap=args.dot_overlap,
                         dot_shape=args.dot_shape)
    write_go_table(entries, go_out, gcols, grows)
    write_go_grid_constants(gcols, grows, grid_go_out)


if __name__ == '__main__':
    main()
