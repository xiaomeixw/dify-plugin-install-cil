package main

import (
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// AppState stores the current state of the application
type AppState int

const (
	StateUploading AppState = iota
	StateGettingNodes
	StateShowingNodes
	StateInstalling
	StateSummary
	StateFinished
	StateError
)

// PluginInstallModel is the main model for the BubbleTea UI
type PluginInstallModel struct {
	// Application state
	State     AppState
	Error     error
	Config    *Config
	Width     int
	Height    int
	Ready     bool
	StartTime time.Time
	EndTime   time.Time

	// Upload data
	PluginID string

	// Cluster data
	Nodes          []NodeInfo
	CurrentNodeIdx int
	Results        map[string]InstallResult

	// 进度相关
	InstallStartTime time.Time
	ProgressPercent  float64
	LastTickTime     time.Time

	// UI components
	Spinner  spinner.Model
	Progress progress.Model
}

// Styling definitions
var (
	// Base styles
	appStyle = lipgloss.NewStyle().
			Padding(1, 2)

	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#E88388")).
			Border(lipgloss.NormalBorder(), false, false, true, false).
			BorderForeground(lipgloss.Color("#F1C40F")).
			PaddingBottom(1).
			Width(80)

	stageStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#AD85FF")).
			Width(80)

	successStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#91D87F"))

	errorStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#F1716C"))

	pendingStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#F1C40F"))

	normalStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#EEEEEE"))

	infoStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#64B5F6"))

	// Table styles
	tableHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#FAFAFA")).
				Background(lipgloss.Color("#1976D2")).
				Padding(0, 1)

	tableCellStyle = lipgloss.NewStyle().
			Padding(0, 1)

	tableSuccessStyle = tableCellStyle.Copy().
				Foreground(lipgloss.Color("#91D87F"))

	tableErrorStyle = tableCellStyle.Copy().
			Foreground(lipgloss.Color("#F1716C"))

	tablePendingStyle = tableCellStyle.Copy().
				Foreground(lipgloss.Color("#F1C40F"))
)

// BubbleTea messages
type uploadSuccessMsg struct{ pluginID string }
type uploadErrorMsg struct{ err error }
type getNodesSuccessMsg struct{ nodes []NodeInfo }
type getNodesErrorMsg struct{ err error }
type installStartMsg struct{ nodeIdx int }
type installResultMsg struct {
	nodeID   string
	success  bool
	message  string
	pluginID string
}
type installErrorMsg struct{ err error }
type installCompleteMsg struct{}
type tickMsg time.Time

// Helper functions to create messages
func uploadFinished(pluginID string, err error) tea.Msg {
	if err != nil {
		return uploadErrorMsg{err}
	}
	return uploadSuccessMsg{pluginID}
}

func nodesRetrieved(nodes []NodeInfo, err error) tea.Msg {
	if err != nil {
		return getNodesErrorMsg{err}
	}
	return getNodesSuccessMsg{nodes}
}

func installFinished(nodeID string, success bool, message, pluginID string) tea.Msg {
	return installResultMsg{
		nodeID:   nodeID,
		success:  success,
		message:  message,
		pluginID: pluginID,
	}
}

func tick() tea.Cmd {
	return tea.Tick(time.Millisecond*100, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}
