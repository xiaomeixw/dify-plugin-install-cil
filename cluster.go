package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/langgenius/dify-plugin-daemon/internal/utils/cache"
)

// NodeInfo 表示集群中的一个节点
type NodeInfo struct {
	NodeID     string    `json:"node_id"`
	IPs        []string  `json:"ips"`
	Status     string    `json:"status"`
	IsMaster   bool      `json:"is_master"`
	LastPingAt time.Time `json:"last_ping_at"`
}

// InstallResult 表示插件安装结果
type InstallResult struct {
	Success   bool      `json:"success"`
	PluginID  string    `json:"plugin_id"`
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
	NodeID    string    `json:"node_id"`
}

// getClusterNodes 获取集群中的所有节点信息
func getClusterNodes(config *Config) ([]NodeInfo, error) {
	// 定义Redis键
	const clusterStatusKey = "plugin_daemon:cluster-nodes-status-hash-map"

	// 获取所有节点状态
	val, err := cache.GetAllMapFields(clusterStatusKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get cluster nodes: %w", err)
	}

	// 获取主节点ID
	masterNodeID, _ := getMasterNodeID()

	// 处理每个节点
	nodes := make([]NodeInfo, 0, len(val))
	for nodeID, nodeStatusJSON := range val {
		// 解析节点状态
		var nodeStatus struct {
			Addresses []struct {
				IP    string `json:"ip"`
				Port  int    `json:"port"`
				Votes []struct {
					NodeID  string `json:"node_id"`
					VotedAt int64  `json:"voted_at"`
					Failed  bool   `json:"failed"`
				} `json:"vote"`
			} `json:"ips"`
			LastPingAt int64 `json:"last_ping_at"`
		}

		if err := json.Unmarshal([]byte(nodeStatusJSON), &nodeStatus); err != nil {
			if config.DebugMode {
				fmt.Printf("Failed to parse node %s data: %v\n", nodeID, err)
			}
			continue
		}

		// 提取IPs
		ips := make([]string, 0, len(nodeStatus.Addresses))
		for _, addr := range nodeStatus.Addresses {
			ips = append(ips, addr.IP)
		}

		// 根据最后ping时间确定节点状态
		status := "active"
		lastPingTime := time.Unix(nodeStatus.LastPingAt, 0)
		if time.Since(lastPingTime) > 30*time.Second {
			status = "inactive"
		}

		// 创建节点信息
		nodeInfo := NodeInfo{
			NodeID:     nodeID,
			IPs:        ips,
			Status:     status,
			IsMaster:   nodeID == masterNodeID,
			LastPingAt: lastPingTime,
		}

		nodes = append(nodes, nodeInfo)
	}

	return nodes, nil
}

// getMasterNodeID 获取主节点ID
func getMasterNodeID() (string, error) {
	const preemptionLockKey = "plugin_daemon:preemption-lock"

	val, err := cache.GetString(preemptionLockKey)
	if err != nil {
		if err == cache.ErrNotFound {
			return "", nil
		}
		return "", err
	}

	// 处理特殊格式：去除 "x$" 前缀
	if len(val) > 2 && val[0] == 'x' && val[1] == '$' {
		val = val[2:]
	}

	return val, nil
}
