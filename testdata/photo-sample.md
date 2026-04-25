# Real-photo image sample

These are NASA Photojournal images (public domain, no attribution
required) at small thumbnail sizes. Use this to see how scroll's
half-block renderer handles real photographic content — gradients,
skin tones, fine detail, mixed exposure.

Open with:

```
scroll scroll/testdata/photo-sample.md
```

In gnome-terminal / Tilix / Konsole / xterm etc., these render via
the `▀` half-block fallback (truecolor SGR). In Kitty / WezTerm /
Ghostty they render via the native graphics protocol at full
resolution.

If you want to force one or the other for comparison, set
`SCROLL_IMG_PROTO=halfblock` or `SCROLL_IMG_PROTO=kitty` before
launching.

## 1. Earth view

Wide landscape orientation; lots of blue and white plus subtle
ground gradients — good for catching colour banding.

![Earth from orbit (NASA PIA13282)](images/earthrise.jpg)

## 2. Nebula

Vibrant emission-line colours over a dark background — exercises
the dynamic range of the half-block renderer. Watch the bright
core: half-block tends to dim small bright features because each
cell averages two pixels.

![Galactic nebula (NASA PIA22081)](images/nebula.jpg)

## 3. Lunar surface

Square-aspect, mostly grayscale with subtle warm/cool variation in
the regolith. The clearest test of detail preservation — craters,
shadows, terminator gradient.

![Moon close-up (NASA PIA00405)](images/moon.jpg)

## 4. Crab Nebula (Herschel + Hubble)

Combined infrared and visible-light imagery; wispy filaments over
a dark background. Good for testing reconstruction of fine,
extended structure that sits near noise-floor contrast.

![Crab Nebula (NASA PIA12348)](images/crab-nebula.jpg)

## 5. Messier 87 (Spitzer grayscale)

Single-channel grayscale at 640×640. No colour variation at all —
pure luminance gradient from bright galactic core out through
diffuse halo. Tests how accurately our 2-colour-per-cell encoder
preserves smooth monochrome gradients.

![Messier 87 (NASA PIA22470)](images/messier87.jpg)

## 6. Simulated Gale Crater Lake

Artist's rendering of ancient Mars — landscape with horizon, water
reflection, atmospheric gradient. Unlike real photos this has
painterly flat-colour regions alongside photographic detail, which
can trip up k-means.

![Gale Crater Lake simulation (NASA PIA23122)](images/gale-crater.jpg)

## 7. Aurora from the ISS

Dynamic-range stress test: dim green aurora band against the
almost-black night side of Earth, with a handful of city lights at
the horizon. The eye expects smooth low-luminance gradients; lose
those to k-means noise and the mood evaporates.

![Aurora from ISS (NASA iss065e243361)](images/aurora.jpg)

## 8. Folded rocks, northwest Iran

Oblique ISS shot of ridge-and-valley geology — high-frequency
texture across a large area, warm earth tones throughout. Good for
judging how well fine structure survives the 2-colour-per-cell
split.

![Folded rocks, Iran (NASA iss069-e-089946)](images/folded-rocks.jpg)

## 9. Mount St. Helens

Active volcano photo from above — concentric crater rim, snow,
shadow, and thin plume of steam. Mixes sharp topographic edges
with soft atmospheric features, a combination that stresses both
edge reconstruction and gradient preservation at the same time.

![Mount St. Helens (NASA PIA23913)](images/volcano.jpg)

## 10. Great Barrier Reef

Near-true-colour MODIS view. Gradient from turquoise shallow
lagoons through deep-blue ocean, with cloud, coral structures, and
land. Similar colours across large regions where small fg/bg
differences would show as visible cell tiles.

![Great Barrier Reef (NASA GSFC 20171208)](images/reef.jpg)

## Tips for evaluating the output

- **Resize the terminal** while the doc is open. Live-reload + the
  column-width-aware sizing means each resize re-renders the image
  to the new dimensions.
- **Compare half-block vs Kitty** by toggling `SCROLL_IMG_PROTO`.
- **Squint at the image** from a few feet away. Half-block looks
  pixelated up close but tends to read as a recognisable photo at
  normal viewing distance. If it doesn't, your terminal might be
  inserting line spacing between rows; look for a "cell height" or
  "line spacing" knob.
