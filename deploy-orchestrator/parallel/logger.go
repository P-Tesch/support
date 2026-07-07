package parallel

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/P-Tesch/deploy-orchestrator/components"
)

type LogMessage struct {
	Task  string
	Text  string
	Debug bool
}

type Logger struct {
	Messages     chan LogMessage
	DebugEnabled bool
	done         chan struct{}
}

func NewLogger(debugEnabled bool) *Logger {
	return &Logger{
		Messages:     make(chan LogMessage),
		DebugEnabled: debugEnabled,
		done:         make(chan struct{}),
	}
}

func (logger *Logger) Info(message LogMessage) {
	logger.Messages <- message
}

func (logger *Logger) Debug(message LogMessage) {
	message.Debug = true
	logger.Messages <- message
}

func (logger *Logger) Close() {
	close(logger.Messages)
	<-logger.done
}

func (logger *Logger) Run() {
	defer close(logger.done)

	entries := make(chan components.LogEntry)
	logs := make(map[string]*os.File)
	go func() {
		defer func() {
			for _, f := range logs {
				f.Close()
			}
			close(entries)
		}()

		for msg := range logger.Messages {
			if !msg.Debug || logger.DebugEnabled {
				entries <- components.LogEntry{Task: msg.Task, Text: msg.Text, Debug: msg.Debug}
			}

			if logs[msg.Task] == nil {
				filename := "./.deploy-logs/" + msg.Task + ".log"
				os.Remove(filename)
				f, err := os.OpenFile(filename, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
				if err != nil {
					panic(err)
				}
				logs[msg.Task] = f
			}
			_, err := logs[msg.Task].WriteString(msg.Text + "\n")
			if err != nil {
				panic(err)
			}
		}
	}()

	if _, err := tea.NewProgram(components.NewLogModel(entries)).Run(); err != nil {
		fmt.Println("logger error:", err)
	}
}
