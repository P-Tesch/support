package components

import (
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

type item struct {
	name    string
	checked bool
}

func (i item) FilterValue() string { return "" }

func (i item) displayText() string { return i.name }

type itemDelegate struct {
	styles *styles
}

func (d itemDelegate) Height() int                             { return 1 }
func (d itemDelegate) Spacing() int                            { return 0 }
func (d itemDelegate) Update(_ tea.Msg, _ *list.Model) tea.Cmd { return nil }
func (d itemDelegate) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
	i, ok := listItem.(item)
	if !ok {
		return
	}

	checkbox := "☐"
	if i.checked {
		checkbox = "☑"
	}

	str := fmt.Sprintf("%s %s", checkbox, i.name)

	fn := d.styles.item.Render
	if index == m.Index() {
		fn = func(s ...string) string {
			return d.styles.selectedItem.Render("> " + strings.Join(s, " "))
		}
	}

	fmt.Fprint(w, fn(str))
}

type Model struct {
	list     list.Model
	Choices  []string
	styles   styles
	quitting bool
}

func InitialModel(options []string, title string) Model {
	items := []list.Item{}

	for _, entry := range options {
		items = append(items, item{name: entry})
	}

	l := newSelectList(items, itemDelegate{}, title)

	m := Model{list: l}
	m.updateStyles(true)
	return m
}

func (m *Model) updateStyles(isDark bool) {
	m.styles = newStyles(isDark)
	m.list.SetDelegate(itemDelegate{styles: &m.styles})
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.list.SetWidth(msg.Width)
		return m, nil

	case tea.KeyPressMsg:
		switch keypress := msg.String(); keypress {
		case "q", "ctrl+c":
			m.quitting = true
			return m, tea.Quit

		case "space", " ":
			idx := m.list.Index()
			i, ok := m.list.SelectedItem().(item)
			if ok {
				i.checked = !i.checked
				m.list.SetItem(idx, i)
			}
			return m, nil

		case "enter":
			var Choices []string
			for _, listItem := range m.list.Items() {
				if i, ok := listItem.(item); ok && i.checked {
					Choices = append(Choices, i.name)
				}
			}
			if len(Choices) == 0 {
				if i, ok := m.list.SelectedItem().(item); ok {
					Choices = append(Choices, i.name)
				}
			}
			m.Choices = Choices
			return m, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m Model) View() tea.View {
	return tea.NewView("\n" + m.list.View())
}
