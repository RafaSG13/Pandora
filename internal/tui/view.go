package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/RafaSG13/Pandora/internal/gen"
	"github.com/RafaSG13/Pandora/internal/store"
	"github.com/RafaSG13/Pandora/internal/version"
)

var maskedValue = strings.Repeat(g.mask, 12)

// asciiReplacer maps the non-ASCII characters that appear in literal strings
// to single-column ASCII, so PANDORA_ASCII never needs a wider layout.
var asciiReplacer = strings.NewReplacer(
	"✓", "+", "✗", "x", "—", "-", "–", "-", "…", ".", "↑", "^", "↓", "v", "→", ">", "×", "x",
	"·", "-", "•", "*", "●", "*", "◆", "#", "▌", ">", "█", "#", "░", "-", "┃", "#", "┆", "|", "“", `"`, "”", `"`,
)

func (m model) View() string {
	if g.ascii {
		return asciiReplacer.Replace(m.view())
	}
	return m.view()
}

func (m model) view() string {
	if m.width == 0 {
		return "Loading…"
	}
	if m.width < minWidth || m.height < minHeight {
		msg := fmt.Sprintf("Terminal too small\n%d×%d now, %d×%d needed", m.width, m.height, minWidth, minHeight)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, subtleStyle.Render(msg))
	}

	switch m.mode {
	case modeUnlock, modeSetup:
		return m.renderAuth()
	case modeForm:
		return m.placeModal(m.renderForm())
	case modeConfirmDelete:
		return m.placeModal(m.renderConfirmDelete())
	case modeHistory:
		return m.placeModal(m.renderHistory())
	case modeView:
		return m.placeModal(m.renderViewer())
	case modePicker:
		return m.placeModal(m.renderPicker())
	case modeProfiles:
		return m.placeModal(m.renderProfiles())
	case modeMerge:
		return m.placeModal(m.renderConfirmMerge())
	case modeHelp:
		return m.placeModal(m.renderHelpOverlay())
	}

	rule := subtleStyle.Render(strings.Repeat(g.rule, m.width))
	body := m.renderBody()
	lines := []string{m.renderHeader(), rule}
	lines = append(lines, strings.Split(body, "\n")...)
	paneBottom := len(lines) - 1
	// Keep the footer pinned to the bottom when the panes fit their content.
	for len(lines) < m.height-2 {
		lines = append(lines, "")
	}
	lines = append(lines, m.renderCountdowns(), m.renderHelp())

	if m.statusMsg != "" {
		lines = overlayToast(lines, paneBottom-1, m.renderToast(), m.width)
	}
	return strings.Join(lines, "\n")
}

func (m model) renderHeader() string {
	left := subtleStyle.Render(g.logo) + " " + gradientText("PANDORA")

	chip := lipgloss.NewStyle().Foreground(success).Render(g.dot + " unlocked")
	// Right-hand pieces in priority order; those that do not fit are dropped.
	pieces := []string{subtleStyle.Render(count(m.total)), chip}
	if m.expiring > 0 {
		pieces = append(pieces, lipgloss.NewStyle().Foreground(warning).Bold(true).Render(fmt.Sprintf("%s %d expiring", g.clock, m.expiring)))
	}

	right := pieces[0]
	for _, p := range pieces[1:] {
		next := p + "  " + right
		if lipgloss.Width(left)+1+lipgloss.Width(next) > m.width {
			break
		}
		right = next
	}
	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	return left + strings.Repeat(" ", gap) + right
}

// renderBody draws the panes, or the welcome / error screen when there are no
// secrets to show.
func (m model) renderBody() string {
	if m.total == 0 {
		return m.renderEmpty()
	}
	leftW, rightW := m.paneWidths()
	h := m.paneOuter() - 2 // lipgloss Height excludes the border

	left := paneStyle.BorderForeground(accent).Width(leftW).Height(h).Render(m.listView())
	right := paneStyle.BorderForeground(subtle).Width(rightW).Height(h).Render(m.renderDetail(rightW-4, h-2))
	left = tagTopBorder(left, "Secrets", lipgloss.NewStyle().Foreground(accent))
	right = tagTopBorder(right, "Details", lipgloss.NewStyle().Foreground(subtle))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, "  ", right)
}

// vaultArt is a small vault drawn with the active border glyphs.
func vaultArt() string {
	b := g.border
	row := func(l, fill, r string, n int) string { return l + strings.Repeat(fill, n) + r }
	return strings.Join([]string{
		row(b.TopLeft, b.Top, b.TopRight, 13),
		b.Left + "   " + row(b.TopLeft, b.Top, b.TopRight, 5) + "   " + b.Right,
		b.Left + "   " + b.Left + "  " + g.dot + "  " + b.Right + "   " + b.Right,
		b.Left + "   " + row(b.BottomLeft, b.Bottom, b.BottomRight, 5) + "   " + b.Right,
		row(b.BottomLeft, b.Bottom, b.BottomRight, 13),
	}, "\n")
}

// renderEmpty is the first-run welcome, or the error state when the metadata
// could not be read. The card gives up its parts, art first, until it fits the
// pane: at the 60×18 floor there are only ten rows.
func (m model) renderEmpty() string {
	inner := min(m.width-8, 60)
	wrap := func(s string) []string {
		return strings.Split(subtleStyle.Width(inner).Align(lipgloss.Center).Render(s), "\n")
	}

	var head, para, cta []string
	// layouts lists what to keep, richest first: art, paragraph, call to action.
	layouts := [][3]bool{{true, true, true}, {false, true, true}, {false, false, true}}
	if m.loadErr != "" {
		head = []string{lipgloss.NewStyle().Bold(true).Foreground(danger).Render("Could not load your secrets")}
		para = wrap(m.loadErr)
		cta = wrap("Your metadata file is left untouched. Fix the problem and reload.")
		layouts[2] = [3]bool{false, true, false} // the error itself matters more than the advice
	} else {
		head = []string{lipgloss.NewStyle().Bold(true).Foreground(accent).Render("Welcome to Pandora")}
		para = wrap("Your secrets live in an encrypted vault file on this computer, protected by your master password. " +
			"Names, notes and values are all encrypted; Pandora never uses the network.")
		cta = []string{textStyle.Bold(true).Render("Press " + keyStyle.Render(m.keys.first("new")) + " to add your first secret")}
	}
	art := strings.Split(lipgloss.NewStyle().Foreground(accent).Render(vaultArt()), "\n")

	h := m.paneOuter() - 2
	rows := h - 2 // the pane pads one row above and below
	var lines []string
	for _, keep := range layouts {
		lines = nil
		if keep[0] {
			lines = append(lines, art...)
			lines = append(lines, "")
		}
		lines = append(lines, head...)
		if keep[1] {
			lines = append(lines, "")
			lines = append(lines, para...)
		}
		if keep[2] {
			lines = append(lines, "")
			lines = append(lines, cta...)
		}
		if len(lines) <= rows {
			break
		}
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	card := lipgloss.JoinVertical(lipgloss.Center, lines...)

	return paneStyle.BorderForeground(accent).Width(m.width - 2).Height(h).
		Render(lipgloss.Place(m.width-6, h-2, lipgloss.Center, lipgloss.Center, card))
}

// listView renders the list scrolled to m.scroll: the title and status bars
// followed by a window of whole items cropped from the single-page list, with
// a scrollbar when not everything fits. bubbles' bars do not wrap or truncate,
// so a long category name or the filter prompt would widen every line and make
// the pane wrap them; the bars are drawn here and each line is clamped to the
// list width.
func (m model) listView() string {
	lines := strings.Split(m.list.View(), "\n")
	if len(lines) <= listChrome {
		return strings.Join(lines, "\n")
	}
	listW := m.list.Width()
	n, view, rows := len(m.list.VisibleItems()), m.itemsInView(), m.rowsPer()

	state := m.list.FilterState()
	if state != list.Filtering {
		lines[0] = m.list.Styles.Title.Render("  " + truncate(m.list.Title, max(1, listW-2)))
	}
	switch {
	case state == list.Unfiltered && n > 0: // position indicator replaces "N items"
		lines[2] = subtleStyle.Render("  " + truncate(fmt.Sprintf("%d/%d %s by %s", m.list.Index()+1, n, g.sep, m.sort), max(1, listW-2)))
	case state == list.Filtering && n == 0: // bubbles' "Nothing matched • N filtered" is wider than the pane
		lines[2] = subtleStyle.Render("  No match")
	case state == list.FilterApplied:
		found := "no match"
		if n > 0 {
			found = fmt.Sprintf("%d of %d", n, len(m.list.Items()))
		}
		term := truncate(strings.TrimSpace(m.list.FilterValue()), 10)
		lines[2] = subtleStyle.Render("  " + truncate(fmt.Sprintf("“%s” %s %s", term, g.sep, found), max(1, listW-2)))
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], listW, "")
	}

	start := min(listChrome+m.scroll*rows, len(lines))
	end := min(start+view*rows-(rows-m.textLines()), len(lines))
	items := lines[start:end]

	if n > view {
		thumbH := max(1, len(items)*view/n)
		thumbTop := (len(items) - thumbH) * m.scroll / (n - view)
		for i, l := range items {
			bar := subtleStyle.Render(g.track)
			if i >= thumbTop && i < thumbTop+thumbH {
				bar = lipgloss.NewStyle().Foreground(accent).Render(g.thumb)
			}
			items[i] = l + strings.Repeat(" ", max(0, listW-lipgloss.Width(l))) + " " + bar
		}
	}
	return strings.Join(append(lines[:listChrome:listChrome], items...), "\n")
}

// detailRow is one line of the card's metadata block. Rows are dropped, the
// highest drop first, when the card is too short for all of them.
type detailRow struct {
	text string
	drop int
}

// boxRect locates the detail card's value box: its first row relative to the
// card's first line and its height. The zero value means there is no box.
type boxRect struct{ top, height int }

// renderDetail draws the selected secret as a card inside a w×h content area.
func (m model) renderDetail(w, h int) string {
	card, _ := m.detailCard(w, h)
	return card
}

// detailCard draws the selected secret as a card inside a w×h content area:
// title with its category badge, a metadata block, a bordered value box and
// the notes. Every line is at most w columns and the card at most h lines:
// the pane wraps what is too wide, which would grow it past the list's height.
// When h is short the notes go first, then the metadata rows, never the value.
// The second result locates the value box for mouse hit-testing.
func (m model) detailCard(w, h int) (string, boxRect) {
	sel, ok := m.list.SelectedItem().(item)
	if !ok {
		if len(m.list.Items()) > 0 { // secrets exist, the filter hides them all
			msg := "No secret matches. Press esc to clear the filter."
			if m.list.FilterState() == list.Filtering {
				msg = "No secret matches yet."
			}
			return lipgloss.PlaceVertical(h, lipgloss.Center, subtleStyle.Width(w).Align(lipgloss.Center).Render(msg)), boxRect{}
		}
		empty := subtleStyle.Width(w).Align(lipgloss.Center).Render(fmt.Sprintf("No secrets yet — press %s to add one.", m.keys.first("new")))
		return lipgloss.PlaceVertical(h, lipgloss.Center, empty), boxRect{}
	}
	meta := sel.meta
	now := m.nowOr()

	header := textStyle.Bold(true).Render(truncate(meta.Title, w))
	if meta.Category != "" {
		const gap = 2
		// The badge takes at most a third of the card, plus its 2 columns of padding.
		badge := categoryBadge(truncate(meta.Category, max(1, w/3)))
		header = textStyle.Bold(true).Render(truncate(meta.Title, max(1, w-lipgloss.Width(badge)-gap))) +
			strings.Repeat(" ", gap) + badge
	}

	const labelW = 10 // labelStyle's width
	valueW := max(1, w-labelW)
	row := func(label, content string, drop int) detailRow {
		return detailRow{lipgloss.JoinHorizontal(lipgloss.Top, labelStyle.Render(label), ansi.Truncate(content, valueW, g.ellipsis)), drop}
	}
	var rows []detailRow
	if meta.Username != "" {
		content := textStyle.Render(meta.Username)
		if hint := "  " + subtleStyle.Render(m.keys.first("copy_username")+" to copy"); lipgloss.Width(content+hint) <= valueW {
			content += hint
		}
		rows = append(rows, row("Username", content, 0))
	}
	rows = append(rows, row("Created", textStyle.Render(meta.Created), 2))
	if meta.Updated != "" {
		rows = append(rows, row("Updated", textStyle.Render(meta.Updated), 3))
	}
	if label, level := expiryInfo(meta, now, m.cfg.ExpiryWarnDays); level != expiryNone {
		style := subtleStyle
		switch level {
		case expirySoon:
			style = lipgloss.NewStyle().Foreground(warning).Bold(true)
		case expiryExpired:
			style = lipgloss.NewStyle().Foreground(danger).Bold(true)
		}
		date := textStyle.Render(meta.Expires)
		content := date + "  " + style.Render(g.clock+" "+label)
		if lipgloss.Width(content) > valueW { // keep the date and the glyph; colour and "!" carry the urgency
			mark := g.clock
			if level == expiryExpired {
				mark += "!"
			}
			content = date + " " + style.Render(mark)
		}
		rows = append(rows, row("Expires", content, 0))
	}
	if len(meta.Tags) > 0 {
		rows = append(rows, row("Tags", textStyle.Render("#"+strings.Join(meta.Tags, " #")), 1))
	}
	if n := m.versions[meta.Title]; n > 0 {
		content := textStyle.Render(fmt.Sprintf("%d previous", n))
		if hint := "  " + subtleStyle.Render(m.keys.first("history")+" to browse"); lipgloss.Width(content+hint) <= valueW {
			content += hint
		}
		rows = append(rows, row("History", content, 4))
	}

	// What the value box shows besides a masked row decides how much else fits.
	icon, hint, borderColor := g.lock, m.keys.first("reveal")+" to reveal", subtle
	minValue := 1 // lines the box needs, at least
	var message *string
	messageStyle := subtleStyle
	revealing := false
	switch {
	case m.revealed(meta.Title):
		if m.revealErr != nil {
			msg := fmt.Sprintf("✗ %v", m.revealErr)
			message, messageStyle, minValue = &msg, lipgloss.NewStyle().Foreground(danger), 2
			break
		}
		left := int(m.revealUntil.Sub(now).Round(time.Second) / time.Second)
		icon, hint, borderColor = g.unlock, fmt.Sprintf("%s to hide %s %ds", m.keys.first("reveal"), g.sep, max(0, left)), accent
		revealing, minValue = true, 2
	}

	// header, blank, rows, blank, label, the box's two borders and its lines, then the notes.
	budget := max(0, h-(6+minValue))
	for len(rows) > budget {
		worst := 0
		for i, r := range rows {
			if r.drop > rows[worst].drop {
				worst = i
			}
		}
		rows = append(rows[:worst:worst], rows[worst+1:]...)
	}
	var tail []string
	if room := budget - len(rows) - 2; meta.Notes != "" && room >= 1 { // blank line and "Notes" label take 2
		wrapped := strings.Split(textStyle.Width(w).Render(meta.Notes), "\n")
		if limit := min(3, room); len(wrapped) > limit {
			more := strings.TrimSpace(ansi.Strip(wrapped[limit-1])) + g.ellipsis // truncate measures the ellipsis: it is 3 columns in ASCII mode
			wrapped = append(wrapped[:limit-1:limit-1], textStyle.Render(truncate(more, w)))
		}
		tail = append([]string{"", subtleStyle.Bold(true).Render("Notes")}, wrapped...)
	}
	valueRows := max(minValue, h-(6+len(rows)+len(tail)))

	value := subtleStyle.Render(maskedValue)
	switch {
	case message != nil:
		value = revealBlockStyled(*message, messageStyle, w-4, valueRows)
	case revealing:
		value = revealBlock(m.revealValue, w-4, valueRows)
	}
	box := lipgloss.NewStyle().
		Border(g.border).
		BorderForeground(borderColor).
		Padding(0, 1).
		Width(max(1, w-2)).
		Render(value)

	label := subtleStyle.Bold(true).Render(icon + " Value")
	if hint != "" && lipgloss.Width(label)+2+lipgloss.Width(hint) <= w {
		label += "  " + subtleStyle.Render(hint)
	}

	parts := []string{header, ""}
	for _, r := range rows {
		parts = append(parts, r.text)
	}
	parts = append(parts, "", label)
	boxTop := lipgloss.Height(lipgloss.JoinVertical(lipgloss.Left, parts...))
	parts = append(parts, box)
	parts = append(parts, tail...)

	out := strings.Split(lipgloss.JoinVertical(lipgloss.Left, parts...), "\n")
	if len(out) > h {
		out = out[:h]
	}
	return strings.Join(out, "\n"), boxRect{top: boxTop, height: max(0, min(lipgloss.Height(box), h-boxTop))}
}

// renderToast is the bordered pill showing the latest status message.
func (m model) renderToast() string {
	color := success
	if m.statusErr {
		color = danger
	}
	_, rightW := m.paneWidths()
	msg := truncate(m.statusMsg, max(8, rightW-8)) // stays inside the detail pane
	if m.paneOuter() < minPaneOuter {
		// The pane is as short as the terminal allows and its card fills it:
		// a one-line pill (reversed, so it shows without colour too) sits over
		// the pane's blank bottom row instead of covering the value box.
		return lipgloss.NewStyle().Reverse(true).Foreground(color).Bold(true).Padding(0, 1).Render(msg)
	}
	return lipgloss.NewStyle().
		Border(g.border).
		BorderForeground(color).
		Foreground(color).
		Bold(true).
		Padding(0, 1).
		Render(msg)
}

// overlayToast draws box over the right edge of lines, starting at row top,
// two columns in from the terminal edge so the pane border stays visible.
func overlayToast(lines []string, top int, box string, width int) []string {
	const margin = 3
	boxLines := strings.Split(box, "\n")
	bw := lipgloss.Width(boxLines[0])
	top = max(2, top-len(boxLines)+1)
	for k, bl := range boxLines {
		row := top + k
		if row >= len(lines) {
			break
		}
		keep := max(0, width-bw-margin)
		head := ansi.Truncate(lines[row], keep, "")
		head += strings.Repeat(" ", max(0, keep-lipgloss.Width(head)))
		lines[row] = head + bl + ansi.TruncateLeft(lines[row], width-margin+1, "")
	}
	return lines
}

// renderCountdowns shows draining bars for the pending clipboard clear and
// the auto-hide of a revealed value; empty when neither is active.
func (m model) renderCountdowns() string {
	now := m.nowOr()
	var parts []string
	if !m.clipUntil.IsZero() {
		parts = append(parts, countdown("Copied "+g.sep+" clears in", m.clipUntil.Sub(now), m.cfg.ClipboardTTL, success))
	}
	if m.revealTitle != "" && now.Before(m.revealUntil) {
		parts = append(parts, countdown("Value hides in", m.revealUntil.Sub(now), m.cfg.RevealTTL, accent))
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(strings.Join(parts, "   "))
}

func countdown(label string, remaining, total time.Duration, color lipgloss.AdaptiveColor) string {
	const barW = 10
	secs := int((remaining + time.Second - 1) / time.Second)
	filled := min(barW, max(0, int((remaining*barW+total-1)/total)))
	bar := lipgloss.NewStyle().Foreground(color).Render(strings.Repeat(g.barFull, filled)) +
		subtleStyle.Render(strings.Repeat(g.barEmpty, barW-filled))
	return subtleStyle.Render(fmt.Sprintf("%s %ds ", label, max(0, secs))) + bar
}

// placeModal centres a dialog with the contextual help line beneath it.
func (m model) placeModal(dialog string) string {
	body := lipgloss.JoinVertical(lipgloss.Center, dialog, "", m.renderHelp())
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, body)
}

// renderAuth is the master-password screen: unlock, or first-run setup (which
// also migrates an older plain-text store).
func (m model) renderAuth() string {
	inner := m.modalWidth() - 8
	// Each input is drawn as a [ box ] with a hint inside, so it reads as a
	// text field and not as a button.
	field := func(i int, label string, in textinput.Model) string {
		l := lipgloss.NewStyle().Width(formLabelW)
		box := lipgloss.NewStyle().Width(in.Width + 1).Render(in.View())
		if m.pwField == i {
			br := lipgloss.NewStyle().Foreground(accent).Bold(true)
			return br.Render(g.marker) + " " + l.Bold(true).Foreground(accent).Render(label) + br.Render("[") + box + br.Render("]")
		}
		return "  " + l.Foreground(subtle).Render(label) + subtleStyle.Render("[") + box + subtleStyle.Render("]")
	}

	var b strings.Builder
	if m.mode == modeSetup {
		b.WriteString(titleStyle.Render("Create a master password") + "\n\n")
		b.WriteString(subtleStyle.Render(fmt.Sprintf("At least %d characters. It cannot be recovered.", store.MinPasswordLen)) + "\n\n")
		b.WriteString(field(0, "Password", m.pwInput) + "\n")
		b.WriteString(field(1, "Repeat", m.pwConfirm))
	} else {
		b.WriteString(lipgloss.NewStyle().Foreground(warning).Bold(true).Render(g.lock+" Locked") + "\n\n")
		b.WriteString(subtleStyle.Render("Enter your master password.") + "\n\n")
		b.WriteString(field(0, "Password", m.pwInput))
	}
	b.WriteString("\n\n")
	switch {
	case m.unlocking:
		b.WriteString(m.spinner.View() + " " + subtleStyle.Render("Working"+g.ellipsis))
	case m.unlockErr != "":
		b.WriteString(lipgloss.NewStyle().Foreground(danger).Bold(true).Render(m.unlockErr))
	}
	return m.placeModal(modalStyle.Width(m.modalWidth()).Render(lipgloss.NewStyle().MaxWidth(inner).Render(b.String())))
}

// formLabelW is the width of the form's label column.
const formLabelW = 10

func (m model) renderForm() string {
	inner := m.modalWidth() - 8
	labels := [numFields]string{"Name", "Category", "Username", "Secret", "Expires", "Notes", "Tags"}

	title := "New secret"
	if m.editing != "" {
		title = "Edit secret"
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render(title))
	b.WriteString("\n")
	for i, in := range m.inputs {
		if i > 0 || m.height >= formBaseHeight { // at the 60×18 floor the title is followed directly by the first field
			b.WriteString("\n")
		}
		label := lipgloss.NewStyle().Width(formLabelW)
		if i == m.focusIndex {
			b.WriteString(lipgloss.NewStyle().Foreground(accent).Render(g.marker) + " ")
			b.WriteString(label.Bold(true).Foreground(accent).Render(labels[i]))
		} else {
			b.WriteString("  ")
			b.WriteString(label.Foreground(subtle).Render(labels[i]))
		}
		if i == fieldSecret {
			rows := m.secretLines()
			b.WriteString(rows[0])
			indent := strings.Repeat(" ", 2+formLabelW)
			for _, r := range rows[1:] {
				b.WriteString("\n" + indent + r)
			}
			continue
		}
		b.WriteString(in.View())
	}
	b.WriteString("\n\n")
	b.WriteString(subtleStyle.Render(keyStyle.Render("ctrl+g") + " generate " + g.sep + " " + keyStyle.Render("ctrl+r") + " show/hide"))
	b.WriteString("\n")
	b.WriteString(subtleStyle.Render(fmt.Sprintf("%s %d chars %s %s %s", keyStyle.Render("ctrl+l"), gen.Lengths[m.genLen], g.sep, keyStyle.Render("ctrl+t"), gen.Charsets[m.genSet].Name)))
	b.WriteString("\n") // status sits right under the hints: the Tags row took the spare line at 60×18
	b.WriteString(m.renderStatus(inner))

	return modalStyle.Width(m.modalWidth()).Render(lipgloss.NewStyle().MaxWidth(inner).Render(b.String()))
}

func (m model) renderConfirmDelete() string {
	inner := m.modalWidth() - 8
	body := lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.NewStyle().Bold(true).Foreground(danger).Render("Delete secret"),
		"",
		textStyle.Width(inner).Render(`Delete "`+truncate(m.deleting, max(1, inner-len(`Delete ""?`)))+`"?`),
		"",
		subtleStyle.Width(inner).Render(deleteNote(m.versions[m.deleting])),
	)
	return modalStyle.BorderForeground(danger).Width(m.modalWidth()).Render(body)
}

// mergeNote explains the merge offer; it is shown under the copies' names.
const mergeNote = "Merging keeps every secret. Where both sides changed one, the newer change wins and the other value goes to its history. The copies are deleted afterwards."

// renderConfirmMerge offers to merge the conflict copies a sync tool left
// next to the vault. Up to three names are listed, fewer when the window is
// too short for them.
func (m model) renderConfirmMerge() string {
	inner := m.modalWidth() - 8
	n := len(m.mergeCopies)
	what := "copies"
	if n == 1 {
		what = "copy"
	}
	intro := textStyle.Width(inner).Render(fmt.Sprintf("A sync tool left %d conflicting %s of the vault:", n, what))
	note := subtleStyle.Width(inner).Render(mergeNote)
	// Frame (border and padding: 4), title and two blank lines, and below the
	// dialog placeModal's blank line and the key help (2).
	room := m.height - 4 - 3 - 2 - lipgloss.Height(intro) - lipgloss.Height(note)
	shown := max(1, min(n, 3, room))
	if shown < n {
		shown = max(1, min(shown, room-1)) // leave a row for "+N more"
	}
	lines := []string{lipgloss.NewStyle().Bold(true).Foreground(accent).Render("Sync conflict"), "", intro}
	for _, c := range m.mergeCopies[:shown] {
		lines = append(lines, textStyle.Render(truncate(filepath.Base(c), inner)))
	}
	if shown < n {
		lines = append(lines, subtleStyle.Render(fmt.Sprintf("+%d more", n-shown)))
	}
	lines = append(lines, "", note)
	return modalStyle.Width(m.modalWidth()).Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}

// helpGroup is one titled block of the help overlay.
type helpGroup struct {
	title string
	rows  [][2]string
}

// helpColumns is the full key reference, laid out in columns by
// renderHelpOverlay. Browse rows that bind an action show the effective keys.
func (m model) helpColumns() [][]helpGroup {
	k := m.keys
	cols := [][]helpGroup{
		{
			{"Browse", [][2]string{
				{"↑/↓ j/k", "move"},
				{"g/G", "first / last"},
				{"pgup/pgdn", "page"},
				{"/", "filter (esc clears)"},
				{"", "tag: cat: user:"},
				{"1-9 / 0", "category filter"},
				{k.label("tag"), "cycle tag filter"},
				{k.label("filters"), "pick category / tag"},
				{k.label("sort"), "cycle sort"},
				{k.label("compact"), "compact rows"},
				{k.label("copy") + " / " + k.first("copy_username"), "copy / copy username"},
				{k.label("clear_clipboard"), "clear clipboard"},
				{k.label("reveal") + " / " + k.first("view"), "reveal / view all"},
				{k.label("history"), "previous values"},
				{k.first("new") + " / " + k.first("edit") + " / " + k.first("delete"), "new / edit / delete"},
				{k.label("reload"), "reload"},
				{k.label("lock"), "lock now"},
				{k.label("help"), "this help"},
				{k.label("quit"), "quit"},
			}},
		},
		{
			{"Form", [][2]string{
				{"tab/↓", "next field"},
				{"shift+tab/↑", "previous field"},
				{"enter", "next / save (new line in Secret)"},
				{"ctrl+s", "save"},
				{"ctrl+r", "show / hide the secret"},
				{"→", "accept category"},
				{"ctrl+g", "generate secret"},
				{"ctrl+l", "secret length"},
				{"ctrl+t", "secret charset"},
				{"esc", "cancel"},
			}},
			{"Mouse", [][2]string{
				{"click", "select secret"},
				{"double-click", "copy secret"},
				{"click value", "reveal / hide"},
				{"wheel", "scroll list"},
			}},
		},
	}
	if len(m.cfg.Profiles) > 0 { // only worth a row (the help must still fit) when there is something to switch to
		rows := &cols[0][0].rows
		*rows = slices.Insert(*rows, 8, [2]string{k.label("profile"), "switch vault profile"})
	}
	return cols
}

// helpChrome is the rows around the help overlay's text: its border and
// padding (4), plus the blank line and key hints placed beneath it (2).
const helpChrome = 6

// helpLayout is the overlay's outer width and how many text rows fit above
// the chrome at the current terminal height.
func (m model) helpLayout() (width, view int) {
	return min(70, m.width-4), max(1, m.height-helpChrome)
}

// helpLines is the overlay's full text, one entry per row: the title, the key
// reference (two columns when there is room) and the build version.
func (m model) helpLines() []string {
	keyCol := lipgloss.NewStyle().Width(12)
	render := func(groups []helpGroup) string {
		var b strings.Builder
		for gi, grp := range groups {
			if gi > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(subtleStyle.Bold(true).Render(grp.title))
			for _, r := range grp.rows {
				b.WriteString("\n")
				b.WriteString(keyStyle.Inherit(keyCol).Render(truncate(r[0], 12)) + subtleStyle.Render(r[1]))
			}
		}
		return b.String()
	}

	width, _ := m.helpLayout()
	hc := m.helpColumns()
	cols := []string{render(hc[0]), render(hc[1])}
	var body string
	if width >= 70 { // two columns when there is room
		body = lipgloss.JoinHorizontal(lipgloss.Top, cols[0], "    ", cols[1])
	} else {
		body = cols[0] + "\n\n" + cols[1]
	}
	content := titleStyle.Render("Keyboard & mouse") + "\n\n" + body + "\n\n" +
		subtleStyle.Render("pandora "+version.Get().Version)
	return strings.Split(lipgloss.NewStyle().MaxWidth(width-8).Render(content), "\n")
}

// helpScrollable reports whether the overlay is taller than the terminal
// allows, in which case it scrolls and spends its last row on a position hint.
func (m model) helpScrollable() bool {
	_, view := m.helpLayout()
	return len(m.helpLines()) > view
}

// clampHelpScroll keeps the first shown help row within the text. When the
// text does not fit in view rows, the last of them is the position hint.
func clampHelpScroll(scroll, total, view int) int {
	if total <= view {
		return 0
	}
	return max(0, min(scroll, total-(view-1)))
}

func (m model) renderHelpOverlay() string {
	width, view := m.helpLayout()
	lines := m.helpLines()
	if total := len(lines); total > view {
		rows := view - 1
		off := clampHelpScroll(m.helpScroll, total, view)
		shown := make([]string, 0, view)
		shown = append(shown, lines[off:off+rows]...)
		lines = append(shown, subtleStyle.Render(fmt.Sprintf("%d-%d/%d  ↑/↓ scroll", off+1, off+rows, total)))
	}
	return modalStyle.Width(width).Render(strings.Join(lines, "\n"))
}

// renderStatus is the form's inline status line, cut to width columns.
func (m model) renderStatus(width int) string {
	if m.statusMsg == "" {
		return ""
	}
	color := success
	if m.statusErr {
		color = danger
	}
	return lipgloss.NewStyle().Foreground(color).Bold(true).Render(truncate(m.statusMsg, width))
}

func (m model) renderHelp() string {
	var keys [][2]string
	switch m.mode {
	case modeForm:
		keys = [][2]string{{"tab", "next"}, {"shift+tab", "prev"}, {"enter", "save"}, {"esc", "cancel"}}
		if m.focusIndex == fieldSecret {
			keys = [][2]string{{"enter", "new line"}, {"tab", "next"}, {"ctrl+s", "save"}, {"esc", "cancel"}}
		}
	case modeConfirmDelete:
		keys = [][2]string{{"y", "delete"}, {"any other key", "cancel"}}
	case modeHistory:
		keys = [][2]string{{"↑/↓", "choose"}, {"r", "reveal"}, {"enter", "restore"}, {"esc", "close"}}
	case modeView:
		keys = [][2]string{{"↑/↓ pgup/pgdn", "scroll"}, {"c", "copy"}, {"esc", "close"}}
	case modePicker:
		keys = [][2]string{{"↑/↓", "choose"}, {"enter", "apply"}, {"esc", "close"}}
	case modeProfiles:
		keys = [][2]string{{"↑/↓", "choose"}, {"enter", "switch"}, {"esc", "close"}}
	case modeMerge:
		keys = [][2]string{{"y", "merge"}, {"any other key", "not now"}}
	case modeHelp:
		keys = [][2]string{{"any key", "close"}}
		if m.helpScrollable() {
			keys = [][2]string{{"↑/↓ pgup/pgdn", "scroll"}, {"esc", "close"}}
		}
	case modeUnlock:
		keys = [][2]string{{"enter", "unlock"}, {"ctrl+r", revealLabel(m.pwShow)}, {"ctrl+c", "quit"}}
	case modeSetup:
		keys = [][2]string{{"tab", "next field"}, {"enter", "next"}, {"ctrl+r", revealLabel(m.pwShow)}, {"ctrl+c", "quit"}}
		if m.pwField == 1 {
			keys[1][1] = "create"
		}
	default:
		if len(m.list.Items()) == 0 {
			keys = [][2]string{{m.keys.first("new"), "new"}, {m.keys.first("help"), "help"}, {m.keys.first("quit"), "quit"}}
			if m.loadErr != "" {
				keys = [][2]string{{m.keys.first("reload"), "retry"}, {m.keys.first("new"), "new"}, {m.keys.first("quit"), "quit"}}
			}
			break
		}
		keys = [][2]string{
			{"↑/↓", "move"}, {"/", "filter"}, {m.keys.label("copy"), "copy"}, {m.keys.label("reveal"), "reveal"},
			{m.keys.label("new"), "new"}, {m.keys.label("edit"), "edit"}, {m.keys.label("delete"), "delete"},
			{m.keys.label("sort"), "sort"}, {m.keys.label("help"), "help"}, {m.keys.label("quit"), "quit"},
		}
		if !m.clipUntil.IsZero() {
			keys = append([][2]string{{m.keys.label("clear_clipboard"), "clear clipboard"}}, keys...)
		}
		switch m.list.FilterState() {
		case list.Filtering: // every other key is text for the filter
			keys = [][2]string{{"enter", "apply"}, {"esc", "cancel"}}
		case list.FilterApplied:
			for i, k := range keys {
				if k[1] == "filter" {
					keys[i] = [2]string{"esc", "clear filter"} // in place of "/ filter"
				}
			}
		}
	}

	// On narrow terminals drop the least essential hints until the line fits.
	line := renderKeys(keys)
	for _, drop := range []string{"sort", "move", "filter", "reveal", "clear clipboard", "new", "edit"} {
		if lipgloss.Width(line) <= m.width {
			break
		}
		for i, k := range keys {
			if k[1] == drop {
				keys = append(keys[:i:i], keys[i+1:]...)
				break
			}
		}
		line = renderKeys(keys)
	}
	if m.profile != "" { // right-aligned, only when it fits
		tag := subtleStyle.Render("profile ") + keyStyle.Render(m.profile)
		if room := m.width - lipgloss.Width(line) - lipgloss.Width(tag); room >= 2 {
			line += strings.Repeat(" ", room) + tag
		}
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(line)
}

func renderKeys(keys [][2]string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = keyStyle.Render(k[0]) + " " + subtleStyle.Render(k[1])
	}
	return strings.Join(parts, subtleStyle.Render(" "+g.sep+" "))
}

// revealLabel is the footer text of the show/hide-password key.
func revealLabel(shown bool) string {
	if shown {
		return "hide"
	}
	return "show"
}
