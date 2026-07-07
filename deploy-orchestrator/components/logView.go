package components

import (
	"fmt"
	"hash/fnv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type LogEntry struct {
	Task  string
	Text  string
	Debug bool
	Error bool
}

type logEntryMsg struct {
	entry LogEntry
	ok    bool
}

type taskLog struct {
	info  string
	debug string
	error string
}

type LogModel struct {
	entries    <-chan LogEntry
	order      []string
	logs       map[string]*taskLog
	styles     map[string]lipgloss.Style
	maxTaskLen int
}

func NewLogModel(entries <-chan LogEntry) LogModel {
	return LogModel{
		entries: entries,
		logs:    make(map[string]*taskLog),
		styles:  make(map[string]lipgloss.Style),
	}
}

func waitForLogEntry(entries <-chan LogEntry) tea.Cmd {
	return func() tea.Msg {
		entry, ok := <-entries
		return logEntryMsg{entry: entry, ok: ok}
	}
}

func (m LogModel) Init() tea.Cmd {
	return waitForLogEntry(m.entries)
}

func (m LogModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case logEntryMsg:
		if !msg.ok {
			return m, tea.Quit
		}

		m.applyEntry(msg.entry)
		return m, waitForLogEntry(m.entries)
	}

	return m, nil
}

func (m *LogModel) applyEntry(entry LogEntry) {
	log, ok := m.logs[entry.Task]
	if !ok {
		log = &taskLog{}
		m.logs[entry.Task] = log
		m.order = append(m.order, entry.Task)
		m.styles[entry.Task] = styleForTask(entry.Task)
		if len(entry.Task) > m.maxTaskLen {
			m.maxTaskLen = len(entry.Task)
		}
	}

	if entry.Error {
		log.error = entry.Text
	} else if entry.Debug {
		log.debug = entry.Text
	} else {
		log.info = entry.Text
	}
}

func (m LogModel) View() tea.View {
	var b strings.Builder

	for _, task := range m.order {
		log := m.logs[task]
		label := m.styles[task].Render(fmt.Sprintf("[%-*s]", m.maxTaskLen, task))

		fmt.Fprintf(&b, "%s %s\n", label, log.info)
		if log.debug != "" {
			fmt.Fprintf(&b, "%s %s\n", label, log.debug)
		}
		if log.error != "" {
			fmt.Fprintf(&b, "%s %s\n", label, errorStyle.Render(log.error))
		}
	}

	return tea.NewView(b.String())
}

var errorStyle = lipgloss.NewStyle().
	Background(lipgloss.Color("196")).
	Foreground(lipgloss.Color("15"))

func styleForTask(task string) lipgloss.Style {
	h := fnv.New32a()
	h.Write([]byte(task))
	hash := h.Sum32()

	color := 16 + (hash % 216)

	return lipgloss.NewStyle().
		Foreground(lipgloss.Color(fmt.Sprintf("%d", color)))
}
