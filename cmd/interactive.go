// interactive.go hosts the bubbletea viewer. Each load renders the
// document to a canvas + link table; the model slides a viewport window
// over the canvas rows and maintains a link cursor for navigation.
package cmd

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/canvas"
	"github.com/rynobey/scroll/internal/fold"
	"github.com/rynobey/scroll/internal/imgproto"
	"github.com/rynobey/scroll/internal/nav"
	"github.com/rynobey/scroll/internal/render"
	"github.com/rynobey/scroll/internal/state"
	"github.com/rynobey/scroll/internal/theme"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// RunInteractive opens path in the interactive viewer. themeName
// selects a built-in theme ("" = default); configPath overrides the
// XDG default theme config location (pass "" to use it).
func RunInteractive(path, themeName, configPath string) error {
	m, err := newModel(path, themeName, configPath)
	if err != nil {
		return err
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err = p.Run()
	return err
}

func readSource(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return b, nil
}

// doc holds the rendered state of one file.
type doc struct {
	path     string
	src      []byte
	canvas   *canvas.Canvas
	lines    []string // canvas flattened per-row
	links    []nav.Link
	headings []render.Heading
	fold     *fold.State
	modTime  time.Time // last mtime seen on disk for live-reload
}

// pickerState is the TOC-picker overlay: a navigable list of headings
// the user can jump to. idx is the currently highlighted row in the
// filtered set. When filter is true, keystrokes edit the query;
// otherwise j/k navigate.
type pickerState struct {
	active   bool
	filter   bool
	query    string
	idx      int
	filtered []int // indices into current.headings in filter order
}

// searchState holds the active in-doc search query plus match
// locations. matches is a list of (row, col, len) tuples; idx is the
// currently focused match. Prompt is true while the user is typing the
// pattern — an editing-mode input line renders below the viewport.
type searchState struct {
	prompt  bool   // capturing query input at the bottom
	query   string // committed query (what n/N cycle through)
	edit    string // buffer while prompt is active
	idx     int
	matches []searchHit
}

type searchHit struct {
	Row int
	Col int
	Len int
}

// visualState tracks a vi-style line-visual selection. The selection
// spans canvas rows [min(anchor,cursor), max(anchor,cursor)]
// inclusive. `active` is false when no selection is in progress.
type visualState struct {
	active    bool
	anchorRow int
	cursorRow int
}

// filePickerColumn is one column in the miller-columns file picker.
// Column 0 lists .md siblings in the current doc's directory; later
// columns hold local files linked from the previous column's
// selection. Each column keeps its own cursor, query, and filtered
// view so popping back (h) restores where you were.
type filePickerColumn struct {
	source   string // file these entries were derived from (empty for col 0)
	base     string // dir used to resolve labels
	files    []string
	labels   []string
	idx      int
	query    string
	filter   bool
	filtered []int
}

// filePickerState is the miller-columns file picker overlay. Use l to
// drill into a selected file's links, h to pop back. Only the focused
// column's cursor is active for j/k, g/G, and /.
type filePickerState struct {
	active  bool
	cols    []filePickerColumn
	focused int
}

type model struct {
	theme   *theme.Theme
	history *nav.History
	current doc

	width      int
	height     int
	top        int
	cursorMode bool // when true, j/k moves a visible cursor instead of scrolling
	cursorRow  int // canvas row the cursor sits on (meaningful in cursorMode)
	leftMargin int // derived from theme + terminal width
	columns    int // number of side-by-side columns (1 = traditional)
	colWidth   int // width of each column's content
	colGutter  int // space between columns

	// linkIdx is the index into current.links of the focused link, or
	// -1 when nothing is focused. Only meaningful in linkMode; -1 at
	// all other times.
	linkIdx int

	// linkMode: when true, tab/shift-tab cycle through VISIBLE links
	// only (wrap within the visible set), enter follows the focused
	// link, esc exits. Entered by tab from a state where there's at
	// least one visible link. Exited by esc, by scrolling that would
	// move the focused link off-screen, by opening another doc, or
	// by entering another mode (picker, visual, etc.).
	linkMode bool

	picker     pickerState
	filePicker filePickerState
	search     searchState
	help       bool // true when the help overlay is showing
	helpTop    int  // scroll offset within the rendered help document

	// Vi-style visual-line mode. When visual.active is true, j/k
	// extend the selection rather than (just) scrolling the
	// viewport. anchorRow is where `v` was pressed; cursorRow is the
	// other end of the selection.
	visual      visualState
	pendingKey  string // previous key for two-key sequences like "yy"

	status   string // transient one-line message below the bar
	quitting bool
}

func newModel(path, themeName, configPath string) (model, error) {
	src, err := readSource(path)
	if err != nil {
		return model{}, err
	}
	th, err := loadTheme(themeName, configPath)
	if err != nil {
		return model{}, err
	}
	m := model{theme: th}
	m.current = doc{path: path, src: src, modTime: fileModTime(path)}
	// Restore the previous scroll position for this file if we've
	// seen it before. History start mirrors the restored top so
	// ctrl+o goes back to the same row.
	if top, ok := state.ScrollPos(path); ok {
		m.top = top
	}
	m.history = nav.NewHistory(nav.Entry{Path: path, Top: m.top})
	m.linkIdx = -1
	return m, nil
}

// saveScrollPos persists the current doc's scroll position. Called on
// quit and whenever the user navigates to a different file.
func (m *model) saveScrollPos() {
	if m.current.path == "" || m.current.path == "-" {
		return
	}
	_ = state.SaveScrollPos(m.current.path, m.top)
}

// fileModTime returns the file's mtime, or the zero time for stdin /
// missing files. Used to seed the live-reload watcher.
func fileModTime(path string) time.Time {
	if path == "" || path == "-" {
		return time.Time{}
	}
	if info, err := os.Stat(path); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

func (m model) Init() tea.Cmd { return watchTick() }

// watchTickMsg fires periodically so the viewer can poll the file's
// mtime and reload when the user saves an edit in another window.
type watchTickMsg time.Time

const watchInterval = 500 * time.Millisecond

func watchTick() tea.Cmd {
	return tea.Tick(watchInterval, func(t time.Time) tea.Msg { return watchTickMsg(t) })
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.rebuild()
		m.clampTop()
		return m, nil

	case watchTickMsg:
		m.checkReload()
		return m, watchTick()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// checkReload compares the current doc's file mtime against the last
// seen value and reloads when the file has changed on disk. Stdin-
// backed docs (path == "-") are skipped.
func (m *model) checkReload() {
	if m.current.path == "" || m.current.path == "-" {
		return
	}
	info, err := os.Stat(m.current.path)
	if err != nil {
		return
	}
	if info.ModTime().Equal(m.current.modTime) {
		return
	}
	src, err := os.ReadFile(m.current.path)
	if err != nil {
		return
	}
	m.current.src = src
	m.current.modTime = info.ModTime()
	m.rebuild()
	m.status = "reloaded"
}

// rebuild re-renders the current doc at the current width and resets
// auxiliary state that depends on the render.
func (m *model) rebuild() {
	if m.width == 0 {
		return
	}
	layout := m.theme.EffectiveLayout(m.width)
	m.leftMargin = layout.LeftMargin
	m.columns = layout.Columns
	m.colWidth = layout.ContentWidth
	m.colGutter = layout.Gutter
	baseDir := ""
	if m.current.path != "" && m.current.path != "-" {
		baseDir = filepath.Dir(m.current.path)
	}
	res := render.RenderOpts(m.current.src, render.Options{
		Width:    layout.ContentWidth,
		Theme:    m.theme,
		BaseDir:  baseDir,
		ImgProto: imgproto.Detect(),
	})
	m.current.canvas = res.Canvas
	m.current.links = res.Links
	m.current.headings = res.Headings
	m.current.lines = strings.Split(res.Canvas.String(), "\n")
	m.current.fold = fold.NewState(fold.Folds(res.Headings, len(m.current.lines)))
	// Link mode is off until the user presses tab; clear any focus
	// left over from a previous doc.
	m.linkIdx = -1
	m.linkMode = false
}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.picker.active {
		return m.handlePickerKey(msg)
	}
	if m.filePicker.active {
		return m.handleFilePickerKey(msg)
	}
	if m.search.prompt {
		return m.handleSearchPromptKey(msg)
	}
	if m.help {
		return m.handleHelpKey(msg)
	}
	if m.visual.active {
		return m.handleVisualKey(msg)
	}
	m.status = ""

	// Two-key sequence handling. Bubbletea emits each keystroke as a
	// separate KeyMsg, so "]]", "[[", "yy", "za" etc. have to be
	// assembled across two Update calls via pendingKey.
	key := msg.String()
	if m.pendingKey != "" {
		compound := m.pendingKey + key
		m.pendingKey = ""
		if m.tryCompoundKey(compound) {
			m.clampTop()
			return m, nil
		}
		// Not a known compound — fall through and treat `key` as a
		// fresh single-key event.
	}
	// Prefix keys that always start a compound sequence. Buffer and
	// wait for the next keystroke.
	if isSequencePrefix(key) {
		m.pendingKey = key
		return m, nil
	}

	// Extra quit keys (comma-separated list) declared via
	// SCROLL_QUIT_KEYS. Lets the parent process map arbitrary keys
	// to "close scroll" — used by sesh-cheatsheet to make alt+h
	// toggle the cheatsheet.
	if extra := os.Getenv("SCROLL_QUIT_KEYS"); extra != "" {
		for _, qk := range strings.Split(extra, ",") {
			if strings.TrimSpace(qk) == key {
				m.saveScrollPos()
				m.quitting = true
				return m, tea.Quit
			}
		}
	}

	switch key {
	case "esc":
		// Priority: exit link mode first, then cursor mode, then
		// quit. Each is an opt-in mode the user might want to
		// leave without quitting scroll.
		if m.linkMode {
			m.linkMode = false
			m.linkIdx = -1
			m.status = ""
			return m, nil
		}
		if m.cursorMode {
			m.cursorMode = false
			m.status = ""
			m.clampTop()
			return m, nil
		}
		m.saveScrollPos()
		m.quitting = true
		return m, tea.Quit
	case "q", "ctrl+c":
		m.saveScrollPos()
		m.quitting = true
		return m, tea.Quit
	case "j", "down":
		if m.cursorMode {
			m.moveCursor(+1)
		} else {
			m.top++
		}
	case "k", "up":
		if m.cursorMode {
			m.moveCursor(-1)
		} else {
			m.top--
		}
	case "f", "ctrl+f", "pgdown":
		m.top += m.windowRows()
		if m.cursorMode {
			m.cursorRow += m.windowRows()
			m.clampCursorToDoc()
		}
	case "b", "ctrl+b", "pgup":
		m.top -= m.windowRows()
		if m.cursorMode {
			m.cursorRow -= m.windowRows()
			m.clampCursorToDoc()
		}
	case "d", "ctrl+d":
		m.top += m.windowRows() / 2
		if m.cursorMode {
			m.cursorRow += m.windowRows() / 2
			m.clampCursorToDoc()
		}
	case "u", "ctrl+u":
		m.top -= m.windowRows() / 2
		if m.cursorMode {
			m.cursorRow -= m.windowRows() / 2
			m.clampCursorToDoc()
		}
	case "g", "home":
		m.top = 0
		if m.cursorMode {
			m.cursorRow = m.firstVisibleRow()
		}
	case "G", "end":
		m.top = len(m.current.lines) - m.windowRows()
		if m.cursorMode {
			m.cursorRow = m.lastVisibleRow()
		}
	case "V":
		m.toggleCursorMode()
	case "tab":
		if !m.linkMode {
			// Enter link mode. Focus first visible link; if none
			// exist on screen, refuse to enter mode and tell the
			// user.
			if !m.focusFirstVisibleLink() {
				if len(m.current.links) == 0 {
					m.status = "no links"
				} else {
					m.status = "no links in view"
				}
				return m, nil
			}
			m.linkMode = true
			m.status = ""
		} else {
			m.focusNextLink()
		}
	case "shift+tab":
		if m.linkMode {
			m.focusPrevLink()
		}
	case "enter":
		if m.linkMode {
			m.followFocusedLink()
		}
	case "ctrl+o":
		m.goBack()
	case "ctrl+i":
		m.goForward()
	case " ":
		m.openPicker()
	case "ctrl+p":
		m.openFilePicker()
	case "/":
		m.openSearchPrompt()
	case "n":
		m.advanceSearch(+1)
	case "N":
		m.advanceSearch(-1)
	case "?":
		m.help = true
		m.helpTop = 0
	case "1":
		m.setColumns(1)
	case "2":
		m.setColumns(2)
	case "3":
		m.setColumns(3)
	case "+", "=":
		m.adjustMaxWidth(+1)
	case "-", "_":
		m.adjustMaxWidth(-1)
	case "J":
		m.jumpHeading(+1, jumpSameLevel)
	case "K":
		m.jumpHeading(-1, jumpSameLevel)
	case "L":
		m.jumpHeading(+1, jumpDeeper)
	case "H":
		m.jumpHeading(-1, jumpShallower)
	case "v":
		// Visual-line selection. Requires cursor mode so there's a
		// concrete anchor row.
		if !m.cursorMode {
			m.enterCursorModeAtTop()
		}
		m.enterVisual()
	case "Y":
		m.yankCurrentLine()
	}
	m.clampTop()
	// If we're in link mode and the focused link is no longer on
	// screen (because the user scrolled, jumped headings, etc.),
	// exit link mode cleanly.
	if m.linkMode && !m.focusedLinkVisible() {
		m.linkMode = false
		m.linkIdx = -1
	}
	return m, nil
}

// focusedLinkVisible reports whether the currently-focused link is
// within the visible viewport range and not hidden by folds.
func (m *model) focusedLinkVisible() bool {
	if m.linkIdx < 0 || m.linkIdx >= len(m.current.links) {
		return false
	}
	row := m.current.links[m.linkIdx].Row
	if row < m.top || row >= m.top+m.windowRows() {
		return false
	}
	if m.current.fold != nil && m.current.fold.IsHidden(row) {
		return false
	}
	return true
}

// --- Heading navigation ---

type jumpKind int

const (
	jumpH1 jumpKind = iota
	jumpSameLevel
	jumpDeeper
	jumpShallower
)

// currentHeadingLevel returns the level of the most recent heading
// at or above the viewport top, or 0 when above the first heading.
func (m *model) currentHeadingLevel() int {
	lvl := 0
	for _, h := range m.current.headings {
		if h.Row <= m.top {
			lvl = h.Level
		} else {
			break
		}
	}
	return lvl
}

// jumpHeading scrolls the viewport so the next (dir=+1) or previous
// (dir=-1) heading matching kind sits at the top.
func (m *model) jumpHeading(dir int, kind jumpKind) {
	if len(m.current.headings) == 0 {
		m.status = "no headings"
		return
	}
	curLvl := m.currentHeadingLevel()

	matches := func(h render.Heading) bool {
		switch kind {
		case jumpH1:
			return h.Level == 1
		case jumpSameLevel:
			if curLvl == 0 {
				return true // anywhere is "same-level" from outside a section
			}
			return h.Level == curLvl
		case jumpDeeper:
			return h.Level > curLvl
		case jumpShallower:
			return curLvl > 1 && h.Level < curLvl
		}
		return false
	}

	if dir > 0 {
		for _, h := range m.current.headings {
			if h.Row > m.top && matches(h) {
				m.scrollTo(h.Row)
				return
			}
		}
	} else {
		for i := len(m.current.headings) - 1; i >= 0; i-- {
			h := m.current.headings[i]
			if h.Row < m.top && matches(h) {
				m.scrollTo(h.Row)
				return
			}
		}
	}
	m.status = "no match"
}

// --- Picker ---

// --- Cursor mode ---

// toggleCursorMode flips cursor mode on/off. When turning on, the
// cursor starts at the top of the visible window.
func (m *model) toggleCursorMode() {
	if m.cursorMode {
		m.cursorMode = false
		m.status = ""
		return
	}
	m.enterCursorModeAtTop()
}

// enterCursorModeAtTop turns on cursor mode and places the cursor at
// the first visible row in the current viewport.
func (m *model) enterCursorModeAtTop() {
	m.cursorMode = true
	m.cursorRow = m.firstVisibleAtOrAfter(m.top)
	m.status = "cursor: j/k move, v visual, y yank, esc exit"
}

// moveCursor advances the cursor by dir visible rows (skipping hidden
// rows from closed folds) and auto-scrolls the viewport to keep the
// cursor in view.
func (m *model) moveCursor(dir int) {
	total := len(m.current.lines)
	if total == 0 {
		return
	}
	r := m.cursorRow + dir
	for r >= 0 && r < total {
		if m.current.fold == nil || !m.current.fold.IsHidden(r) {
			m.cursorRow = r
			m.ensureCursorVisible()
			return
		}
		r += dir
	}
}

func (m *model) clampCursorToDoc() {
	total := len(m.current.lines)
	if total == 0 {
		m.cursorRow = 0
		return
	}
	if m.cursorRow < 0 {
		m.cursorRow = m.firstVisibleRow()
	}
	if m.cursorRow >= total {
		m.cursorRow = m.lastVisibleRow()
	}
	// Snap onto a visible row if we've landed on a hidden one.
	if m.current.fold != nil && m.current.fold.IsHidden(m.cursorRow) {
		m.cursorRow = m.firstVisibleAtOrAfter(m.cursorRow)
	}
}

// ensureCursorVisible scrolls the viewport so the cursor row is in
// the visible window (across all columns in multi-column mode).
func (m *model) ensureCursorVisible() {
	m.clampCursorToDoc()
	windowH := m.windowRows()
	if m.cursorRow < m.top {
		m.top = m.cursorRow
	} else if m.cursorRow >= m.top+windowH {
		m.top = m.cursorRow - windowH + 1
	}
	m.clampTop()
}

// --- Visual-line selection + clipboard ---

// enterVisual starts a line-visual selection at the cursor row. j/k
// then extend the cursor end; anchor stays put until y or esc.
func (m *model) enterVisual() {
	m.clampCursorToDoc()
	m.visual = visualState{active: true, anchorRow: m.cursorRow, cursorRow: m.cursorRow}
	m.status = "visual: j/k extend, y yank, esc cancel"
}

func (m *model) exitVisual() {
	m.visual = visualState{}
}

// handleVisualKey processes keystrokes while a visual selection is
// active. Movement keys extend the cursor end of the selection; y
// copies and exits; esc cancels.
func (m model) handleVisualKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c", "q":
		m.exitVisual()
	case "j", "down":
		m.moveVisualCursor(+1)
	case "k", "up":
		m.moveVisualCursor(-1)
	case "g":
		m.visual.cursorRow = m.firstVisibleRow()
		m.scrollToVisualCursor()
	case "G":
		m.visual.cursorRow = m.lastVisibleRow()
		m.scrollToVisualCursor()
	case "y":
		m.yankVisual()
		m.exitVisual()
	}
	return m, nil
}

func (m *model) moveVisualCursor(dir int) {
	total := len(m.current.lines)
	r := m.visual.cursorRow + dir
	for r >= 0 && r < total {
		if m.current.fold == nil || !m.current.fold.IsHidden(r) {
			m.visual.cursorRow = r
			m.scrollToVisualCursor()
			return
		}
		r += dir
	}
}

// scrollToVisualCursor keeps the selection cursor in view when it
// advances past the viewport edge.
func (m *model) scrollToVisualCursor() {
	windowH := m.windowRows()
	if m.visual.cursorRow < m.top {
		m.top = m.visual.cursorRow
	} else if m.visual.cursorRow >= m.top+windowH {
		m.top = m.visual.cursorRow - windowH + 1
	}
	m.clampTop()
}

func (m *model) firstVisibleAtOrAfter(row int) int {
	total := len(m.current.lines)
	for r := row; r < total; r++ {
		if m.current.fold == nil || !m.current.fold.IsHidden(r) {
			return r
		}
	}
	return row
}

func (m *model) lastVisibleRow() int {
	total := len(m.current.lines)
	for r := total - 1; r >= 0; r-- {
		if m.current.fold == nil || !m.current.fold.IsHidden(r) {
			return r
		}
	}
	return 0
}

// yankVisual copies the text of all selected rows (anchor..cursor,
// order-agnostic) to the system clipboard. Rendered text is ANSI-
// stripped before copying.
func (m *model) yankVisual() {
	lo, hi := m.visual.anchorRow, m.visual.cursorRow
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo < 0 {
		lo = 0
	}
	if hi >= len(m.current.lines) {
		hi = len(m.current.lines) - 1
	}
	var b strings.Builder
	for r := lo; r <= hi; r++ {
		if m.current.fold != nil && m.current.fold.IsHidden(r) {
			continue
		}
		b.WriteString(stripANSI(m.current.lines[r]))
		b.WriteByte('\n')
	}
	if err := clipboard.WriteAll(b.String()); err != nil {
		m.status = "clipboard error: " + err.Error()
		return
	}
	m.status = fmt.Sprintf("yanked %d lines", hi-lo+1)
}

// yankCurrentLine copies one row of text to the clipboard: the cursor
// row when cursor mode is on, otherwise the first visible row at or
// below `top` (the "what you see at the top of the viewport" row).
func (m *model) yankCurrentLine() {
	row := m.firstVisibleAtOrAfter(m.top)
	if m.cursorMode {
		m.clampCursorToDoc()
		row = m.cursorRow
	}
	if row >= len(m.current.lines) {
		return
	}
	text := stripANSI(m.current.lines[row])
	if err := clipboard.WriteAll(text); err != nil {
		m.status = "clipboard error: " + err.Error()
		return
	}
	m.status = "yanked 1 line"
}

// --- File picker (ctrl+p) — miller columns ---
//
// ctrl+p opens a file picker whose first column lists the .md
// siblings of the current doc. Pressing l on a selected file adds a
// new column showing the local files linked from it; h pops focus
// back. Up to 3 columns are shown at once; when there are more, the
// visible window slides so the focused column stays in view.

// openFilePicker builds column 0 from .md siblings in the current
// doc's directory and pre-selects the current doc. Columns beyond 0
// are added lazily by pressing l.
func (m *model) openFilePicker() {
	dir := "."
	if m.current.path != "" && m.current.path != "-" {
		dir = filepath.Dir(m.current.path)
	}
	files, labels := collectSiblingMarkdown(dir)
	if len(files) == 0 {
		m.status = "no .md files in " + dir
		return
	}
	col := filePickerColumn{base: dir, files: files, labels: labels}
	// Pre-select the currently open doc if present.
	if m.current.path != "" {
		abs, _ := filepath.Abs(m.current.path)
		for i, p := range files {
			if p == abs || p == m.current.path {
				col.idx = i
				break
			}
		}
	}
	m.filePicker = filePickerState{active: true, cols: []filePickerColumn{col}}
	m.refilterFilePicker()
}

func (m *model) closeFilePicker() {
	m.filePicker = filePickerState{}
}

// focusedCol returns a pointer to the column that currently owns the
// cursor. Callers must not use it after mutating m.filePicker.cols.
func (m *model) focusedCol() *filePickerColumn {
	if !m.filePicker.active || len(m.filePicker.cols) == 0 {
		return nil
	}
	if m.filePicker.focused >= len(m.filePicker.cols) {
		m.filePicker.focused = len(m.filePicker.cols) - 1
	}
	return &m.filePicker.cols[m.filePicker.focused]
}

// refilterFilePicker recomputes the focused column's filtered list
// from its current query. Only the focused column has a live filter;
// left-hand columns keep whatever filter they had when we drilled in.
func (m *model) refilterFilePicker() {
	col := m.focusedCol()
	if col == nil {
		return
	}
	q := strings.ToLower(col.query)
	col.filtered = col.filtered[:0]
	for i, label := range col.labels {
		if q == "" || strings.Contains(strings.ToLower(label), q) {
			col.filtered = append(col.filtered, i)
		}
	}
	// Keep idx in range; map to position in the new filtered list so
	// selection doesn't leap when the query changes.
	if col.idx >= len(col.files) {
		col.idx = 0
	}
	// If the filter excludes the current idx, jump to the first
	// filtered entry.
	found := false
	for _, i := range col.filtered {
		if i == col.idx {
			found = true
			break
		}
	}
	if !found && len(col.filtered) > 0 {
		col.idx = col.filtered[0]
	}
}

// selectedIdxInFiltered returns the position of col.idx within
// col.filtered, or -1 if it isn't in the filtered set.
func selectedIdxInFiltered(col *filePickerColumn) int {
	for pos, i := range col.filtered {
		if i == col.idx {
			return pos
		}
	}
	return -1
}

// selectedPath returns the absolute path currently highlighted in the
// focused column, or "" if the column is empty.
func (m *model) focusedSelectedPath() string {
	col := m.focusedCol()
	if col == nil || len(col.files) == 0 {
		return ""
	}
	if col.idx >= 0 && col.idx < len(col.files) {
		return col.files[col.idx]
	}
	return ""
}

// drillIntoSelection adds a new column showing local files linked
// from the focused column's selection. No-op if the selection has no
// valid links.
func (m *model) drillIntoSelection() {
	col := m.focusedCol()
	if col == nil || len(col.files) == 0 {
		return
	}
	path := col.files[col.idx]
	if !strings.HasSuffix(strings.ToLower(path), ".md") {
		m.status = "not a markdown file"
		return
	}
	files, labels := extractLocalLinksFromFile(path)
	if len(files) == 0 {
		m.status = "no local links in " + filepath.Base(path)
		return
	}
	// Truncate any columns to the right of the focused one before
	// pushing the new column — we're replacing the drill-down trail.
	m.filePicker.cols = m.filePicker.cols[:m.filePicker.focused+1]
	newCol := filePickerColumn{
		source: path,
		base:   filepath.Dir(path),
		files:  files,
		labels: labels,
	}
	m.filePicker.cols = append(m.filePicker.cols, newCol)
	m.filePicker.focused++
	m.refilterFilePicker()
}

// popColumn moves focus one column to the left. Columns to the right
// stay so the user can drill back in without rebuilding them, unless
// they navigate further and press l, which truncates.
func (m *model) popColumn() {
	if m.filePicker.focused > 0 {
		m.filePicker.focused--
	}
}

func (m model) handleFilePickerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	col := m.focusedCol()
	if col == nil {
		m.closeFilePicker()
		return m, nil
	}
	down := func() {
		pos := selectedIdxInFiltered(col)
		if pos+1 < len(col.filtered) {
			col.idx = col.filtered[pos+1]
		}
	}
	up := func() {
		pos := selectedIdxInFiltered(col)
		if pos > 0 {
			col.idx = col.filtered[pos-1]
		}
	}
	open := func() {
		path := m.focusedSelectedPath()
		if path == "" {
			m.closeFilePicker()
			return
		}
		if !strings.HasSuffix(strings.ToLower(path), ".md") {
			m.status = "not a markdown file: " + filepath.Base(path)
			return
		}
		m.closeFilePicker()
		m.openFile(path)
	}

	if col.filter {
		switch key {
		case "esc", "ctrl+c":
			col.filter = false
		case "enter":
			open()
		case "down", "ctrl+n":
			down()
		case "up", "ctrl+p":
			up()
		case "backspace":
			if q := col.query; q != "" {
				col.query = q[:len(q)-1]
				m.refilterFilePicker()
			}
		default:
			runes := []rune(key)
			if len(runes) == 1 && runes[0] >= ' ' && runes[0] < 0x7f {
				col.query += string(runes[0])
				m.refilterFilePicker()
			}
		}
		return m, nil
	}

	switch key {
	case "esc", "ctrl+c", "q":
		m.closeFilePicker()
	case "enter":
		open()
	case "j", "down", "ctrl+n":
		down()
	case "k", "up", "ctrl+p":
		up()
	case "l", "right":
		m.drillIntoSelection()
	case "h", "left":
		m.popColumn()
	case "g":
		if len(col.filtered) > 0 {
			col.idx = col.filtered[0]
		}
	case "G":
		if len(col.filtered) > 0 {
			col.idx = col.filtered[len(col.filtered)-1]
		}
	case "/":
		col.filter = true
	}
	return m, nil
}

// openFile loads a file into the viewer, pushing it onto the history.
// Shared by followFocusedLink and the file picker.
func (m *model) openFile(path string) {
	src, err := os.ReadFile(path)
	if err != nil {
		m.status = "can't open: " + err.Error()
		return
	}
	m.saveScrollPos()
	m.history.UpdateTop(m.top)
	m.history.Push(nav.Entry{Path: path, Top: 0})
	m.current = doc{path: path, src: src, modTime: fileModTime(path)}
	// Restore the scroll position for this file if we've seen it
	// before.
	m.top = 0
	if t, ok := state.ScrollPos(path); ok {
		m.top = t
	}
	m.rebuild()
}

// collectSiblingMarkdown lists .md files directly inside dir (one
// level, no recursion) and returns them sorted with basename labels.
func collectSiblingMarkdown(dir string) (files, labels []string) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".md") {
			continue
		}
		files = append(files, filepath.Join(absDir, name))
		labels = append(labels, name)
	}
	return files, labels
}

// extractLocalLinksFromFile parses path as markdown and returns the
// local file references it contains, in document order, deduped.
// Skips schemed URLs (http://, mailto:, etc) and fragment-only links.
// Only files that exist on disk are returned. Labels are relative to
// the source file's directory.
func extractLocalLinksFromFile(path string) (files, labels []string) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	dir := filepath.Dir(path)
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	root := md.Parser().Parse(text.NewReader(src))

	seen := map[string]bool{}
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var target string
		switch node := n.(type) {
		case *ast.Link:
			target = string(node.Destination)
		case *ast.Image:
			target = string(node.Destination)
		default:
			return ast.WalkContinue, nil
		}
		target = strings.TrimSpace(target)
		if target == "" || strings.HasPrefix(target, "#") {
			return ast.WalkContinue, nil
		}
		if hasURLScheme(target) {
			return ast.WalkContinue, nil
		}
		// Strip #fragment / ?query for local paths.
		if i := strings.IndexAny(target, "#?"); i >= 0 {
			target = target[:i]
		}
		if target == "" {
			return ast.WalkContinue, nil
		}
		abs := target
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(dir, target)
		}
		abs = filepath.Clean(abs)
		if seen[abs] {
			return ast.WalkContinue, nil
		}
		if _, err := os.Stat(abs); err != nil {
			return ast.WalkContinue, nil
		}
		seen[abs] = true
		rel, rerr := filepath.Rel(dir, abs)
		if rerr != nil {
			rel = abs
		}
		files = append(files, abs)
		labels = append(labels, rel)
		return ast.WalkContinue, nil
	})
	return files, labels
}

// hasURLScheme reports whether target looks like "scheme://..." or
// "scheme:<anything>" (e.g. mailto:, data:, javascript:). Conservative
// — only letters, +, -, . count as scheme chars.
func hasURLScheme(target string) bool {
	i := strings.IndexByte(target, ':')
	if i <= 0 {
		return false
	}
	for _, r := range target[:i] {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '+' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// isSequencePrefix reports whether a single keystroke is the first
// half of a known two-key command (yy, za/zM/zR).
func isSequencePrefix(key string) bool {
	switch key {
	case "y", "z":
		return true
	}
	return false
}

// tryCompoundKey runs the command for a two-key sequence. Returns
// true if the sequence was recognised.
func (m *model) tryCompoundKey(s string) bool {
	switch s {
	case "yy":
		m.yankCurrentLine()
	case "za":
		m.toggleFoldAtCurrent()
	case "zM":
		if m.current.fold != nil {
			m.current.fold.CloseAll()
		}
	case "zR":
		if m.current.fold != nil {
			m.current.fold.OpenAll()
		}
	default:
		return false
	}
	return true
}

// toggleFoldAtCurrent flips the fold that contains the user's focal
// row — the cursor in cursor mode, otherwise the first heading at or
// above the viewport top so `za` behaves intuitively in a pager.
func (m *model) toggleFoldAtCurrent() {
	if m.current.fold == nil {
		return
	}
	row := m.top
	if m.cursorMode {
		row = m.cursorRow
	} else {
		// Find the most recent heading at or above the viewport top
		// so za collapses the section the user is reading.
		for i := len(m.current.headings) - 1; i >= 0; i-- {
			if m.current.headings[i].Row <= m.top {
				row = m.current.headings[i].Row
				break
			}
		}
	}
	m.current.fold.Toggle(row)
}

// adjustMaxWidth widens (+1) or narrows (-1) the max content width
// live. Clamped at a minimum of 20 (below which text becomes
// unreadable). The change triggers a rebuild so wrapping, margin
// centering, and multi-column sizing all update immediately.
//
// Base is the currently-displayed per-column width rather than
// theme.MaxWidth. That way each press has a visible effect in both
// the "ideal" and "shrink" branches of EffectiveLayout — narrowing
// always reduces perCol, widening always grows it up to what the
// terminal can fit.
//
// Column count stays sticky: +/- never changes it. Use 1/2/3 to
// pick the column count explicitly.
func (m *model) adjustMaxWidth(delta int) {
	const minWidth = 20
	base := m.colWidth
	if base <= 0 {
		base = m.width
	}
	nw := base + delta
	if nw < minWidth {
		nw = minWidth
	}
	m.theme.MaxWidth = nw
	m.rebuild()
	m.status = fmt.Sprintf("max_width: %d", nw)
}

// setColumns switches between 1/2/3 column layouts at runtime. The
// theme's Columns field is mutated and the canvas is rebuilt at the
// new per-column width. Config file sets the initial count; these
// keys override for the rest of the session.
func (m *model) setColumns(n int) {
	if n < 1 {
		n = 1
	}
	m.theme.Columns = n
	m.rebuild()
	m.status = fmt.Sprintf("columns: %d", n)
}

func (m *model) openPicker() {
	if len(m.current.headings) == 0 {
		m.status = "no headings"
		return
	}
	m.picker = pickerState{active: true, query: "", idx: 0}
	m.refilterPicker()
}

func (m *model) closePicker() {
	m.picker = pickerState{}
}

// refilterPicker updates the filtered heading index list from the
// current query. Simple case-insensitive substring match; can grow to
// a fuzzy score later.
func (m *model) refilterPicker() {
	q := strings.ToLower(m.picker.query)
	m.picker.filtered = m.picker.filtered[:0]
	for i, h := range m.current.headings {
		if q == "" || strings.Contains(strings.ToLower(h.Text), q) {
			m.picker.filtered = append(m.picker.filtered, i)
		}
	}
	if m.picker.idx >= len(m.picker.filtered) {
		m.picker.idx = 0
	}
}

func (m model) handlePickerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	down := func() {
		if m.picker.idx < len(m.picker.filtered)-1 {
			m.picker.idx++
		}
	}
	up := func() {
		if m.picker.idx > 0 {
			m.picker.idx--
		}
	}
	jump := func() {
		if len(m.picker.filtered) > 0 {
			h := m.current.headings[m.picker.filtered[m.picker.idx]]
			m.scrollTo(h.Row)
		}
		m.closePicker()
	}

	// Filter input mode: keystrokes edit the query until esc/enter.
	if m.picker.filter {
		switch key {
		case "esc", "ctrl+c":
			m.picker.filter = false
		case "enter":
			jump()
		case "down", "ctrl+n":
			down()
		case "up", "ctrl+p":
			up()
		case "backspace":
			if q := m.picker.query; q != "" {
				m.picker.query = q[:len(q)-1]
				m.refilterPicker()
			}
		default:
			runes := []rune(key)
			if len(runes) == 1 && runes[0] >= ' ' && runes[0] < 0x7f {
				m.picker.query += string(runes[0])
				m.refilterPicker()
			}
		}
		return m, nil
	}

	// Navigate mode (default): j/k move, / opens filter, enter jumps.
	switch key {
	case "esc", "ctrl+c", "q":
		m.closePicker()
	case "enter":
		jump()
	case "j", "down", "ctrl+n":
		down()
	case "k", "up", "ctrl+p":
		up()
	case "g":
		m.picker.idx = 0
	case "G":
		m.picker.idx = len(m.picker.filtered) - 1
		if m.picker.idx < 0 {
			m.picker.idx = 0
		}
	case "/":
		m.picker.filter = true
	}
	return m, nil
}

// --- Link focus + navigation ---

// visibleLinkIndices returns the indices of current.links whose row
// lies within the currently-visible canvas range, excluding rows
// hidden by folds. Used by link-selection mode to cycle through
// just what the user can see rather than the whole document.
func (m *model) visibleLinkIndices() []int {
	total := m.windowRows()
	if total <= 0 {
		return nil
	}
	var out []int
	remaining := total
	row := m.top
	maxRow := len(m.current.lines)
	for row < maxRow && remaining > 0 {
		if m.current.fold != nil && m.current.fold.IsHidden(row) {
			row++
			continue
		}
		for i, l := range m.current.links {
			if l.Row == row {
				out = append(out, i)
			}
		}
		row++
		remaining--
	}
	return out
}

// focusFirstVisibleLink moves the focus to the first link visible in
// the current viewport. Returns true if one was found.
func (m *model) focusFirstVisibleLink() bool {
	vis := m.visibleLinkIndices()
	if len(vis) == 0 {
		return false
	}
	m.linkIdx = vis[0]
	return true
}

// focusNextLink advances to the next visible link, wrapping within
// the visible set. No-ops (with a status) if no visible links.
func (m *model) focusNextLink() {
	vis := m.visibleLinkIndices()
	if len(vis) == 0 {
		m.status = "no links in view"
		return
	}
	// Find current position in the visible set; default to -1 so we
	// pick the first when the current focus isn't visible.
	pos := -1
	for i, idx := range vis {
		if idx == m.linkIdx {
			pos = i
			break
		}
	}
	m.linkIdx = vis[(pos+1)%len(vis)]
}

// focusPrevLink retreats to the previous visible link, wrapping.
func (m *model) focusPrevLink() {
	vis := m.visibleLinkIndices()
	if len(vis) == 0 {
		m.status = "no links in view"
		return
	}
	pos := 0
	for i, idx := range vis {
		if idx == m.linkIdx {
			pos = i
			break
		}
	}
	if pos == 0 {
		m.linkIdx = vis[len(vis)-1]
	} else {
		m.linkIdx = vis[pos-1]
	}
}

// followFocusedLink resolves the focused link and either navigates
// in-tool (for relative markdown paths) or opens externally via
// xdg-open (for URLs).
func (m *model) followFocusedLink() {
	if m.linkIdx < 0 || m.linkIdx >= len(m.current.links) {
		m.status = "no link under cursor"
		return
	}
	target := m.current.links[m.linkIdx].Target
	// External URL: dispatch to xdg-open, keep current doc loaded.
	if isURL(target) {
		_ = exec.Command("xdg-open", target).Start()
		m.status = "opened: " + target
		return
	}
	// In-doc anchor: scroll to the matching heading in the current doc.
	if strings.HasPrefix(target, "#") {
		m.jumpToAnchor(strings.TrimPrefix(target, "#"))
		return
	}
	// File path, optionally with a #anchor suffix. Load the file,
	// then apply the anchor once the rebuild has populated headings.
	path := target
	anchor := ""
	if i := strings.Index(path, "#"); i >= 0 {
		anchor = path[i+1:]
		path = path[:i]
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(m.current.path), path)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		m.status = "can't open: " + err.Error()
		return
	}
	m.saveScrollPos()
	m.history.UpdateTop(m.top)
	m.history.Push(nav.Entry{Path: path, Top: 0})
	m.current = doc{path: path, src: src, modTime: fileModTime(path)}
	m.top = 0
	if t, ok := state.ScrollPos(path); ok && anchor == "" {
		m.top = t
	}
	m.rebuild()
	if anchor != "" {
		m.jumpToAnchor(anchor)
	}
}

// --- Search ---

func (m *model) openSearchPrompt() {
	m.search.prompt = true
	m.search.edit = ""
}

func (m *model) commitSearch() {
	m.search.query = m.search.edit
	m.search.prompt = false
	m.recomputeSearchMatches()
	if len(m.search.matches) == 0 {
		m.status = "no matches"
		return
	}
	// Jump to the first match at or after the current top.
	m.search.idx = 0
	for i, h := range m.search.matches {
		if h.Row >= m.top {
			m.search.idx = i
			break
		}
	}
	m.scrollToMatch()
}

func (m *model) handleSearchPromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.search.prompt = false
		m.search.edit = ""
		return m, nil
	case "enter":
		m.commitSearch()
		return m, nil
	case "backspace":
		if q := m.search.edit; q != "" {
			m.search.edit = q[:len(q)-1]
		}
		return m, nil
	}
	runes := []rune(msg.String())
	if len(runes) == 1 && runes[0] >= ' ' && runes[0] < 0x7f {
		m.search.edit += string(runes[0])
	}
	return m, nil
}

// recomputeSearchMatches scans the current doc for the query.
// The query is treated as a Go regular expression (RE2) with the
// case-insensitive `(?i)` prefix implied — plain text patterns still
// match as substrings because they're valid regexes that happen to
// have no metacharacters. If the pattern fails to compile, falls
// back to a literal-substring search so a typo doesn't silently
// hide everything.
func (m *model) recomputeSearchMatches() {
	m.search.matches = nil
	q := m.search.query
	if q == "" {
		return
	}
	re, err := regexp.Compile("(?i)" + q)
	useRegex := err == nil

	for row := 0; row < m.current.canvas.Height(); row++ {
		cells := m.current.canvas.Row(row)
		var b strings.Builder
		for _, c := range cells {
			if c.Rune == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(c.Rune)
			}
		}
		line := b.String()

		if useRegex {
			for _, span := range re.FindAllStringIndex(line, -1) {
				start, end := span[0], span[1]
				if end <= start {
					// zero-width match; skip to avoid infinite loop
					continue
				}
				// Convert byte offsets to rune offsets so the match
				// column aligns with canvas cells.
				col := runeOffset(line, start)
				matchLen := runeOffset(line, end) - col
				m.search.matches = append(m.search.matches, searchHit{Row: row, Col: col, Len: matchLen})
			}
		} else {
			lower := strings.ToLower(line)
			qLower := strings.ToLower(q)
			offset := 0
			for {
				i := strings.Index(lower[offset:], qLower)
				if i < 0 {
					break
				}
				col := runeOffset(line, offset+i)
				end := runeOffset(line, offset+i+len(qLower))
				m.search.matches = append(m.search.matches, searchHit{Row: row, Col: col, Len: end - col})
				offset += i + len(qLower)
			}
		}
	}
}

// runeOffset converts a byte offset into a rune offset for s.
func runeOffset(s string, byteOff int) int {
	if byteOff <= 0 {
		return 0
	}
	if byteOff >= len(s) {
		return len([]rune(s))
	}
	return len([]rune(s[:byteOff]))
}

// advanceSearch moves forward (+1) or backward (-1) through the
// existing matches. When there are no committed matches, does nothing.
func (m *model) advanceSearch(dir int) {
	if m.search.query == "" {
		m.status = "no previous search"
		return
	}
	if len(m.search.matches) == 0 {
		m.status = "no matches"
		return
	}
	m.search.idx = (m.search.idx + dir + len(m.search.matches)) % len(m.search.matches)
	m.scrollToMatch()
}

func (m *model) scrollToMatch() {
	h := m.search.matches[m.search.idx]
	vh := m.viewportHeight()
	if h.Row < m.top || h.Row >= m.top+vh {
		m.top = h.Row - vh/3
		if m.top < 0 {
			m.top = 0
		}
	}
	m.clampTop()
}

// jumpToAnchor scrolls the current doc so the heading whose slug
// matches the given anchor sits where the scroll-mode config says.
func (m *model) jumpToAnchor(slug string) {
	for _, h := range m.current.headings {
		if h.Slug == slug {
			m.scrollTo(h.Row)
			return
		}
	}
	m.status = "anchor not found: #" + slug
}

// scrollTo positions the viewport so targetRow appears according to
// the theme's ScrollMode: "top" puts it at the top, "center" puts it
// in the middle, "preserve" only scrolls if the row is currently
// off-screen.
func (m *model) scrollTo(targetRow int) {
	vh := m.viewportHeight()
	switch m.theme.ScrollMode {
	case "center":
		m.top = targetRow - vh/2
	case "preserve":
		if targetRow < m.top || targetRow >= m.top+vh {
			m.top = targetRow
		}
	default: // "top"
		m.top = targetRow
	}
	m.clampTop()
}

func (m *model) goBack() {
	entry, ok := m.history.Back()
	if !ok {
		m.status = "no previous doc"
		return
	}
	m.saveScrollPos()
	m.history.UpdateTop(m.top)
	m.loadEntry(entry)
}

func (m *model) goForward() {
	entry, ok := m.history.Forward()
	if !ok {
		m.status = "no forward doc"
		return
	}
	m.saveScrollPos()
	m.history.UpdateTop(m.top)
	m.loadEntry(entry)
}

func (m *model) loadEntry(e nav.Entry) {
	src, err := os.ReadFile(e.Path)
	if err != nil {
		m.status = "can't reopen: " + err.Error()
		return
	}
	m.current = doc{path: e.Path, src: src, modTime: fileModTime(e.Path)}
	m.top = e.Top
	m.rebuild()
}

// --- Viewport rendering ---

func (m *model) clampTop() {
	total := len(m.current.lines)
	if m.top < 0 {
		m.top = 0
	}
	// If m.top lands on a hidden row, move to the next visible row
	// (or the previous if nothing below is visible).
	if m.current.fold != nil && m.top < total && m.current.fold.IsHidden(m.top) {
		for r := m.top; r < total; r++ {
			if !m.current.fold.IsHidden(r) {
				m.top = r
				break
			}
		}
	}
	// Cap so at most windowRows visible rows remain below m.top
	// (across all columns).
	visRows := m.visibleRowCount()
	windowH := m.windowRows()
	if visRows <= windowH {
		m.top = m.firstVisibleRow()
		return
	}
	remaining := 0
	maxTop := total
	for r := total - 1; r >= 0; r-- {
		if m.current.fold != nil && m.current.fold.IsHidden(r) {
			continue
		}
		remaining++
		if remaining == windowH {
			maxTop = r
			break
		}
	}
	if m.top > maxTop {
		m.top = maxTop
	}
}

func (m *model) visibleRowCount() int {
	total := len(m.current.lines)
	if m.current.fold == nil {
		return total
	}
	n := 0
	for r := 0; r < total; r++ {
		if !m.current.fold.IsHidden(r) {
			n++
		}
	}
	return n
}

func (m *model) firstVisibleRow() int {
	total := len(m.current.lines)
	for r := 0; r < total; r++ {
		if m.current.fold == nil || !m.current.fold.IsHidden(r) {
			return r
		}
	}
	return 0
}

func (m model) viewportHeight() int {
	h := m.height - 1 // status bar
	if h < 1 {
		return 1
	}
	return h
}

// windowRows returns the total number of visible rows across all
// columns — effectively the "page size" for scrolling math.
func (m model) windowRows() int {
	cols := m.columns
	if cols < 1 {
		cols = 1
	}
	return m.viewportHeight() * cols
}

func (m model) View() string {
	if m.quitting || m.height == 0 {
		return ""
	}
	if m.picker.active {
		return m.renderPicker()
	}
	if m.filePicker.active {
		return m.renderFilePicker()
	}
	if m.help {
		return m.renderHelp()
	}

	// Pack visible canvas rows into N columns, each holding up to vh
	// rows. Column 0 starts at m.top; column 1 picks up where
	// column 0 ran out (i.e. after vh visible rows); and so on.
	// Hidden (folded) rows are skipped and don't count toward a
	// column's capacity.
	vh := m.viewportHeight()
	cols := m.columns
	if cols < 1 {
		cols = 1
	}

	// colRows[ci][r] = canvas row placed in column ci at visual row r,
	// or -1 when the slot is empty.
	colRows := make([][]int, cols)
	for ci := range colRows {
		colRows[ci] = make([]int, vh)
		for r := range colRows[ci] {
			colRows[ci][r] = -1
		}
	}
	// rowToSlot[canvasRow] = (col, visualRow) for overlays.
	rowToSlot := make(map[int]struct{ col, r int }, cols*vh)

	cursor := m.top
	for ci := 0; ci < cols; ci++ {
		placed := 0
		for cursor < len(m.current.lines) && placed < vh {
			if m.current.fold != nil && m.current.fold.IsHidden(cursor) {
				cursor++
				continue
			}
			colRows[ci][placed] = cursor
			rowToSlot[cursor] = struct{ col, r int }{ci, placed}
			cursor++
			placed++
		}
	}

	// Start with each column's lines derived from its canvas rows.
	// colLines[ci][r] is the rendered string for that slot.
	colLines := make([][]string, cols)
	foldGlyph := lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Render(" ▸")
	for ci := 0; ci < cols; ci++ {
		colLines[ci] = make([]string, vh)
		for r := 0; r < vh; r++ {
			rowIdx := colRows[ci][r]
			if rowIdx < 0 {
				colLines[ci][r] = ""
				continue
			}
			s := m.current.lines[rowIdx]
			if m.current.fold != nil && m.current.fold.IsClosed(rowIdx) {
				s += foldGlyph
			}
			colLines[ci][r] = s
		}
	}

	// Apply overlays — cursor row first (subtle highlight), then
	// visual-selection rows (more pronounced reverse), then search
	// matches, then the focused link.
	if m.cursorMode && !m.visual.active {
		cursorBg := lipgloss.NewStyle().Background(lipgloss.Color("237"))
		if slot, ok := rowToSlot[m.cursorRow]; ok {
			colLines[slot.col][slot.r] = m.current.canvas.RenderRow(m.cursorRow, 0, m.colWidth, cursorBg)
		}
	}
	if m.visual.active {
		lo, hi := m.visual.anchorRow, m.visual.cursorRow
		if lo > hi {
			lo, hi = hi, lo
		}
		vsel := lipgloss.NewStyle().Reverse(true)
		for row := lo; row <= hi; row++ {
			slot, ok := rowToSlot[row]
			if !ok {
				continue
			}
			colLines[slot.col][slot.r] = m.current.canvas.RenderRow(row, 0, m.colWidth, vsel)
		}
	}
	if m.search.query != "" {
		match := lipgloss.NewStyle().Background(lipgloss.Color("11")).Foreground(lipgloss.Color("0"))
		focus := lipgloss.NewStyle().Background(lipgloss.Color("215")).Foreground(lipgloss.Color("0"))
		for i, h := range m.search.matches {
			slot, ok := rowToSlot[h.Row]
			if !ok {
				continue
			}
			style := match
			if i == m.search.idx {
				style = focus
			}
			colLines[slot.col][slot.r] = m.current.canvas.RenderRow(h.Row, h.Col, h.Col+h.Len, style)
		}
	}
	if m.linkMode && m.linkIdx >= 0 && m.linkIdx < len(m.current.links) {
		link := m.current.links[m.linkIdx]
		if slot, ok := rowToSlot[link.Row]; ok {
			colLines[slot.col][slot.r] = m.renderRowWithFocus(link.Row, link)
		}
	}

	// Assemble the viewport: left margin, then each column padded to
	// colWidth, separated by the gutter.
	marginPad := strings.Repeat(" ", m.leftMargin)
	gutterPad := strings.Repeat(" ", m.colGutter)
	var b strings.Builder
	for r := 0; r < vh; r++ {
		b.WriteString(marginPad)
		for ci := 0; ci < cols; ci++ {
			if ci > 0 {
				b.WriteString(gutterPad)
			}
			line := colLines[ci][r]
			w := lipgloss.Width(line)
			b.WriteString(line)
			// Pad to col width so subsequent columns stay aligned.
			// Skip padding on the last column to avoid trailing
			// whitespace on every row.
			if ci < cols-1 && w < m.colWidth {
				b.WriteString(strings.Repeat(" ", m.colWidth-w))
			}
		}
		b.WriteByte('\n')
	}
	if m.search.prompt {
		b.WriteString(m.renderSearchPrompt())
	} else {
		b.WriteString(m.statusBar())
	}
	return b.String()
}

// renderSearchPrompt is shown in place of the status bar while the
// user is typing a search query.
func (m model) renderSearchPrompt() string {
	promptStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("215")).Bold(true)
	cursor := lipgloss.NewStyle().Reverse(true).Render(" ")
	return promptStyle.Render("/") + m.search.edit + cursor
}

// helpMarkdown is the source document for the `?` overlay. It's
// rendered by scroll itself (dogfooding) via renderHelp.
// helpMarkdownWide is the 4-column layout shown on wide terminals
// (≥ 160 cols). Halves the vertical extent of each section by
// pairing rows side-by-side, matching the sesh cheatsheet's wide
// variant.
const helpMarkdownWide = "# scroll — keybindings\n" +
	"\n" +
	"## Scrolling\n" +
	"\n" +
	"| key | action | key | action |\n" +
	"| ---: | :--- | ---: | :--- |\n" +
	"| `j` / `down` | line down | `d` / `ctrl+d` | half-page down |\n" +
	"| `k` / `up` | line up | `u` / `ctrl+u` | half-page up |\n" +
	"| `f` / `ctrl+f` / `pgdn` | page down | `g` / `home` | top of doc |\n" +
	"| `b` / `ctrl+b` / `pgup` | page up | `G` / `end` | bottom of doc |\n" +
	"\n" +
	"## Links (tab enters link mode)\n" +
	"\n" +
	"| key | action | key | action |\n" +
	"| ---: | :--- | ---: | :--- |\n" +
	"| `tab` | enter link mode / next link | `enter` | follow focused link |\n" +
	"| `shift+tab` | previous visible link | `esc` | exit link mode |\n" +
	"| `ctrl+o` | back | `ctrl+i` | forward |\n" +
	"\n" +
	"## Headings\n" +
	"\n" +
	"| key | action | key | action |\n" +
	"| ---: | :--- | ---: | :--- |\n" +
	"| `space` | jump-to-heading picker | `L` | next deeper heading |\n" +
	"| `J` / `K` | next / prev same-level | `H` | prev shallower heading |\n" +
	"\n" +
	"## Heading picker (space)\n" +
	"\n" +
	"| key | action | key | action |\n" +
	"| ---: | :--- | ---: | :--- |\n" +
	"| `j` / `k` | move selection | `enter` | jump to heading |\n" +
	"| `g` / `G` | first / last item | `esc` / `q` | close picker |\n" +
	"| `/` | filter; enter applies |  |  |\n" +
	"\n" +
	"## File picker (ctrl+p, miller columns)\n" +
	"\n" +
	"| key | action | key | action |\n" +
	"| ---: | :--- | ---: | :--- |\n" +
	"| `j` / `k` | move selection | `g` / `G` | first / last item |\n" +
	"| `l` | drill into links | `/` | filter focused column |\n" +
	"| `h` | pop focus back | `enter` | open selected .md file |\n" +
	"|  |  | `esc` / `q` | close picker |\n" +
	"\n" +
	"## Search · Folds · Layout · Files\n" +
	"\n" +
	"| key | action | key | action |\n" +
	"| ---: | :--- | ---: | :--- |\n" +
	"| `/` | search (regex, nocase) | `za` | toggle fold at cursor |\n" +
	"| `n` / `N` | next / prev match | `zM` / `zR` | close / open all folds |\n" +
	"| `1` / `2` / `3` | 1 / 2 / 3 column layout | `ctrl+p` | miller-columns file picker |\n" +
	"| `+` / `-` | widen / narrow (1 cell) |  |  |\n" +
	"\n" +
	"## Cursor / visual / yank · Other\n" +
	"\n" +
	"| key | action | key | action |\n" +
	"| ---: | :--- | ---: | :--- |\n" +
	"| `V` | toggle movable cursor | `y` (visual) | yank selection |\n" +
	"| `j` / `k` (cursor) | move cursor up/down | `yy` / `Y` | yank current line |\n" +
	"| `v` (cursor) | start visual-line select | `esc` | exit back to scroll |\n" +
	"| `?` | this help overlay | `q` / `esc` / `ctrl+c` | quit |\n"

const helpMarkdown = "# scroll — keybindings\n" +
	"\n" +
	"## Scrolling\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `j` / `down` | line down |\n" +
	"| `k` / `up` | line up |\n" +
	"| `f` / `ctrl+f` / `pgdn` | page down |\n" +
	"| `b` / `ctrl+b` / `pgup` | page up |\n" +
	"| `d` / `ctrl+d` | half-page down |\n" +
	"| `u` / `ctrl+u` | half-page up |\n" +
	"| `g` / `home` | top of doc |\n" +
	"| `G` / `end` | bottom of doc |\n" +
	"\n" +
	"## Links (tab enters link mode)\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `tab` | enter link mode / next visible link |\n" +
	"| `shift+tab` | previous visible link |\n" +
	"| `enter` | follow focused link |\n" +
	"| `esc` | exit link mode |\n" +
	"| `ctrl+o` | back |\n" +
	"| `ctrl+i` | forward |\n" +
	"\n" +
	"## Headings\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `space` | jump-to-heading picker |\n" +
	"| `J` / `K` | next / prev same-level heading |\n" +
	"| `L` | next deeper heading (into a subsection) |\n" +
	"| `H` | prev shallower heading (out to a parent) |\n" +
	"\n" +
	"## Heading picker (space)\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `j` / `k` | move selection |\n" +
	"| `g` / `G` | first / last item |\n" +
	"| `/` | filter by typing; enter applies |\n" +
	"| `enter` | jump to heading |\n" +
	"| `esc` / `q` | close picker |\n" +
	"\n" +
	"## File picker (ctrl+p, miller columns)\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `j` / `k` | move selection in focused column |\n" +
	"| `l` | drill into links from selected file |\n" +
	"| `h` | pop focus back to the previous column |\n" +
	"| `g` / `G` | first / last item |\n" +
	"| `/` | filter focused column |\n" +
	"| `enter` | open selected .md file |\n" +
	"| `esc` / `q` | close picker |\n" +
	"\n" +
	"## Search\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `/` | search (regex, case-insensitive) |\n" +
	"| `n` / `N` | next / previous match |\n" +
	"\n" +
	"## Folds\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `za` | toggle fold at cursor |\n" +
	"| `zM` | close all folds |\n" +
	"| `zR` | open all folds |\n" +
	"\n" +
	"## Layout\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `1` / `2` / `3` | switch to 1 / 2 / 3 column layout |\n" +
	"| `+` / `-` | widen / narrow max content width (1 cell) |\n" +
	"\n" +
	"## Files\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `ctrl+p` | open miller-columns file picker |\n" +
	"\n" +
	"## Cursor / visual / yank\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `V` | toggle movable cursor (like tmux copy-mode) |\n" +
	"| `j` / `k` (cursor mode) | move cursor up / down |\n" +
	"| `v` (cursor mode) | start visual-line selection at cursor |\n" +
	"| `y` (visual) | yank selected lines to clipboard |\n" +
	"| `yy` / `Y` | yank current line (cursor row, or top) |\n" +
	"| `esc` (cursor/visual) | exit back to normal scroll |\n" +
	"\n" +
	"## Other\n" +
	"\n" +
	"| key | action |\n" +
	"| ---: | :--- |\n" +
	"| `?` | this help overlay |\n" +
	"| `q` / `esc` / `ctrl+c` | quit |\n"

// renderHelp draws the `?` keybinding reference. The help content
// lives in helpMarkdown and is rendered by scroll's own markdown
// pipeline so the overlay showcases the renderer it documents.
// j/k/g/G/ctrl+d/ctrl+u scroll within help; any other key dismisses
// (handled in handleHelpKey).
func (m model) renderHelp() string {
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	// Copy the user's theme so help overrides don't leak. Center
	// the top-level headings. Help auto-picks 2 columns when the
	// terminal is wide enough to fit 2 × MaxWidth + gutter,
	// overriding the user's theme setting so the help reads well
	// regardless of how the user has configured docs.
	helpTheme := *m.theme
	helpTheme.H1.Align = "center"
	helpTheme.H2.Align = "center"
	// Always render in a single document-column; the wide variant
	// uses 4-column tables to spread keys side-by-side, matching
	// the sesh cheatsheet layout.
	helpTheme.Columns = 1
	src := helpMarkdown
	if m.width >= 160 {
		src = helpMarkdownWide
	}
	layout := helpTheme.EffectiveLayout(m.width)
	res := render.Render([]byte(src), layout.ContentWidth, &helpTheme)
	lines := strings.Split(res.Canvas.String(), "\n")
	total := len(lines)

	// Reserve one row for the footer hint.
	viewH := m.height - 1
	if viewH < 1 {
		viewH = 1
	}

	cols := layout.Columns
	if cols < 1 {
		cols = 1
	}

	top := m.helpTop
	// page-size is viewH × cols — total visible rows when columns
	// are tiled side-by-side.
	pageRows := viewH * cols
	if top > total-pageRows {
		top = total - pageRows
	}
	if top < 0 {
		top = 0
	}

	// Fill each column's `viewH` slots, consuming lines in order.
	colLines := make([][]string, cols)
	for ci := range colLines {
		colLines[ci] = make([]string, viewH)
	}
	cursor := top
	for ci := 0; ci < cols; ci++ {
		for r := 0; r < viewH; r++ {
			if cursor < total {
				colLines[ci][r] = lines[cursor]
				cursor++
			} else {
				colLines[ci][r] = ""
			}
		}
	}

	marginPad := strings.Repeat(" ", layout.LeftMargin)
	gutter := strings.Repeat(" ", layout.Gutter)
	var b strings.Builder
	for r := 0; r < viewH; r++ {
		b.WriteString(marginPad)
		for ci := 0; ci < cols; ci++ {
			if ci > 0 {
				b.WriteString(gutter)
			}
			// Pad to content width so each column block has equal
			// visible width regardless of trailing-space stripping
			// upstream.
			line := colLines[ci][r]
			b.WriteString(line)
			w := lipgloss.Width(line)
			if w < layout.ContentWidth {
				b.WriteString(strings.Repeat(" ", layout.ContentWidth-w))
			}
		}
		b.WriteByte('\n')
	}

	consumed := cursor - top
	hint := " j/k scroll · any other key dismisses "
	if total > pageRows {
		hint = fmt.Sprintf(" %d-%d of %d · j/k scroll · any other key dismisses ",
			top+1, top+consumed, total)
	}
	b.WriteString(dim.Render(hint))
	return b.String()
}

// handleHelpKey scrolls or dismisses the help overlay. Only scroll
// keys stay in help; everything else closes so `?` behaves as a
// transient peek rather than a mode.
func (m model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Recompute rendered line count so scroll clamping matches the
	// current terminal width — rebuilding is cheap since help is
	// only ~150 rendered rows. Match renderHelp's theme overrides
	// and column-tiled page size so scroll keys page correctly.
	helpTheme := *m.theme
	helpTheme.H1.Align = "center"
	helpTheme.H2.Align = "center"
	helpTheme.Columns = 1
	src := helpMarkdown
	if m.width >= 160 {
		src = helpMarkdownWide
	}
	layout := helpTheme.EffectiveLayout(m.width)
	res := render.Render([]byte(src), layout.ContentWidth, &helpTheme)
	total := len(strings.Split(res.Canvas.String(), "\n"))
	viewH := m.height - 1
	if viewH < 1 {
		viewH = 1
	}
	cols := layout.Columns
	if cols < 1 {
		cols = 1
	}
	pageRows := viewH * cols
	maxTop := total - pageRows
	if maxTop < 0 {
		maxTop = 0
	}

	switch msg.String() {
	case "j", "down":
		if m.helpTop < maxTop {
			m.helpTop++
		}
	case "k", "up":
		if m.helpTop > 0 {
			m.helpTop--
		}
	case "ctrl+d", "d":
		m.helpTop += pageRows / 2
		if m.helpTop > maxTop {
			m.helpTop = maxTop
		}
	case "ctrl+u", "u":
		m.helpTop -= pageRows / 2
		if m.helpTop < 0 {
			m.helpTop = 0
		}
	case "ctrl+f", "f", "pgdown":
		m.helpTop += pageRows
		if m.helpTop > maxTop {
			m.helpTop = maxTop
		}
	case "ctrl+b", "b", "pgup":
		m.helpTop -= pageRows
		if m.helpTop < 0 {
			m.helpTop = 0
		}
	case "g", "home":
		m.helpTop = 0
	case "G", "end":
		m.helpTop = maxTop
	default:
		m.help = false
	}
	return m, nil
}

// renderFilePicker draws the miller-columns file picker overlay:
// breadcrumb row, then a sliding window of up to 3 side-by-side
// columns, with the focused column's selection inverted and other
// columns' selections shown dimmed.
func (m model) renderFilePicker() string {
	promptStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("215")).Bold(true)
	normalStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	pathStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	selStyle := lipgloss.NewStyle().Reverse(true)
	inactiveSelStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("215"))

	var b strings.Builder

	// --- Header: breadcrumb or filter prompt. -----------------------
	focused := m.filePicker.focused
	fcol := &m.filePicker.cols[focused]
	if fcol.filter {
		b.WriteString(promptStyle.Render("filter: ") + normalStyle.Render(fcol.query) + "\n")
	} else {
		b.WriteString(promptStyle.Render("open: ") + m.filePickerBreadcrumb(pathStyle, dimStyle) + "\n")
	}
	b.WriteString(dimStyle.Render(strings.Repeat("─", m.width)) + "\n")

	// --- Determine visible column window. --------------------------
	const maxVisible = 3
	total := len(m.filePicker.cols)
	visible := total
	if visible > maxVisible {
		visible = maxVisible
	}
	start := 0
	if total > maxVisible {
		// Prefer centring the focused column; clamp to bounds.
		start = focused - 1
		if start < 0 {
			start = 0
		}
		if start+maxVisible > total {
			start = total - maxVisible
		}
	}
	end := start + visible

	// --- Column widths. Reserve 2-space gutter between columns, and
	//     1 column each side for hidden-left / hidden-right markers.
	leftMark := " "
	rightMark := " "
	if start > 0 {
		leftMark = dimStyle.Render("‹")
	}
	if end < total {
		rightMark = dimStyle.Render("›")
	}
	const gutter = 2
	avail := m.width - 2 // for markers
	if visible > 1 {
		avail -= (visible - 1) * gutter
	}
	if avail < visible*8 {
		avail = visible * 8
	}
	colWidth := avail / visible

	// --- List area. -----------------------------------------------
	maxRows := m.height - 4
	if maxRows < 1 {
		maxRows = 1
	}

	// Pre-compute each visible column's scroll window and rendered
	// rows so we can zip them side-by-side.
	cols := make([][]string, visible)
	for vi := 0; vi < visible; vi++ {
		ci := start + vi
		col := &m.filePicker.cols[ci]
		cols[vi] = make([]string, maxRows)
		// Scroll so the selected row stays visible within maxRows.
		pos := selectedIdxInFiltered(col)
		if pos < 0 {
			pos = 0
		}
		first := 0
		if pos >= maxRows {
			first = pos - maxRows + 1
		}
		isFocused := ci == focused
		for r := 0; r < maxRows; r++ {
			idx := first + r
			if idx >= len(col.filtered) {
				cols[vi][r] = strings.Repeat(" ", colWidth)
				continue
			}
			raw := col.labels[col.filtered[idx]]
			label := truncate(raw, colWidth)
			padded := label + strings.Repeat(" ", colWidth-lipgloss.Width(label))
			isSel := col.filtered[idx] == col.idx
			switch {
			case isSel && isFocused:
				cols[vi][r] = selStyle.Render(padded)
			case isSel && !isFocused:
				cols[vi][r] = inactiveSelStyle.Render(padded)
			default:
				cols[vi][r] = normalStyle.Render(padded)
			}
		}
	}

	gutterPad := strings.Repeat(" ", gutter)
	for r := 0; r < maxRows; r++ {
		b.WriteString(leftMark)
		for vi := 0; vi < visible; vi++ {
			if vi > 0 {
				b.WriteString(gutterPad)
			}
			b.WriteString(cols[vi][r])
		}
		b.WriteString(rightMark)
		b.WriteByte('\n')
	}

	// --- Footer. --------------------------------------------------
	b.WriteString(dimStyle.Render(strings.Repeat("─", m.width)) + "\n")
	if fcol.filter {
		b.WriteString(dimStyle.Render(" type to filter · enter=open · esc=back "))
	} else {
		b.WriteString(dimStyle.Render(" j/k=nav · h/l=cols · /=filter · enter=open · esc=close "))
	}
	return b.String()
}

// filePickerBreadcrumb renders the selected-file trail across columns
// as "col0.sel > col1.sel > col2.sel", bolding the focused column's
// entry. Used in the picker's nav-mode header.
func (m model) filePickerBreadcrumb(pathStyle, dimStyle lipgloss.Style) string {
	parts := make([]string, 0, len(m.filePicker.cols))
	for i, col := range m.filePicker.cols {
		label := ""
		if col.idx >= 0 && col.idx < len(col.labels) {
			label = col.labels[col.idx]
		}
		if label == "" {
			label = "(empty)"
		}
		if i == m.filePicker.focused {
			parts = append(parts, pathStyle.Bold(true).Render(label))
		} else {
			parts = append(parts, pathStyle.Render(label))
		}
	}
	sep := dimStyle.Render(" › ")
	return strings.Join(parts, sep)
}

// truncate shortens s to fit in width columns, adding an ellipsis if
// it was cut. Assumes s contains only printable ASCII-ish runes so
// lipgloss.Width == len in typical use; for pathological widths we
// fall back to rune-based truncation.
func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	runes := []rune(s)
	if width <= 1 {
		return string(runes[:1])
	}
	return string(runes[:width-1]) + "…"
}

func (m model) renderPicker() string {
	indent := func(level int) string {
		if level < 1 {
			return ""
		}
		return strings.Repeat("  ", level-1)
	}
	promptStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("215")).Bold(true)
	normalStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	selStyle := lipgloss.NewStyle().Reverse(true)

	var b strings.Builder
	header := "jump"
	if m.picker.filter {
		header = "filter"
	}
	b.WriteString(promptStyle.Render(header+": ") + normalStyle.Render(m.picker.query) + "\n")
	b.WriteString(dimStyle.Render(strings.Repeat("─", m.width)) + "\n")

	maxRows := m.height - 4 // header, divider, footer, bottom
	if maxRows < 1 {
		maxRows = 1
	}
	rows := 0
	start := 0
	if m.picker.idx >= maxRows {
		start = m.picker.idx - maxRows + 1
	}
	for i := start; i < len(m.picker.filtered) && rows < maxRows; i++ {
		h := m.current.headings[m.picker.filtered[i]]
		line := indent(h.Level) + h.Text
		if i == m.picker.idx {
			b.WriteString(selStyle.Render(line) + "\n")
		} else {
			b.WriteString(normalStyle.Render(line) + "\n")
		}
		rows++
	}
	for rows < maxRows {
		b.WriteByte('\n')
		rows++
	}
	b.WriteString(dimStyle.Render(strings.Repeat("─", m.width)) + "\n")
	if m.picker.filter {
		b.WriteString(dimStyle.Render(" type to filter · enter=jump · esc=back "))
	} else {
		b.WriteString(dimStyle.Render(" j/k=nav · /=filter · enter=jump · esc=close "))
	}
	return b.String()
}

// renderRowWithFocus re-emits the canvas row with the link span
// overlaid in reverse video. Uses the canvas's RenderRow helper so
// styles beyond the link (inline code spans, bold, etc.) are
// preserved.
func (m model) renderRowWithFocus(row int, link nav.Link) string {
	focus := lipgloss.NewStyle().Foreground(lipgloss.Color("12")).Underline(true).Reverse(true)
	return m.current.canvas.RenderRow(row, link.Col, link.End, focus)
}

func (m model) statusBar() string {
	pos := "top"
	total := len(m.current.lines)
	windowH := m.windowRows()
	if total > windowH {
		switch {
		case m.top == 0:
			pos = "top"
		case m.top+windowH >= total:
			pos = "bot"
		default:
			pct := (m.top * 100) / (total - windowH)
			pos = fmt.Sprintf("%d%%", pct)
		}
	} else {
		pos = "all"
	}
	name := m.current.path
	if name == "-" {
		name = "(stdin)"
	}
	// Navigation hints: show ◀/▶ when back/forward is possible.
	hints := ""
	if m.history.CanBack() {
		hints += "◀"
	} else {
		hints += " "
	}
	if m.history.CanForward() {
		hints += "▶"
	} else {
		hints += " "
	}
	if m.linkMode && m.linkIdx >= 0 && m.linkIdx < len(m.current.links) {
		hints += fmt.Sprintf(" link %d/%d", m.linkIdx+1, len(m.current.links))
	}
	if m.search.query != "" && len(m.search.matches) > 0 {
		hints += fmt.Sprintf(" · /%s %d/%d", m.search.query, m.search.idx+1, len(m.search.matches))
	}
	hints += " · ? for help"
	right := fmt.Sprintf(" %s  %s ", hints, pos)
	left := fmt.Sprintf(" %s ", name)
	if m.status != "" {
		left = fmt.Sprintf(" %s · %s ", name, m.status)
	}
	mid := m.width - visibleWidth(left) - visibleWidth(right)
	if mid < 0 {
		mid = 0
	}
	// Theme-driven status bar. When StatusBar has Color or
	// Background set, use those. Otherwise fall back to reverse-
	// video for the terminal-agnostic look.
	var barStyle lipgloss.Style
	sb := m.theme.StatusBar
	if sb.Color != "" || sb.Background != "" {
		barStyle = sb.Style()
	} else {
		barStyle = lipgloss.NewStyle().Reverse(true)
	}
	return barStyle.Render(left + strings.Repeat(" ", mid) + right)
}

func visibleWidth(s string) int {
	return len([]rune(stripANSI(s)))
}

// stripANSI removes CSI escape sequences from s. Good enough for the
// status-bar rune count and the focused-link overlay.
func stripANSI(s string) string {
	var b strings.Builder
	i := 0
	r := []rune(s)
	for i < len(r) {
		if r[i] == 0x1b && i+1 < len(r) && r[i+1] == '[' {
			// skip past the terminator (any letter in 0x40-0x7e)
			j := i + 2
			for j < len(r) {
				c := r[j]
				if c >= 0x40 && c <= 0x7e {
					j++
					break
				}
				j++
			}
			i = j
			continue
		}
		b.WriteRune(r[i])
		i++
	}
	return b.String()
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "mailto:")
}
