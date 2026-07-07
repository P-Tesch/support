package components

import (
	"fmt"
	"io"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

type singleItem struct {
	name  string
	label string
}

func (i singleItem) FilterValue() string { return "" }

func (i singleItem) displayText() string {
	if i.label != "" {
		return i.label
	}
	return i.name
}

type singleItemDelegate struct {
	styles *styles
}

func (d singleItemDelegate) Height() int                             { return 1 }
func (d singleItemDelegate) Spacing() int                            { return 0 }
func (d singleItemDelegate) Update(_ tea.Msg, _ *list.Model) tea.Cmd { return nil }
func (d singleItemDelegate) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
	i, ok := listItem.(singleItem)
	if !ok {
		return
	}

	str := i.displayText()

	fn := d.styles.item.Render
	if index == m.Index() {
		fn = func(s ...string) string {
			return d.styles.selectedItem.Render("> " + s[0])
		}
	}

	fmt.Fprint(w, fn(str))
}

type SingleModel struct {
	list     list.Model
	Choice   string
	styles   styles
	quitting bool
}

func InitialSingleModel(options []string, title string) SingleModel {
	items := []list.Item{}

	for _, entry := range options {
		items = append(items, singleItem{name: entry})
	}

	l := newSelectList(items, singleItemDelegate{}, title)

	m := SingleModel{list: l}
	m.updateStyles(true)
	return m
}

type SingleOption struct {
	Value string
	Label string
}

func InitialSingleModelWithLabels(options []SingleOption, title string) SingleModel {
	items := []list.Item{}

	for _, entry := range options {
		items = append(items, singleItem{name: entry.Value, label: entry.Label})
	}

	l := newSelectList(items, singleItemDelegate{}, title)

	m := SingleModel{list: l}
	m.updateStyles(true)
	return m
}

func (m *SingleModel) updateStyles(isDark bool) {
	m.styles = newStyles(isDark)
	m.list.SetDelegate(singleItemDelegate{styles: &m.styles})
}

func (m SingleModel) Init() tea.Cmd {
	return nil
}

func (m SingleModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.list.SetWidth(msg.Width)
		return m, nil

	case tea.KeyPressMsg:
		switch keypress := msg.String(); keypress {
		case "q", "ctrl+c":
			m.quitting = true
			return m, tea.Quit

		case "enter":
			if i, ok := m.list.SelectedItem().(singleItem); ok {
				m.Choice = i.name
			}
			return m, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m SingleModel) View() tea.View {
	return tea.NewView("\n" + m.list.View())
}
