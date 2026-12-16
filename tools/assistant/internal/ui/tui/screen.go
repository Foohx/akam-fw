package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/Foohx/akam-fw/tools/assistant/internal/textsafe"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// This file draws a ui.Screen (the full-screen layouts of the Akam assistant): the AKAM chip and where
// you are, a red rule, the body, a dim rule, the keys of the screen. Roles become styles here and
// nowhere else; the glyphs come from the theme (Unicode or ASCII).

// ScreenGlyphs are the state glyphs of this theme for the flows that build screens.
func (t *Theme) ScreenGlyphs() ui.ScreenGlyphs {
	g := t.Glyphs
	warn, errG := "!", g.Err
	if g.Tick != "✓" {
		errG = "x"
	}
	return ui.ScreenGlyphs{Online: g.Online, Offline: g.Offline, Unknown: g.Unknown, Up: g.Up, Arrow: g.Arrow,
		Dot: g.Dot, Chev: g.Chev, Tick: g.Tick, Warn: warn, Err: errG}
}

// roleStyle is the style of a role; on the selected row the background is added to every run.
func (t *Theme) roleStyle(r ui.Role, sel bool) lipgloss.Style {
	var st lipgloss.Style
	switch r {
	case ui.RoleBold:
		st = t.Bold
	case ui.RoleMuted:
		st = t.Muted
	case ui.RoleSec:
		st = t.Sec
	case ui.RoleBrand:
		st = t.Brand
	case ui.RoleKey, ui.RoleHere:
		st = t.Brand.Bold(true)
	case ui.RoleOK:
		st = t.OK
	case ui.RoleWarn:
		st = t.Warn
	case ui.RoleErr:
		st = t.Err
	case ui.RoleDim:
		st = t.RuleFoot
	case ui.RoleChipE:
		st = t.ChipErr
	case ui.RoleChipY:
		st = t.ChipWarn
	case ui.RoleCur:
		st = t.Rev
	default:
		st = t.Bold.Bold(false)
	}
	if sel && t.SelBg != "" {
		st = st.Background(t.SelBg)
	}
	return st
}

func spansWidth(sp []ui.Span) int {
	w := 0
	for _, s := range sp {
		w += lipgloss.Width(s.Text)
	}
	return w
}

// renderSpans draws runs; on a selected row the plain runs are bold (muted and secondary stay light).
func (t *Theme) renderSpans(sp []ui.Span, sel bool) string {
	var b strings.Builder
	for _, s := range sp {
		if s.Text == "" {
			continue
		}
		st := t.roleStyle(s.Role, sel)
		if sel && (s.Role == ui.RoleText || s.Role == ui.RoleBold) {
			st = st.Bold(true)
		}
		b.WriteString(st.Render(s.Text))
	}
	return b.String()
}

// clipSpans cuts runs to at most n columns, with an ellipsis when something was cut.
func (t *Theme) clipSpans(sp []ui.Span, n int) []ui.Span {
	if spansWidth(sp) <= n {
		return sp
	}
	var out []ui.Span
	left := n - lipgloss.Width(t.Glyphs.Ellipsis)
	for _, s := range sp {
		w := lipgloss.Width(s.Text)
		if w <= left {
			out = append(out, s)
			left -= w
			continue
		}
		out = append(out, ui.Span{Text: truncW(s.Text, max(left, 0), ""), Role: s.Role})
		break
	}
	return append(out, ui.Span{Text: t.Glyphs.Ellipsis, Role: ui.RoleMuted})
}

// screenLine draws one body line in exactly w columns.
func (t *Theme) screenLine(l ui.ScreenLine, w int) string {
	if l.Box != nil {
		return "" // boxes are expanded by boxLines
	}
	sel := l.Sel
	prefix := ""
	switch {
	case sel && l.Cont:
		prefix = t.roleStyle(ui.RoleText, true).Render("   ")
	case sel:
		prefix = t.roleStyle(ui.RoleText, true).Render(" ") + t.Sel.Background(t.SelBg).Render(t.Glyphs.Marker) + t.roleStyle(ui.RoleText, true).Render(" ")
	case l.Row:
		prefix = "   "
	}
	pw := 0
	if sel || l.Row {
		pw = 3
	}
	if l.Cont {
		sel = true
	}
	right := l.Right
	rw := spansWidth(right)
	avail := w - pw - 1 // one column of right margin
	left := l.Left
	if rw > 0 && spansWidth(left)+rw+1 > avail {
		left = t.clipSpans(left, max(avail-rw-1, 4))
	}
	left = t.clipSpans(left, avail)
	gap := avail - spansWidth(left) - rw
	if rw > 0 && gap < 1 {
		right, rw, gap = nil, 0, avail-spansWidth(left)
	}
	line := prefix + t.renderSpans(left, sel)
	if sel && t.SelBg != "" {
		bgs := t.roleStyle(ui.RoleText, true)
		line += bgs.Render(strings.Repeat(" ", max(gap, 0))) + t.renderSpans(right, true) + bgs.Render(" ")
	} else {
		line += strings.Repeat(" ", max(gap, 0)) + t.renderSpans(right, sel) + " "
	}
	return line
}

// boxLines draws a box in w-1 columns (one column of margin on each side, like the rest).
func (t *Theme) boxLines(b *ui.ScreenBox, w int) []string {
	st := t.roleStyle(b.Role, false)
	if b.Role == "" {
		st = t.RuleFoot
	}
	g := t.Glyphs.Box
	tw := spansWidth(b.Title)
	out := []string{" " + st.Render(g.TL+g.H) + " " + t.renderSpans(b.Title, false) + " " + st.Render(strings.Repeat(g.H, max(w-7-tw, 1))+g.TR)}
	iw := w - 6
	for _, l := range b.Lines {
		sp := t.clipSpans(l, iw)
		out = append(out, " "+st.Render(g.V)+" "+t.renderSpans(sp, false)+strings.Repeat(" ", max(iw-spansWidth(sp), 0))+" "+st.Render(g.V))
	}
	return append(out, " "+st.Render(g.BL+strings.Repeat(g.H, max(w-4, 1))+g.BR))
}

// screenHead is the first line: the chip, where you are, and the right-aligned facts.
func (t *Theme) screenHead(sc ui.Screen, w int) string {
	chip := t.Chip.Render(" AKAM ")
	left := t.clipSpans(sc.Left, max(w-9, 4))
	right := sc.Right
	rw := spansWidth(right)
	used := 1 + 6 + 1 + spansWidth(left)
	if used+rw+2 >= w {
		right, rw = nil, 0
	}
	gap := max(w-used-rw-1, 0)
	return " " + chip + " " + t.renderSpans(left, false) + strings.Repeat(" ", gap) + t.renderSpans(right, false)
}

// screenFoot is the key line; keys drop from the right until it fits.
func (t *Theme) screenFoot(keys []ui.ScreenKey, w int) string {
	n := len(keys)
	width := func(n int) int {
		x := 1
		for i := 0; i < n; i++ {
			if i > 0 {
				x += 2
			}
			x += lipgloss.Width(keys[i].Key) + 1 + lipgloss.Width(keys[i].Word)
		}
		return x
	}
	for n > 1 && width(n) > w-1 {
		n--
	}
	var parts []string
	for _, k := range keys[:n] {
		parts = append(parts, t.roleStyle(ui.RoleKey, false).Render(k.Key)+" "+t.Muted.Render(k.Word))
	}
	return " " + strings.Join(parts, "  ")
}

// screenView draws the whole window (h lines) of a Screen board.
func (m *sessModel) screenView(sc ui.Screen) []string {
	sc = cleanScreen(sc)
	th, w, h := m.th, m.w, m.h
	avail := max(h-4, 1)
	var body []string
	selAt := -1
	for _, l := range sc.Body {
		if l.Box != nil {
			body = append(body, th.boxLines(l.Box, w)...)
			continue
		}
		if l.Sel {
			selAt = len(body)
		}
		body = append(body, th.screenLine(l, w))
	}
	if m.board != nil && m.board.help {
		body = append(body, "")
		for _, l := range m.board.b.Help {
			for _, x := range wrapW(l, max(w-4, 8)) {
				body = append(body, "  "+th.Muted.Render(x))
			}
		}
	}
	top := 0
	if len(body) > avail && selAt >= avail {
		top = min(selAt-avail+1, len(body)-avail)
	}
	body = body[top:min(top+avail, len(body))]
	for len(body) < avail {
		body = append(body, "")
	}
	if m.strip != nil && body[len(body)-1] == "" {
		body[len(body)-1] = m.stripLine(w)
	}
	rule := func(st lipgloss.Style) string { return " " + st.Render(strings.Repeat(th.Glyphs.Rule, max(w-2, 0))) }
	out := []string{th.screenHead(sc, w), rule(th.RuleHead)}
	out = append(out, body...)
	out = append(out, rule(th.RuleFoot), th.screenFoot(sc.Keys, w))
	return out
}

// cleanScreen strips control characters from every run (names and values come from the network or
// from files): a screen never carries an escape sequence.
func cleanScreen(sc ui.Screen) ui.Screen {
	cs := func(in []ui.Span) []ui.Span {
		out := make([]ui.Span, len(in))
		for i, s := range in {
			out[i] = ui.Span{Text: textsafe.Clean(s.Text), Role: s.Role}
		}
		return out
	}
	out := ui.Screen{Left: cs(sc.Left), Right: cs(sc.Right), Keys: sc.Keys}
	for _, l := range sc.Body {
		nl := l
		nl.Left, nl.Right = cs(l.Left), cs(l.Right)
		if l.Box != nil {
			b := *l.Box
			b.Title = cs(l.Box.Title)
			b.Lines = nil
			for _, bl := range l.Box.Lines {
				b.Lines = append(b.Lines, cs(bl))
			}
			nl.Box = &b
		}
		out.Body = append(out.Body, nl)
	}
	return out
}
