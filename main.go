package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/langgenius/dify-plugin-daemon/internal/types/models"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"

	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/langgenius/dify-plugin-daemon/internal/types/app"
	"github.com/langgenius/dify-plugin-daemon/internal/utils/log"
)

const (
	defaultTenantID = "default"
)

type Config struct {
	app.Config
	APIBaseURL      string `envconfig:"API_BASE_URL"`
	PluginPath      string
	TenantID        string
	VerifySignature bool
	DebugMode       bool
	NoInstall       bool // 只上传，不安装
	Timeout         int  // 安装超时时间(秒)
	InstallAllNodes bool // 是否在所有集群节点上安装
}

func main() {
	var config Config

	// load env
	godotenv.Load()

	// Process environment variables
	err := envconfig.Process("", &config)
	if err != nil {
		log.Error("Error processing environment variables: %v", err)
		os.Exit(1)
	}

	// Define command-line flags
	flag.StringVar(&config.PluginPath, "path", "", "Path to the plugin package file")
	flag.StringVar(&config.TenantID, "tenant", defaultTenantID, "Tenant ID (default: default)")
	flag.BoolVar(&config.VerifySignature, "verify", false, "Verify plugin signature")
	flag.StringVar(&config.APIBaseURL, "api", "http://localhost:5002", "API base URL")
	flag.BoolVar(&config.DebugMode, "debug", false, "Enable debug mode for detailed request/response logging")
	flag.BoolVar(&config.NoInstall, "no-install", false, "Only upload the plugin, don't install it")
	flag.IntVar(&config.Timeout, "timeout", 300, "Installation timeout in seconds (default 300)")
	flag.BoolVar(&config.InstallAllNodes, "all", false, "Install plugin on all cluster nodes")

	// Parse command-line flags
	flag.Parse()

	// Check if plugin path is provided
	if config.PluginPath == "" {
		log.Error("Error: Plugin path is required")
		fmt.Println("Usage: plugin -path <path_to_plugin_file> [-tenant <tenant_id>] [-verify] [-api <api_base_url>] [-debug] [-no-install] [-timeout <seconds>] [-all]")
		os.Exit(1)
	}

	// Check if server key is provided
	if config.ServerKey == "" {
		fmt.Println("Error: SERVER_KEY environment variable is required")
		fmt.Println("Please set it in the environment or in a .env file")
		os.Exit(1)
	}

	// 使用BubbleTea UI启动应用
	if err := RunPluginInstallTea(&config); err != nil {
		fmt.Printf("Application error: %v\n", err)
		os.Exit(1)
	}
}

// 上传插件包
func uploadPlugin(config *Config) (string, error) {
	// Open the plugin file
	file, err := os.Open(config.PluginPath)
	if err != nil {
		return "", fmt.Errorf("failed to open plugin file: %w", err)
	}
	defer file.Close()

	// Create a new multipart buffer
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Create form file field
	part, err := writer.CreateFormFile("dify_pkg", filepath.Base(config.PluginPath))
	if err != nil {
		return "", fmt.Errorf("failed to create form file: %w", err)
	}

	// Copy file content to the form field
	_, err = io.Copy(part, file)
	if err != nil {
		return "", fmt.Errorf("failed to copy file content: %w", err)
	}

	// Add verify_signature field if needed
	if config.VerifySignature {
		err = writer.WriteField("verify_signature", "true")
		if err != nil {
			return "", fmt.Errorf("failed to add verify_signature field: %w", err)
		}
	}

	// Close the multipart writer
	err = writer.Close()
	if err != nil {
		return "", fmt.Errorf("failed to close multipart writer: %w", err)
	}

	// Create HTTP request
	url := fmt.Sprintf("%s/plugin/%s/management/install/upload/package", config.APIBaseURL, config.TenantID)

	// Print the full URL for debugging
	if config.DebugMode {
		fmt.Printf("Attempting to upload plugin to URL: %s\n", url)
	}

	req, err := http.NewRequest("POST", url, body)
	if err != nil {
		return "", fmt.Errorf("failed to create HTTP request: %w", err)
	}

	// Set headers
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Api-Key", config.ServerKey) // 使用X-Api-Key头部而不是Authorization

	// Debug mode - dump request
	if config.DebugMode {
		fmt.Println("=== DEBUG: Request ===")
		requestDump, err := httputil.DumpRequestOut(req, false) // Don't dump body as it may be large
		if err != nil {
			fmt.Printf("Error dumping request: %v\n", err)
		} else {
			fmt.Println(string(requestDump))
			fmt.Println("Request body: [multipart form data not shown]")
		}
	}

	// Create a custom transport for debugging
	var transport http.RoundTripper
	if config.DebugMode {
		transport = &debugTransport{http.DefaultTransport}
	} else {
		transport = http.DefaultTransport
	}

	// Send the request
	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: transport,
	}

	if config.DebugMode {
		fmt.Println("Connecting to server...")
	}

	resp, err := client.Do(req)
	if err != nil {
		if config.DebugMode {
			fmt.Printf("\n=== DEBUG: Network Error Details ===\n%v\n\n", err)
		}
		if os.IsTimeout(err) || strings.Contains(err.Error(), "connection") {
			return "", fmt.Errorf("failed to connect to server at %s: %w\nPlease check if the server is running", config.APIBaseURL, err)
		}
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	// Read response body
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %w", err)
	}

	// Debug mode - dump response
	if config.DebugMode {
		fmt.Println("\n=== DEBUG: Response ===")
		fmt.Printf("Status: %s\n", resp.Status)
		for k, v := range resp.Header {
			fmt.Printf("%s: %s\n", k, v)
		}
		fmt.Printf("\nBody:\n%s\n", string(respBody))
	}

	// Check response status
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("server returned non-OK status: %d, body: %s", resp.StatusCode, string(respBody))
	}

	// Parse response JSON
	var result map[string]interface{}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("failed to parse response JSON: %w", err)
	}

	// Check if response contains an error
	if status, ok := result["status"].(string); ok && status != "success" {
		errorMsg := "unknown error"
		if msg, ok := result["message"].(string); ok {
			errorMsg = msg
		}
		return "", fmt.Errorf("server returned error: %s", errorMsg)
	}

	// Return the data portion of the result
	data, ok := result["data"].(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("missing data in upload response")
	}

	pluginID, ok := data["unique_identifier"].(string)
	if !ok {
		return "", fmt.Errorf("missing unique_identifier in upload response")
	}

	return pluginID, nil
}

// 基于上传结果调用install/identifiers接口安装插件
func installPluginWithIdentifier(config *Config, pluginID string) (string, error) {
	// 创建请求payload
	payload := map[string]interface{}{
		"plugin_unique_identifiers": []string{
			pluginID,
		},
		"source": "package",                    // 使用"package"作为source，而不是"cli"，因为有效值只能是'github', 'marketplace', 'package', 'remote'
		"metas":  []map[string]interface{}{{}}, // Empty metadata
	}

	// 将请求转换为JSON
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to serialize request: %w", err)
	}

	// 创建HTTP请求
	url := fmt.Sprintf("%s/plugin/%s/management/install/identifiers", config.APIBaseURL, config.TenantID)

	if config.DebugMode {
		fmt.Printf("\nInstalling plugin using URL: %s\n", url)
		fmt.Printf("Payload: %s\n", string(jsonData))
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to create HTTP request: %w", err)
	}

	// Set headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", config.ServerKey)

	// Send the request
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send installation request: %w", err)
	}
	defer resp.Body.Close()

	// Read response body
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read installation response: %w", err)
	}

	if config.DebugMode {
		fmt.Println("\n=== DEBUG: Installation Response ===")
		fmt.Printf("Status: %s\n", resp.Status)
		fmt.Printf("Body: %s\n", string(respBody))
	}

	// Check response status
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("server returned non-OK status for installation: %d, body: %s",
			resp.StatusCode, string(respBody))
	}

	// Parse response JSON
	var result map[string]interface{}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("failed to parse installation response: %w", err)
	}

	// 只要code不为0，直接返回
	if code, ok := result["code"].(float64); ok && code != 0 {
		errMsg := "unknown error"
		if msg, ok := result["message"].(string); ok {
			errMsg = msg
		}
		return "", fmt.Errorf("install failed: %s", errMsg)
	}

	// 兼容部分老接口有status字段
	if status, ok := result["status"].(string); ok && status != "success" {
		errorMsg := "unknown error"
		if msg, ok := result["message"].(string); ok {
			errorMsg = msg
		}
		return "", fmt.Errorf("server returned installation error: %s", errorMsg)
	}

	// Extract task ID if present
	dataRaw, ok := result["data"]
	if !ok || dataRaw == nil {
		errMsg := "missing data in installation response"
		if msg, ok := result["message"].(string); ok {
			errMsg = msg
		}
		return "", fmt.Errorf("install failed: %s", errMsg)
	}
	data, ok := dataRaw.(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("invalid data format in installation response")
	}

	if allInstalled, ok := data["all_installed"].(bool); ok && allInstalled {
		return "", nil // No task ID needed, already installed
	}

	taskID, ok := data["task_id"].(string)
	if !ok || taskID == "" {
		return "", fmt.Errorf("missing task ID in installation response")
	}

	return taskID, nil
}

// 用于调试的传输层
type debugTransport struct {
	rt http.RoundTripper
}

func (t *debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	fmt.Printf("\n=== DEBUG: Connecting to %s ===\n", req.URL.Host)

	start := time.Now()
	resp, err := t.rt.RoundTrip(req)
	duration := time.Since(start)

	if err != nil {
		fmt.Printf("=== DEBUG: Connection failed after %v ===\n", duration)
		fmt.Printf("Error: %v\n", err)
		return nil, err
	}

	fmt.Printf("=== DEBUG: Connection successful, took %v ===\n", duration)
	return resp, nil
}

// Create plugin for a tenant, create plugin if it has never been created before
// and install it to the tenant, return the plugin and the installation
// if the plugin has been created before, return the plugin which has been created before
func InstallPlugin(
	tenant_id string,
	plugin_unique_identifier plugin_entities.PluginUniqueIdentifier,
	install_type plugin_entities.PluginRuntimeType,
	declaration *plugin_entities.PluginDeclaration,
	source string,
	meta map[string]any,
) (
	*models.Plugin, *models.PluginInstallation, error,
) {

	var pluginToBeReturns *models.Plugin
	var installationToBeReturns *models.PluginInstallation

	return pluginToBeReturns, installationToBeReturns, nil
}
