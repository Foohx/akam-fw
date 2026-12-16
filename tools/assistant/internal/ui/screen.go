package ui

// A screen is a full-screen layout drawn by the session exactly as designed: the AKAM chip and where
// you are on the first line, the list between two rules, the keys of the screen on the last line.
// The flow describes it with styled runs (roles, never colours); the session draws it with its theme.
// Board.Frame carries it, so the same Board mechanism (rows, cursor, keys) drives it.

// Role names a text style of the theme. Colours live in the theme only.
type Role string

const (
	RoleText  Role = ""     // default text
	RoleBold  Role = "b"    // bold
	RoleMuted Role = "m"    // muted: labels, hints
	RoleSec   Role = "d"    // secondary text
	RoleBrand Role = "r"    // brand red
	RoleKey   Role = "k"    // key hint: brand red, bold
	RoleHere  Role = "R"    // the last path segment: brand red, bold
	RoleOK    Role = "g"    // success, online
	RoleWarn  Role = "y"    // warning, update, confirm
	RoleErr   Role = "e"    // error text
	RoleDim   Role = "dimr" // the dim rule colour
	RoleChipE Role = "E"    // the ERROR chip
	RoleChipY Role = "Y"    // the amber chip
	RoleCur   Role = "c"    // the text cursor
)

// Span is a run of text in one role.
type Span struct {
	Text string
	Role Role
}

// BoxLine is the body of a box.
type BoxLine []Span

// ScreenBox is a rounded box in the body.
type ScreenBox struct {
	Title []Span
	Lines []BoxLine
	Role  Role // border colour: RoleDim, RoleErr or RoleWarn
}

// ScreenLine is one line of the body: left-aligned runs, optionally right-aligned runs, a selected
// row, a blank, or a box. The renderer pads and clips to the width.
type ScreenLine struct {
	Left  []Span
	Right []Span // right-aligned (a status, a count)
	Row   bool   // a row of a list: three columns on the left for the marker
	Sel   bool   // the selected row (a Row): marker, bold name, background
	Cont  bool   // the second line of a selected two-line row: background, no marker
	Box   *ScreenBox
}

// ScreenKey is one key hint of the last line.
type ScreenKey struct{ Key, Word string }

// Screen is one full-screen layout at a given width.
type Screen struct {
	Left  []Span // after the chip: where you are
	Right []Span // right-aligned on the first line
	Body  []ScreenLine
	Keys  []ScreenKey // the last line, dropped from the right when the window is narrow
}

// S is a shorthand for a run.
func S(role Role, text string) Span { return Span{Text: text, Role: role} }

// ScreenGlyphs are the characters a screen uses for states, so the flow stays free of glyph choices
// (Unicode or ASCII is the theme's decision).
type ScreenGlyphs struct {
	Online, Offline, Unknown string // camera dots
	Up                       string // update available
	Arrow                    string // 2.3.1 -> 2.4.0
	Dot                      string // separator of facts on one line
	Chev                     string // breadcrumb separator
	Tick, Warn, Err          string // state glyphs
}

// Framer builds the screen for a window width, the row under the cursor, and the glyph set.
type Framer func(w, cursor int, g ScreenGlyphs) Screen
