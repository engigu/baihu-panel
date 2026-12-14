# 更新日志 (v1.8.0)

### 2026.12.14 - 应用声明式任务通知与条件推送、应用安装页解耦重构、语言安装时间排序及安全稳定性修复

🎉 **新增功能与架构调整**
* **应用声明式任务通知与条件推送 (#244)**：
  - 支持在应用清单 `app.yaml` 中声明 `notifications.slots`（通知槽位）与 `notifications.rules`（条件通知规则），支持 `send_when` 正则匹配、自定义模板及日志变量提取；
  - 应用安装、更新与卸载时按 `source='app'` 隔离托管通知绑定，不影响用户手工配置的通知规则；
  - Web 端安装/编辑弹窗与详情抽屉支持可视化配置与调整通知槽位映射。
* **应用商店与面板解耦（专注 Apply 安装）**：
  - 移除面板内置应用商店页面、`/apps/store` 接口、遥测上报及 MCP 商店检索工具，将原商店页重构为轻量的「应用安装 (Apply)」页面；
  - 支持远程 URL、本地路径与直接粘贴 YAML 三种输入，支持 `?apply_url=` 参数预填及移动端小屏自适应布局；
  - 历史通过应用商店安装的应用（`marketplace:<id>`）更新检测与漂移闸门自动转为直连拉取对应 `app.yaml`，保持更新与回滚兼容。
* **语言安装列表时间排序 (#243)**：
  - 语言依赖管理列表支持按安装时间排序显示，便于查看近期安装的运行时版本。

🔒 **安全与 Bug 修复**
* **退出登录吊销旧 JWT (#241)**：用户主动退出登录时将当前 JWT 加入吊销列表，防止旧令牌继续访问接口。
* **修复删除仓库任务误删父目录 (#250)**：删除仓库同步任务并勾选「同时物理删除仓库文件夹」时，统一复用 `getRepoPhysicalPath` 精确解析并删除目标子目录，保护同级仓库及共享目录。
* **修复环境变量空值前导 `&` 与跨类型重名冲突 (#239)**：环境变量合并拼接时过滤空字符串，消除空机密/空变量导致的 `&<value>` 问题；在创建与更新接口拦截跨 `normal` / `secret` 类型的重名冲突。
* **依赖升级 (#246 ~ #249)**：升级 Hugo、glob、minimatch 等依赖版本。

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

  直接运行附件中的安装程序 `BaihuPanel-Setup-v1.8.0-windows-amd64.exe` 完成安装，程序将自动完成桌面快捷方式创建、开机自启配置与 `127.0.0.1 baihu.local` 域名绑定。安装完成后通过桌面图标或任务栏右下角托盘图标即可直接打开 `http://baihu.local:38052`。

* **方式二：二进制单文件运行（免安装/便携版）**

  解压下载好的 `.zip` 压缩包（如 `baihu-windows-amd64.zip`），进入解压目录并在 PowerShell 中运行：

  ```powershell
  .\baihu.exe server
  ```

---

**访问面板：**
* 启动后访问：`http://baihu.local:38052` 或 `http://localhost:38052` (或单文件默认端口 `http://localhost:8052`)
* **默认账号**：用户名 `admin`，密码见面板首次启动时的控制台日志。
