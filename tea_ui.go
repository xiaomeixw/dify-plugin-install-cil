package main

import (
	"fmt"
	"math/rand"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/langgenius/dify-plugin-daemon/internal/utils/cache"
)

// 延时常量，为了展示效果而定义
const (
	DefaultDelay = 500 * time.Millisecond // 默认延时时间
)

// Initialize creates a new PluginInstallModel ready for use
func NewPluginInstallModel(config *Config) PluginInstallModel {
	// 使用新的随机数初始化方式
	rand.New(rand.NewSource(time.Now().UnixNano()))

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))

	p := progress.New(progress.WithDefaultGradient())

	now := time.Now()
	return PluginInstallModel{
		Config:           config,
		State:            StateUploading,
		Ready:            false,
		Spinner:          s,
		Progress:         p,
		StartTime:        now,
		CurrentNodeIdx:   -1,
		Results:          make(map[string]InstallResult),
		InstallStartTime: now,
		ProgressPercent:  0.0,
		LastTickTime:     now,
	}
}

// Init implements tea.Model
func (m PluginInstallModel) Init() tea.Cmd {
	return tea.Batch(
		m.Spinner.Tick,
		func() tea.Msg {
			// 添加初始化延迟
			time.Sleep(DefaultDelay)

			// Start plugin upload
			pluginID, err := uploadPlugin(m.Config)

			// 添加上传完成后延迟
			time.Sleep(DefaultDelay)

			return uploadFinished(pluginID, err)
		},
		tick(),
	)
}

// Update implements tea.Model
func (m PluginInstallModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" || msg.String() == "q" {
			return m, tea.Quit
		}

	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		m.Progress.Width = msg.Width - 20
		m.Ready = true
		return m, nil

	case tickMsg:
		m.LastTickTime = time.Time(msg)

		// 如果在安装阶段，更新进度条
		if m.State == StateInstalling {
			// 根据实际完成的节点数计算进度
			totalNodes := len(m.Nodes)
			if totalNodes > 0 {
				completedNodes := len(m.Results)

				// 计算已完成节点的进度
				completedProgress := float64(completedNodes) / float64(totalNodes)

				// 计算当前节点的部分进度
				currentNodeProgress := 0.0
				if m.CurrentNodeIdx >= 0 && m.CurrentNodeIdx < totalNodes {
					// 每个节点的安装分为三个阶段：准备(20%)、安装(60%)、完成(20%)
					// 使用已过时间来估算当前节点的部分完成度
					if m.CurrentNodeIdx >= completedNodes { // 只对当前处理的节点计算部分进度
						elapsedSinceNodeStart := time.Since(m.InstallStartTime)
						// 假设每个节点大约需要3秒完成
						nodeEstimatedTime := 3 * time.Second
						nodeProgress := float64(elapsedSinceNodeStart) / float64(nodeEstimatedTime)
						if nodeProgress > 1.0 {
							nodeProgress = 1.0
						}

						// 当前节点的进度贡献 = 节点进度 * 单个节点占比
						currentNodeProgress = nodeProgress * (1.0 / float64(totalNodes))
					}
				}

				// 总进度 = 已完成节点进度 + 当前节点部分进度
				totalProgress := completedProgress
				if m.CurrentNodeIdx < totalNodes { // 如果还有节点在处理
					totalProgress = completedProgress + currentNodeProgress
				}

				// 如果所有节点已完成，进度为100%
				if completedNodes >= totalNodes {
					totalProgress = 1.0
				}

				// 设置进度条
				m.ProgressPercent = totalProgress
				m.Progress.SetPercent(totalProgress)
			}
		}

		// 更新Spinner并强制刷新界面
		var cmd tea.Cmd
		m.Spinner, cmd = m.Spinner.Update(msg)
		return m, tea.Batch(tick(), cmd)

	case uploadSuccessMsg:
		m.PluginID = msg.pluginID

		// 添加成功提示延迟
		time.Sleep(DefaultDelay)

		if m.Config.NoInstall {
			m.State = StateFinished
			m.EndTime = time.Now()
			return m, nil
		} else {
			// 不管是否有-all参数，都进入获取节点阶段
			m.State = StateGettingNodes
			return m, func() tea.Msg {
				// 获取所有节点信息
				nodes, err := getClusterNodes(m.Config)

				// 获取节点后延迟
				time.Sleep(DefaultDelay)

				return nodesRetrieved(nodes, err)
			}
		}

	case uploadErrorMsg:
		m.State = StateError
		m.Error = msg.err
		return m, nil

	case getNodesSuccessMsg:
		m.Nodes = msg.nodes
		// 修改为先展示节点信息
		m.State = StateShowingNodes

		// 添加切换到显示节点信息阶段的延迟
		time.Sleep(DefaultDelay)

		if len(m.Nodes) == 0 {
			m.Error = fmt.Errorf("no nodes found in the cluster")
			m.State = StateError
			return m, nil
		}

		// 提前设置CurrentNodeIdx为0，避免跳过阶段3
		m.CurrentNodeIdx = 0

		// 延迟进入安装阶段，先让用户查看节点信息
		return m, func() tea.Msg {
			// 展示节点信息2秒后自动进入安装阶段
			time.Sleep(DefaultDelay * 2)
			m.State = StateInstalling
			return installStartMsg{nodeIdx: 0}
		}

	case getNodesErrorMsg:
		m.State = StateError
		m.Error = msg.err
		return m, nil

	case installStartMsg:
		// Start installation for the current node
		m.CurrentNodeIdx = msg.nodeIdx

		if m.CurrentNodeIdx >= len(m.Nodes) {
			m.State = StateSummary
			m.EndTime = time.Now()

			// 所有节点安装完成后，延迟显示汇总信息
			time.Sleep(DefaultDelay)

			return m, nil
		}

		// 确保当前状态为安装中
		m.State = StateInstalling

		// 更新当前节点的安装开始时间
		m.InstallStartTime = time.Now()

		node := m.Nodes[m.CurrentNodeIdx]

		// 每个新节点安装前延迟
		time.Sleep(DefaultDelay)

		// Skip inactive nodes
		if node.Status != "active" {
			m.Results[node.NodeID] = InstallResult{
				NodeID:    node.NodeID,
				Success:   false,
				Status:    "failed",
				Message:   "Node is not active",
				StartTime: time.Now(),
				EndTime:   time.Now(),
			}

			// 非活动节点处理后延迟
			time.Sleep(DefaultDelay)

			// Move to the next node
			return m, func() tea.Msg {
				return installStartMsg{nodeIdx: m.CurrentNodeIdx + 1}
			}
		}

		// 如果不是全集群安装，检查当前节点是否是API服务器所在节点
		if !m.Config.InstallAllNodes {
			// 提取API URL中的主机
			apiHost := extractIPFromURL(m.Config.APIBaseURL)
			isTargetNode := false

			// 检查是否为本地API地址
			isLocalAPI := apiHost == "localhost" || apiHost == "127.0.0.1"

			// 获取本地IP地址列表（用于匹配本地网络IP）
			localIPs := getLocalIPs()
			if m.Config.DebugMode {
				fmt.Printf("本地IP列表: %v\n", localIPs)
			}

			// 检查节点IP是否与API主机匹配
			for _, ip := range node.IPs {
				// 直接匹配IP
				if ip == apiHost {
					isTargetNode = true
					break
				}

				// 如果API是本地地址，检查节点是否有本地IP
				if isLocalAPI && (ip == "127.0.0.1" || ip == "localhost") {
					isTargetNode = true
					break
				}

				// 如果API是本地地址，检查节点IP是否在本地IP列表中
				if isLocalAPI {
					for _, localIP := range localIPs {
						if ip == localIP {
							isTargetNode = true
							break
						}
					}
					if isTargetNode {
						break
					}
				}
			}

			// 如果没找到匹配，但API是本地地址，默认安装第一个主节点
			if !isTargetNode && isLocalAPI && node.IsMaster {
				isTargetNode = true
			}

			// 调试输出
			if m.Config.DebugMode {
				fmt.Printf("节点 %s 检查: API=%s, IPs=%v, 是目标节点=%v\n",
					node.NodeID, apiHost, node.IPs, isTargetNode)
			}

			// 如果不是目标节点，跳过安装
			if !isTargetNode {
				m.Results[node.NodeID] = InstallResult{
					NodeID:    node.NodeID,
					Success:   false,
					Status:    "skipped",
					Message:   "非控制台参数指定API服务器节点，跳过安装",
					StartTime: time.Now(),
					EndTime:   time.Now(),
				}

				// 跳过的节点处理后延迟
				time.Sleep(DefaultDelay)

				// Move to the next node
				return m, func() tea.Msg {
					return installStartMsg{nodeIdx: m.CurrentNodeIdx + 1}
				}
			}
		}

		// Start installation on this node
		return m, func() tea.Msg {
			startTime := time.Now()

			// 添加节点安装前延迟
			time.Sleep(DefaultDelay)

			// Install plugin
			_, err := installPluginWithIdentifier(m.Config, m.PluginID)

			// 模拟安装时间
			time.Sleep(DefaultDelay)

			var result InstallResult
			if err != nil {
				result = InstallResult{
					NodeID:    node.NodeID,
					Success:   false,
					Status:    "failed",
					Message:   err.Error(),
					StartTime: startTime,
					EndTime:   time.Now(),
				}
			} else {
				result = InstallResult{
					NodeID:    node.NodeID,
					Success:   true,
					Status:    "success",
					PluginID:  m.PluginID,
					StartTime: startTime,
					EndTime:   time.Now(),
				}
			}

			return installResultMsg{
				nodeID:   node.NodeID,
				success:  result.Success,
				message:  result.Message,
				pluginID: result.PluginID,
			}
		}

	case installResultMsg:
		// Save the result
		status := "failed"
		if msg.success {
			status = "success"
		}

		// 确保状态正确，如果不是安装中状态，设置为安装中
		if m.State != StateInstalling {
			m.State = StateInstalling
		}

		// 添加节点安装完成后的延迟
		time.Sleep(DefaultDelay)

		m.Results[msg.nodeID] = InstallResult{
			NodeID:    msg.nodeID,
			Success:   msg.success,
			Status:    status,
			Message:   msg.message,
			PluginID:  msg.pluginID,
			StartTime: time.Now().Add(-1 * time.Second), // Approximate
			EndTime:   time.Now(),
		}

		// 更新进度百分比
		if len(m.Nodes) > 0 {
			// 完成的节点数占比
			completedNodes := len(m.Results)
			nodeProgress := float64(completedNodes) / float64(len(m.Nodes))

			// 确保下一个节点开始时至少显示当前节点进度
			if nodeProgress > m.ProgressPercent {
				m.ProgressPercent = nodeProgress
			}
		}

		// Move to the next node
		return m, func() tea.Msg {
			// 确保显示当前节点的结果
			time.Sleep(DefaultDelay)
			return installStartMsg{nodeIdx: m.CurrentNodeIdx + 1}
		}

	case installErrorMsg:
		m.State = StateError
		m.Error = msg.err
		return m, nil

	case installCompleteMsg:
		// 添加完成安装阶段的延迟
		time.Sleep(DefaultDelay)

		m.State = StateSummary
		m.EndTime = time.Now()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.Spinner, cmd = m.Spinner.Update(msg)
		return m, cmd

	case progress.FrameMsg:
		progressModel, cmd := m.Progress.Update(msg)
		m.Progress = progressModel.(progress.Model)
		return m, cmd
	}

	return m, nil
}

// View implements tea.Model
func (m PluginInstallModel) View() string {
	if !m.Ready {
		return "Initializing..."
	}

	var s strings.Builder

	// Title
	s.WriteString(titleStyle.Render("Dify 插件安装工具"))
	s.WriteString("\n\n")

	switch m.State {
	case StateUploading:
		s.WriteString(stageStyle.Render("阶段1: 上传插件"))
		s.WriteString("\n\n")
		s.WriteString(fmt.Sprintf("%s 正在上传插件...\n", m.Spinner.View()))
		s.WriteString(fmt.Sprintf("插件路径: %s\n", m.Config.PluginPath))
		s.WriteString(fmt.Sprintf("目标租户: %s\n", m.Config.TenantID))
		s.WriteString(fmt.Sprintf("API地址: %s\n", m.Config.APIBaseURL))

	case StateGettingNodes:
		s.WriteString(stageStyle.Render("阶段2: 获取集群节点信息"))
		s.WriteString("\n\n")
		s.WriteString(fmt.Sprintf("%s 正在获取集群节点信息...\n", m.Spinner.View()))

	case StateShowingNodes:
		s.WriteString(stageStyle.Render("阶段2: 集群节点信息"))
		s.WriteString("\n\n")

		if len(m.Nodes) == 0 {
			s.WriteString("未找到集群节点\n")
		} else {
			s.WriteString(fmt.Sprintf("已发现 %d 个集群节点:\n\n", len(m.Nodes)))

			// 创建节点表格
			table := []string{
				tableHeaderStyle.Render("Node ID") + " | " +
					tableHeaderStyle.Render("IP") + " | " +
					tableHeaderStyle.Render("状态") + " | " +
					tableHeaderStyle.Render("角色"),
			}

			// 分隔线
			divider := strings.Repeat("─", 80)
			table = append(table, divider)

			// 添加节点信息
			for _, node := range m.Nodes {
				// 节点状态
				var statusText string
				switch strings.ToLower(node.Status) {
				case "active":
					statusText = successStyle.Render("活跃")
				case "inactive":
					statusText = errorStyle.Render("离线")
				default:
					statusText = pendingStyle.Render(strings.ToUpper(node.Status))
				}

				// 节点角色
				roleText := "从节点"
				if node.IsMaster {
					roleText = successStyle.Render("主节点")
				}

				// IP地址
				ipStr := strings.Join(node.IPs, ", ")

				// 添加行
				row := fmt.Sprintf("%s | %s | %s | %s",
					tableCellStyle.Render(node.NodeID),
					tableCellStyle.Render(ipStr),
					statusText,
					tableCellStyle.Render(roleText))

				table = append(table, row)
			}

			s.WriteString(strings.Join(table, "\n"))
			s.WriteString("\n\n")
			s.WriteString("正在准备安装，请稍候...\n")
		}

	case StateInstalling:
		// Progress calculation
		total := len(m.Nodes)
		completed := len(m.Results)
		progress := 0.0
		if total > 0 {
			progress = m.ProgressPercent
		}
		m.Progress.SetPercent(progress)

		// Display
		s.WriteString(stageStyle.Render("阶段3: 安装插件"))
		s.WriteString("\n\n")

		// 计算进度信息
		progressPercent := int(progress * 100)

		// 计算已经过去的总时间
		totalElapsedTime := time.Since(m.StartTime).Round(time.Second)

		// 计算当前节点已用时间
		currentNodeElapsedTime := time.Since(m.InstallStartTime).Round(time.Second)

		s.WriteString(fmt.Sprintf("总节点数: %d  |  已完成: %d  |  进行中: %d  |  当前索引: %d\n",
			total, completed, total-completed, m.CurrentNodeIdx))
		s.WriteString(fmt.Sprintf("总用时: %s  |  当前节点用时: %s  |  进度: %d%%\n\n",
			totalElapsedTime, currentNodeElapsedTime, progressPercent))

		// Current node
		if m.CurrentNodeIdx >= 0 && m.CurrentNodeIdx < len(m.Nodes) {
			node := m.Nodes[m.CurrentNodeIdx]
			s.WriteString(fmt.Sprintf("%s 正在安装节点 [%d/%d]: %s (%s)\n",
				m.Spinner.View(), m.CurrentNodeIdx+1, total, node.NodeID, strings.Join(node.IPs, ", ")))
		}

		s.WriteString("\n")
		// 显示进度条和百分比，只显示一个百分比值

		// 自定义进度条样式 - 添加颜色
		width := m.Progress.Width
		fullSize := int(float64(width) * progress)
		emptySize := width - fullSize

		// 使用红色作为进度条填充色
		filledPart := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF4136")).Render(strings.Repeat("█", fullSize))
		emptyPart := lipgloss.NewStyle().Foreground(lipgloss.Color("#AAAAAA")).Render(strings.Repeat("░", emptySize))

		// 组合进度条
		customProgress := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#FF725C")).
			Padding(0, 1).
			Render(filledPart + emptyPart)

		// 渲染进度条和百分比
		s.WriteString(customProgress + fmt.Sprintf("  %d%%", progressPercent))
		s.WriteString("\n\n")

		// Results table
		s.WriteString(renderInstallTable(m.Nodes, m.Results))

	case StateSummary, StateFinished:
		s.WriteString(stageStyle.Render("阶段4: 安装汇总"))
		s.WriteString("\n\n")

		// Summary
		duration := m.EndTime.Sub(m.StartTime)
		s.WriteString(fmt.Sprintf("安装完成，总耗时: %s\n\n", duration.Round(time.Second)))

		if m.Config.NoInstall {
			s.WriteString(successStyle.Render("✓ 插件上传成功"))
			s.WriteString(fmt.Sprintf("\n插件ID: %s\n", m.PluginID))
		} else {
			// 统一使用集群安装汇总格式，无论是否有-all参数
			successCount := 0
			failedCount := 0
			skippedCount := 0

			for _, result := range m.Results {
				if result.Success {
					successCount++
				} else if result.Status == "skipped" {
					skippedCount++
				} else {
					failedCount++
				}
			}

			s.WriteString(fmt.Sprintf("总节点数: %d\n", len(m.Nodes)))
			s.WriteString(fmt.Sprintf("成功: %s\n", successStyle.Render(fmt.Sprintf("%d", successCount))))
			s.WriteString(fmt.Sprintf("失败: %s\n", errorStyle.Render(fmt.Sprintf("%d", failedCount))))
			if skippedCount > 0 {
				s.WriteString(fmt.Sprintf("跳过: %s\n", infoStyle.Render(fmt.Sprintf("%d", skippedCount))))
				if !m.Config.InstallAllNodes {
					apiHost := extractIPFromURL(m.Config.APIBaseURL)
					s.WriteString(infoStyle.Render(fmt.Sprintf("\n说明: 当前控制台配置参数，仅在指定API地址的服务器(%s)节点上安装插件\n", apiHost)))
				}
			}
			s.WriteString("\n")

			// 显示表格
			s.WriteString(renderInstallTable(m.Nodes, m.Results))

			// 显示失败节点详情
			if failedCount > 0 {
				s.WriteString("\n\n")
				s.WriteString(errorStyle.Render("失败节点详情:"))
				s.WriteString("\n\n")

				for _, node := range m.Nodes {
					result, exists := m.Results[node.NodeID]
					if exists && !result.Success && result.Status != "skipped" {
						s.WriteString(fmt.Sprintf("Node: %s\n", node.NodeID))
						s.WriteString(fmt.Sprintf("IP: %s\n", strings.Join(node.IPs, ", ")))
						s.WriteString(fmt.Sprintf("错误: %s\n", result.Message))
						s.WriteString(fmt.Sprintf("时间: %s\n\n", result.EndTime.Format("2006-01-02 15:04:05")))
					}
				}
			}
		}

		s.WriteString("\n\n")
		s.WriteString(normalStyle.Render("按 q 退出"))

	case StateError:
		s.WriteString(errorStyle.Render("错误"))
		s.WriteString("\n\n")
		if m.Error != nil {
			s.WriteString(errorStyle.Render(fmt.Sprintf("发生错误: %v", m.Error)))
		} else {
			s.WriteString(errorStyle.Render("发生未知错误"))
		}
		s.WriteString("\n\n")
		s.WriteString(normalStyle.Render("按 q 退出"))
	}

	return appStyle.Render(s.String())
}

// renderInstallTable 生成安装状态表格
func renderInstallTable(nodes []NodeInfo, results map[string]InstallResult) string {
	if len(nodes) == 0 {
		return ""
	}

	// 表头
	table := []string{
		tableHeaderStyle.Render("Node ID") + " | " +
			tableHeaderStyle.Render("IP") + " | " +
			tableHeaderStyle.Render("Status") + " | " +
			tableHeaderStyle.Render("Installation") + " | " +
			tableHeaderStyle.Render("Plugin ID") + " | " +
			tableHeaderStyle.Render("Message"),
	}

	// 分隔线
	divider := strings.Repeat("─", 80)
	table = append(table, divider)

	// 表格内容
	for _, node := range nodes {
		result, exists := results[node.NodeID]

		// 节点状态
		var statusText string
		switch strings.ToLower(node.Status) {
		case "active":
			statusText = successStyle.Render("ACTIVE")
		case "inactive":
			statusText = errorStyle.Render("INACTIVE")
		default:
			statusText = pendingStyle.Render(strings.ToUpper(node.Status))
		}

		// 安装状态
		var installStatus string
		if !exists {
			installStatus = pendingStyle.Render("PENDING")
		} else {
			switch strings.ToLower(result.Status) {
			case "success":
				installStatus = successStyle.Render("SUCCESS")
			case "failed":
				installStatus = errorStyle.Render("FAILED")
			case "installing":
				installStatus = pendingStyle.Render("INSTALLING")
			case "skipped":
				installStatus = infoStyle.Render("SKIPPED")
			default:
				installStatus = pendingStyle.Render(strings.ToUpper(result.Status))
			}
		}

		// IP地址
		ipStr := ""
		if len(node.IPs) > 0 {
			ipStr = node.IPs[0]
		}

		// 插件ID和消息
		pluginID := "-"
		message := "-"
		if exists {
			if result.PluginID != "" {
				pluginID = result.PluginID
			}
			if result.Message != "" {
				message = result.Message
			}
		}

		// 添加行
		row := fmt.Sprintf("%s | %s | %s | %s | %s | %s",
			tableCellStyle.Render(node.NodeID),
			tableCellStyle.Render(ipStr),
			statusText,
			installStatus,
			tableCellStyle.Render(pluginID),
			tableCellStyle.Render(message))

		table = append(table, row)
	}

	return strings.Join(table, "\n")
}

// RunPluginInstallTea 运行BubbleTea UI
func RunPluginInstallTea(config *Config) error {
	// 无论是否在集群模式下安装，都初始化Redis客户端
	// 初始化Redis客户端
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379" // 默认地址
	}
	redisUsername := os.Getenv("REDIS_USERNAME")
	redisPassword := os.Getenv("REDIS_PASSWORD")
	redisDB := 0
	if dbStr := os.Getenv("REDIS_DB"); dbStr != "" {
		if db, err := strconv.Atoi(dbStr); err == nil {
			redisDB = db
		}
	}
	redisUseTLS := os.Getenv("REDIS_USE_TLS") == "true"

	if err := cache.InitRedisClient(redisAddr, redisUsername, redisPassword, redisUseTLS, redisDB); err != nil {
		return fmt.Errorf("failed to initialize Redis client: %w", err)
	}
	defer cache.Close()

	p := tea.NewProgram(
		NewPluginInstallModel(config),
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)

	_, err := p.Run()
	return err
}

// extractIPFromURL 从URL中提取IP地址
func extractIPFromURL(url string) string {
	// 去除协议前缀
	url = strings.TrimPrefix(url, "http://")
	url = strings.TrimPrefix(url, "https://")

	// 提取主机部分
	host := url
	if i := strings.Index(url, "/"); i > 0 {
		host = url[:i]
	}

	// 去除端口部分
	if i := strings.Index(host, ":"); i > 0 {
		host = host[:i]
	}

	return host
}

// getLocalIPs 获取本地所有网络接口的IP地址
func getLocalIPs() []string {
	var ips []string

	// 获取所有网络接口
	interfaces, err := net.Interfaces()
	if err != nil {
		return ips
	}

	// 遍历网络接口
	for _, iface := range interfaces {
		// 跳过down的接口
		if iface.Flags&net.FlagUp == 0 {
			continue
		}

		// 跳过loopback接口
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		// 获取接口地址
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		// 遍历地址
		for _, addr := range addrs {
			var ip net.IP

			// 检查地址类型
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}

			// 跳过非IPv4地址
			if ip == nil || ip.To4() == nil {
				continue
			}

			ips = append(ips, ip.String())
		}
	}

	return ips
}
