# 更新日志 (v1.8.2)

### 2026.12.27 - 节点穿越代理权限加固与 SSO 测试接口权限收窄

🔒 **安全修复**
* **加固节点穿越代理认证与 CSRF 校验**：
  - 在 `TravelProxyMiddleware` 代理转发或查询子节点前，强制校验主面板管理员登录会话（`JWT` 签名、库表 `user.ID` / `TokenVersion`、`admin` 角色）及非安全请求的 `Origin`/`Referer` 来源；未登录、会话失效或非管理员携带 `active_interconnect_node_id` 时清除 Cookie 并拒绝转发；
  - 补充配置判空保护并校验直连节点协议仅允许 `http` / `https`。
* **收窄 OIDC / OAuth 2.0 连通性测试接口权限**：
  - 将 `POST /api/v1/auth/oidc/test` 与 `POST /api/v1/auth/oauth2/test` 移入 `adminOnly` 管理员路由组（受 `AuthRequired`、`AdminRequired` 与 `DemoGuard` 保护）；
  - 为 `NewSSOHTTPClient` 与 `TestConnection` 补全 URL 协议、云元数据/链路本地地址及重定向拦截校验。
* **致谢**：感谢安全研究员 Liam Giannini (`@Liam-G`, webcracy.ch) 对上述安全问题的发现与负责任披露。

---

> 💡 **提示**：出于安全及环境隔离考虑，推荐使用 Docker/Compose 部署方式。[镜像地址](https://github.com/engigu/baihu-panel/pkgs/container/baihu)

### 🐳 方式一：Docker 部署 (推荐)
[部署文档](https://github.com/engigu/baihu-panel?tab=readme-ov-file#%E5%BF%AB%E9%80%9F%E9%83%A8%E7%BD%B2)

---

### 🚀 方式二：单文件/安装包部署 (Linux / Windows)
从当前 Release 的附件中下载对应架构和平台的部署压缩包（Linux 为 `.tar.gz`，Windows 为安装包 `.exe` 或 `.zip`）。

#### 🐧 Linux 平台

**1. 安装前置依赖 `mise`**

单文件直接运行依赖宿主机系统环境，请务必先安装 [mise](https://mise.jdx.dev/getting-started.html) 供任务调度及环境管理使用：

```bash
curl https://mise.run | sh
export PATH="~/.local/share/mise/bin:~/.local/share/mise/shims:$PATH"
```

**2. 运行面板**

```bash
tar -xzvf baihu-linux-amd64.tar.gz
chmod +x baihu-linux-amd64
./baihu-linux-amd64 server
```

#### 🪟 Windows 平台

**1. 安装前置依赖**

* **安装 `mise`**（用于统一依赖和运行时环境管理）：

  在 PowerShell 中运行以下命令使用 `winget` 安装：
  ```powershell
  winget install jdx.mise
  ```

* **安装 `pwsh`**（PowerShell 7.6+，用于执行后台任务）：

  白虎面板在 Windows 下运行任务和工具链强依赖 PowerShell 7+。请参考 [微软官方 PowerShell 安装文档](https://learn.microsoft.com/zh-cn/powershell/scripting/install/install-powershell-on-windows?view=powershell-7.6) 安装，或通过 `winget` 快捷安装：
  ```powershell
  winget install Microsoft.PowerShell
  ```

**2. 运行面板**

* **方式一：使用 GUI 安装包安装（推荐）**

  直接运行附件中的安装程序 `BaihuPanel-Setup-v1.8.2-windows-amd64.exe` 完成安装，程序将自动完成桌面快捷方式创建、开机自启配置与 `127.0.0.1 baihu.local` 域名绑定。安装完成后通过桌面图标或任务栏右下角托盘图标即可直接打开 `http://baihu.local:38052`。

* **方式二：二进制单文件运行（免安装/便携版）**

  解压下载好的 `.zip` 压缩包（如 `baihu-windows-amd64.zip`），进入解压目录并在 PowerShell 中运行：

  ```powershell
  .\baihu.exe server
  ```

---

**访问面板：**
* 启动后访问：`http://baihu.local:38052` 或 `http://localhost:38052` (或单文件默认端口 `http://localhost:8052`)
* **默认账号**：用户名 `admin`，密码见面板首次启动时的控制台日志。
