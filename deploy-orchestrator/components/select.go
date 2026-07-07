package components

import (
	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
)

type styles struct {
	item         lipgloss.Style
	selectedItem lipgloss.Style
	quitText     lipgloss.Style
}

func newStyles(darkBG bool) styles {
	var s styles
	s.item = lipgloss.NewStyle().PaddingLeft(4)
	s.selectedItem = lipgloss.NewStyle().PaddingLeft(2).Foreground(lipgloss.Color("170"))
	s.quitText = lipgloss.NewStyle().Margin(1, 0, 2, 4)
	return s
}

type displayTexter interface {
	displayText() string
}

func newSelectList(items []list.Item, delegate list.ItemDelegate, title string) list.Model {
	const defaultWidth = 20
	listHeight := min(len(items)*4, 14)

	width := defaultWidth
	for _, it := range items {
		if dt, ok := it.(displayTexter); ok {
			if w := len(dt.displayText()) + 4; w > width {
				width = w
			}
		}
	}

	l := list.New(items, delegate, width, listHeight)
	l.Title = title
	l.Styles.Title = lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("86"))
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)

	return l
}
