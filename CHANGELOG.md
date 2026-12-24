# 更新日志 (v1.8.1)

### 2026.12.24 - 通知渠道 SSRF 与演示模式安全加固及前端依赖漏洞修复

🔒 **安全与依赖修复**
* **通知渠道 SSRF 防护与响应体脱敏**：
  - 在 `internal/sdk/message` 统一引入 `ValidateNotifyURL` 与 `NewSafeHTTPClient`，默认拦截非 `http`/`https` 协议、链路本地与云元数据地址（`169.254.0.0/16`、`fe80::/10`、`fd00:ec2::254`）、未指定地址、组播地址及恶意重定向，并支持通过 `BH_BLOCK_INTRANET_NOTIFY=true` 进一步拦截环回与私有内网网段；
  - 统一 `Gotify`、`Ntfy`、`PushMe`、`Bark`、`CustomWebhook`、`VoceChat` 的请求超时与 `64KB` 响应体读取上限，错误返回仅保留 HTTP 状态码与渠道业务错误码，不再回传远端响应体正文；
  - 为 `/notify/channels`、`/notify/channels/test`、`/notify/bindings`、`/notify/filters` 写操作及测试接口补全 `DemoGuard` 演示模式拦截。
* **前端与文档依赖安全升级**：
  - 升级 `web` 端 `vite` 至 `^7.3.8`、`docs` 端 `vite` 至 `^6.4.6`，修复 `CVE-2026-140097` 远程代码执行漏洞（Dependabot #131、#133）；
  - 升级 `dompurify` 与 `terser` 修复安全漏洞告警。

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

  直接运行附件中的安装程序 `BaihuPanel-Setup-v1.8.1-windows-amd64.exe` 完成安装，程序将自动完成桌面快捷方式创建、开机自启配置与 `127.0.0.1 baihu.local` 域名绑定。安装完成后通过桌面图标或任务栏右下角托盘图标即可直接打开 `http://baihu.local:38052`。

* **方式二：二进制单文件运行（免安装/便携版）**

  解压下载好的 `.zip` 压缩包（如 `baihu-windows-amd64.zip`），进入解压目录并在 PowerShell 中运行：

  ```powershell
  .\baihu.exe server
  ```

---

**访问面板：**
* 启动后访问：`http://baihu.local:38052` 或 `http://localhost:38052` (或单文件默认端口 `http://localhost:8052`)
* **默认账号**：用户名 `admin`，密码见面板首次启动时的控制台日志。
