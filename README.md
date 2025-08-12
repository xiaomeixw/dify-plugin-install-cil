# Plugin CLI Tool

这个命令行工具允许您上传和安装Dify插件到Dify Plugin Daemon服务器，支持单节点安装和集群安装。

## 快速开始

```bash
# 编译插件工具
echo "正在编译插件模块"
go build -o plugin cmd/plugin/*.go 

# 安装插件到集群中的所有节点
echo "正在上传插件"
./plugin -path /path/to/your/plugin.difypkg -api http://localhost:5002 -tenant your-tenant-id -all

./plugin -path /Users/xiong/Dev/Go/resource/migege-json_repair_0.0.1-darwin-arm64-offline.difypkg -api http://localhost:5002 -tenant 7abcc44e-05f4-46ce-bc28-9527679b103c -all
```

## 用法

```bash
plugin -path <path_to_plugin_file> [-tenant <tenant_id>] [-verify] [-api <api_base_url>] [-debug] [-no-install] [-timeout <seconds>] [-all]
```

### 参数

- `-path`: 插件包文件的路径（必需）
- `-tenant`: 租户ID（默认: "default"）
- `-verify`: 启用插件签名验证（默认: false）
- `-api`: API基础URL（默认: "http://localhost:5002"）
- `-debug`: 启用调试模式，显示详细的请求/响应日志（默认: false）
- `-no-install`: 只上传插件，不安装（默认: false）
- `-timeout`: 安装超时时间，单位秒（默认: 300）
- `-all`: 在集群中的所有节点上安装插件（默认: false，仅安装在单个节点）

### 环境变量

工具也会从环境变量中读取设置，这些可以在当前目录的`.env`文件中提供：

- `SERVER_KEY`: 用于与服务器认证的API密钥（必需）
- `API_BASE_URL`: Dify Plugin Daemon API的基础URL（也可以通过`-api`标志设置）
- `REDIS_ADDR`: Redis服务器地址（用于集群模式，默认: "localhost:6379"）
- `REDIS_USERNAME`: Redis用户名（可选）
- `REDIS_PASSWORD`: Redis密码（可选）
- `REDIS_DB`: Redis数据库索引（可选）
- `REDIS_USE_TLS`: 是否使用TLS连接Redis（默认: false）

## 工作流程

该工具执行以下步骤：

1. 上传插件包到服务器
2. 使用返回的unique_identifier安装插件（除非指定了`-no-install`）
3. 如果指定了`-all`参数，则会:
   - 连接到Redis获取集群节点信息
   - 在所有活动节点上安装插件
   - 显示集群安装进度和结果
4. 否则，仅在单个节点上安装
5. 显示安装结果汇总

## 示例

基本用法（单节点安装）：

```bash
./plugin -path ./my-plugin.dify.pkg
```

集群安装（所有节点）：

```bash
./plugin -path ./my-plugin.dify.pkg -all
```

指定不同的租户：

```bash
./plugin -path ./my-plugin.dify.pkg -tenant tenant123
```

启用插件签名验证：

```bash
./plugin -path ./my-plugin.dify.pkg -verify
```

使用不同的API端点：

```bash
./plugin -path ./my-plugin.dify.pkg -api https://plugins.example.com
```

只上传插件，不安装：

```bash
./plugin -path ./my-plugin.dify.pkg -no-install
```

启用调试模式查看详细信息：

```bash
./plugin -path ./my-plugin.dify.pkg -debug
```

设置更长的超时时间（对大型插件可能需要）：

```bash
./plugin -path ./my-plugin.dify.pkg -timeout 600
```

完整示例（集群安装并指定租户）：

```bash
./plugin -path ./my-plugin.dify.pkg -api http://localhost:5002 -tenant 7abcc44e-05f4-46ce-bc28-9527679b103c -all
```

## 编译

从项目根目录：

```bash
go build -o plugin cmd/plugin/*.go
```

或者安装：

```bash
go install ./cmd/plugin
``` 