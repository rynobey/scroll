#!/usr/bin/env bash
# fineblocks-termux-diagnostic.sh
# Run this inside Termux (not via SSH from a different machine — the font
# that matters is the one rendering *your terminal*, so execute it in the
# Termux session whose output you can see).
#
# Prints a series of test lines. Each line is labelled. For each line,
# note whether you see the expected glyph, a tofu/box (▯ or ?), or a
# blank. Report back what you observe per label.

set -u

say() { printf '\n\033[1;33m== %s ==\033[0m\n' "$1"; }
row() { printf '  %-28s  ' "$1"; shift; printf '%s\n' "$*"; }

# --- environment ------------------------------------------------------
say "environment"
echo "  TERM=${TERM:-}"
echo "  COLORTERM=${COLORTERM:-}"
echo "  LANG=${LANG:-}"
echo "  locale charmap: $(locale charmap 2>/dev/null || echo '?')"
echo "  uname: $(uname -a)"
if [ -f ~/.termux/font.ttf ]; then
  sz=$(stat -c%s ~/.termux/font.ttf 2>/dev/null || wc -c < ~/.termux/font.ttf)
  sha=$(sha256sum ~/.termux/font.ttf 2>/dev/null | cut -c1-16)
  echo "  ~/.termux/font.ttf: present, size=${sz} bytes, sha256[0..15]=${sha}"
else
  echo "  ~/.termux/font.ttf: MISSING"
fi

# --- baseline: glyphs that any terminal font should have -------------
say "baseline (should always render)"
row "ascii"            "AaZz0189!#"
row "U+2588 full block"       $'\u2588\u2588\u2588'
row "U+2596 quadrant lower-L" $'\u2596\u2597\u2598\u2599\u259A\u259B\u259C\u259D\u259E\u259F'
row "U+1FB00 sextant (SMP)"   $'\U0001FB00\U0001FB10\U0001FB20\U0001FB30'
row "U+2800 Braille blank"    $'\u2800'"(between the pipes → |"$'\u2800'"|)"
row "U+28FF Braille full"     $'\u28FF\u28FF\u28FF'

# --- Plane 16 PUA: this is where fineblocks lives --------------------
say "Plane 16 PUA (fineblocks — U+100000..U+10FFFD)"
row "U+100000 (all-off)"      $'\U00100000'"(between pipes → |"$'\U00100000'"|)"
row "U+100001 (pattern 1)"    $'\U00100001\U00100001\U00100001'
row "U+100010 (pattern 16)"   $'\U00100010\U00100010\U00100010'
row "U+100100 (pattern 256)"  $'\U00100100\U00100100\U00100100'
row "U+107FFF (max pattern)"  $'\U00107FFF\U00107FFF\U00107FFF'
row "U+108000 (gradient 0)"   $'\U00108000\U00108001\U00108002\U00108003'
row "U+10800F (gradient 15)"  $'\U0010800F\U0010800F\U0010800F'

# --- Plane 15 PUA: reference (not expected to render — no font covers it)
say "Plane 15 PUA (reference — expect tofu unless you have another font)"
row "U+F0000"                 $'\U000F0000\U000F0000\U000F0000'
row "U+F1234"                 $'\U000F1234\U000F1234\U000F1234'

# --- BMP PUA: Nerd Fonts territory -----------------------------------
say "BMP PUA (U+E000..U+F8FF — Nerd Fonts occupy this; not used by fineblocks)"
row "U+E0A0"                  $'\uE0A0'
row "U+F00D"                  $'\uF00D'

# --- What scroll would actually emit ---------------------------------
say "what scroll would actually emit (short fineblocks snippet)"
# 5 cells of a gradient, using gradient templates:
printf '  '
printf $'\U00108000\U00108003\U00108007\U0010800B\U0010800F'
echo
echo "  (expect: 5 cells, left→right, empty → filled smoothly)"

# --- hex dump of one fineblocks codepoint ---------------------------
say "byte-level sanity"
printf '  U+100001 as UTF-8 bytes: '
printf $'\U00100001' | od -An -tx1 | tr -d ' \n'
echo
echo "  (expect: f4 80 80 81 — 4-byte UTF-8 for U+100001)"

say "done"
cat <<'EOF'

INTERPRETATION
  - If the "baseline" section has tofu → your Termux font is broken
    entirely, nothing to do with fineblocks.
  - If baseline is fine but "Plane 16 PUA" is all tofu → ~/.termux/font.ttf
    isn't the patched one, OR termux-reload-settings wasn't run, OR
    Termux wasn't fully restarted. Re-run the install steps.
  - If Plane 16 shows *some* glyphs but they look wrong → patched font
    loaded but grid/contour bug. Less likely if the host renders fine.
  - If the "byte-level sanity" line prints something other than
    f4 80 80 81 → your shell/locale is mangling UTF-8 on the way to the
    terminal; fix LANG (export LANG=en_US.UTF-8) and retry.
  - If "Plane 15 PUA" *does* render (surprise glyphs) → some other font
    is sneaking in; let me know, because that would mean Android has a
    fallback path we didn't account for.

Send the output back (or a photo of the screen) and we'll narrow it down.
EOF
