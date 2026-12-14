<script setup lang="ts">
import { ref, nextTick, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Checkbox } from '@/components/ui/checkbox'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  PackagePlus,
  Package,
  Play,
  Loader2,
  Terminal,
  CheckCircle2,
  AlertCircle,
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Maximize2,
  Minimize2,
  X,
  ArrowRight,
  Store,
  ExternalLink
} from 'lucide-vue-next'
import { api, type ApplyAppPayload } from '@/api'
import { toast } from 'vue-sonner'

const route = useRoute()
const router = useRouter()

const demoMode = ref(false)
const activeTab = ref<'url' | 'yaml'>('url')
const manifestUrl = ref('')
const manifestYaml = ref('')

// 可选参数与构建控制
const showOptions = ref(false)
const scenarioId = ref('')
const scheduleOverride = ref('')
const appTag = ref('')
const forceSetup = ref(false)
const skipSetup = ref(false)
const skipSync = ref(false)
const overwriteEnv = ref(false)
const overwriteTask = ref(true)

// 执行状态与日志
const deploying = ref(false)
const deployLog = ref('')
const deploySuccess = ref(false)
const deployError = ref('')
const isFullscreenLog = ref(false)

const logSectionRef = ref<HTMLDivElement | null>(null)
const logContainerRef = ref<HTMLPreElement | null>(null)
const fullscreenLogContainerRef = ref<HTMLPreElement | null>(null)

function handleKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape' && isFullscreenLog.value) {
    isFullscreenLog.value = false
  }
}

onMounted(async () => {
  window.addEventListener('keydown', handleKeyDown)

  const queryUrl = (route.query.apply_url || route.query.url) as string | undefined
  if (queryUrl && queryUrl.trim()) {
    activeTab.value = 'url'
    manifestUrl.value = queryUrl.trim()
  }

  try {
    const publicSite = await api.settings.getPublicSite()
    demoMode.value = publicSite.demo_mode || false
  } catch {
    // 忽略站点配置获取失败
  }
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeyDown)
})

function scrollToBottom() {
  nextTick(() => {
    if (isFullscreenLog.value && fullscreenLogContainerRef.value) {
      fullscreenLogContainerRef.value.scrollTop = fullscreenLogContainerRef.value.scrollHeight
    } else if (logContainerRef.value) {
      logContainerRef.value.scrollTop = logContainerRef.value.scrollHeight
    }
  })
}

function focusLogSection() {
  setTimeout(() => {
    logSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
  }, 100)
}

function resetForm() {
  manifestUrl.value = ''
  manifestYaml.value = ''
  scenarioId.value = ''
  scheduleOverride.value = ''
  appTag.value = ''
  deployLog.value = ''
  deploySuccess.value = false
  deployError.value = ''
}

async function handleApply() {
  if (demoMode.value) {
    toast.error('演示模式下禁止安装或部署应用')
    return
  }

  const payload: ApplyAppPayload = {
    scenario_id: scenarioId.value.trim() || undefined,
    schedule: scheduleOverride.value.trim() || undefined,
    tag: appTag.value.trim() || undefined,
    force_setup: forceSetup.value,
    skip_setup: skipSetup.value,
    skip_sync: skipSync.value,
    overwrite_env: overwriteEnv.value,
    overwrite_task: overwriteTask.value
  }

  if (activeTab.value === 'url') {
    if (!manifestUrl.value.trim()) {
      toast.error('请输入 YAML 文件路径或远程 URL')
      return
    }
    payload.path_or_url = manifestUrl.value.trim()
  } else {
    if (!manifestYaml.value.trim()) {
      toast.error('请粘贴 YAML 清单内容')
      return
    }
    payload.raw_yaml = manifestYaml.value.trim()
  }

  deploying.value = true
  deployLog.value = '>> 正在建立实时日志连接...\n'
  deployError.value = ''
  deploySuccess.value = false
  focusLogSection()

  try {
    const response = await fetch('/api/v1/apps/apply?stream=true', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'Accept': 'text/event-stream'
      },
      body: JSON.stringify(payload)
    })

    if (!response.ok) {
      const errText = await response.text()
      throw new Error(errText || `HTTP ${response.status}`)
    }

    const reader = response.body?.getReader()
    if (!reader) {
      throw new Error('浏览器不支持 ReadableStream')
    }

    const decoder = new TextDecoder()
    let buffer = ''

    while (true) {
      const { done, value } = await reader.read()
      if (done) break

      buffer += decoder.decode(value, { stream: true })
      const lines = buffer.split('\n')
      buffer = lines.pop() || ''

      let currentEvent = 'message'
      for (const line of lines) {
        const trimmed = line.trim()
        if (!trimmed) continue

        if (trimmed.startsWith('event:')) {
          currentEvent = trimmed.substring(6).trim()
        } else if (trimmed.startsWith('data:')) {
          const dataStr = line.substring(line.indexOf('data:') + 5).trim()
          if (currentEvent === 'done') {
            deploySuccess.value = true
            toast.success('应用安装成功')
          } else if (currentEvent === 'error') {
            try {
              const errObj = JSON.parse(dataStr)
              deployError.value = errObj.error || '部署失败'
            } catch {
              deployError.value = dataStr || '部署失败'
            }
            toast.error(deployError.value)
          } else {
            deployLog.value += dataStr + '\n'
            scrollToBottom()
          }
        }
      }
    }

    if (!deploySuccess.value && !deployError.value) {
      deploySuccess.value = true
      toast.success('应用安装成功')
    }
  } catch (err: any) {
    deployError.value = err.message || '部署失败'
    deployLog.value += `\n[ERROR] ${deployError.value}\n`
    toast.error(deployError.value)
  } finally {
    deploying.value = false
    scrollToBottom()
  }
}
</script>

<template>
  <div class="space-y-5 w-full max-w-4xl mx-auto flex-1 flex flex-col">
    <!-- 顶部标题栏 -->
    <div class="flex items-start sm:items-center justify-between gap-3">
      <div class="flex flex-col min-w-0">
        <h2 class="text-xl sm:text-2xl font-bold tracking-tight flex items-center gap-2">
          <PackagePlus class="w-5 h-5 sm:w-6 sm:h-6 text-primary shrink-0" />
          <span class="truncate">应用安装</span>
        </h2>
        <p class="text-muted-foreground text-xs mt-0.5 ml-0.5">
          通过远程 URL、本地路径或直接粘贴 YAML 清单执行 Apply 安装
        </p>
      </div>

      <Button
        variant="outline"
        size="sm"
        class="h-8 sm:h-9 px-2.5 sm:px-3 text-xs shrink-0 gap-1.5 font-medium"
        @click="router.push('/tasks?type=app')"
      >
        <Package class="h-3.5 w-3.5 text-emerald-500 shrink-0" />
        <span>已装应用</span>
      </Button>
    </div>

    <!-- 演示模式提示 -->
    <div v-if="demoMode" class="flex items-center gap-2 p-3 rounded-lg bg-destructive/10 text-destructive text-xs font-medium border border-destructive/20">
      <AlertTriangle class="w-4 h-4 shrink-0" />
      <span>当前系统开启演示模式，禁止安装或部署应用。</span>
    </div>

    <!-- 商店独立指引说明 -->
    <div class="rounded-xl border border-border/60 bg-muted/25 p-3.5 sm:px-4 sm:py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 text-xs">
      <div class="flex items-start gap-2.5 min-w-0">
        <Store class="w-4 h-4 text-primary shrink-0 mt-0.5" />
        <div class="space-y-0.5 min-w-0">
          <div class="font-medium text-foreground">面板不再集成应用商店</div>
          <p class="text-[11px] text-muted-foreground leading-relaxed">
            应用商店已迁移至独立站点，本页仅保留 Apply 安装能力。可在商店复制 <code class="font-mono text-foreground/80">app.yaml</code> 链接，或配置面板地址后一键跳转安装。
          </p>
        </div>
      </div>

      <a
        href="https://engigu.github.io/baihu-appstore/"
        target="_blank"
        rel="noreferrer"
        class="inline-flex items-center justify-center gap-1.5 h-8 px-3 rounded-lg border border-border bg-background hover:bg-muted text-xs font-medium shrink-0 transition-colors self-start sm:self-center"
      >
        <span>前往应用商店</span>
        <ExternalLink class="w-3.5 h-3.5 text-muted-foreground" />
      </a>
    </div>

    <!-- 主安装卡片 -->
    <div class="rounded-xl border border-border/70 bg-card p-3.5 sm:p-6 space-y-4 sm:space-y-5 shadow-xs">
      <Tabs v-model="activeTab" class="w-full">
        <TabsList class="grid grid-cols-2 w-full h-auto p-1">
          <TabsTrigger value="url" class="text-xs py-1.5 px-2 min-w-0 overflow-hidden" title="远程或本地路径 (URL / Path)">
            <span class="truncate sm:hidden">URL / 路径</span>
            <span class="truncate hidden sm:inline">远程或本地路径 (URL / Path)</span>
          </TabsTrigger>
          <TabsTrigger value="yaml" class="text-xs py-1.5 px-2 min-w-0 overflow-hidden" title="粘贴 YAML 清单 (Raw YAML)">
            <span class="truncate sm:hidden">粘贴 YAML</span>
            <span class="truncate hidden sm:inline">粘贴 YAML 清单 (Raw YAML)</span>
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <div v-if="activeTab === 'url'" class="space-y-2">
        <Label class="text-xs font-medium">Manifest 路径或 URL</Label>
        <Input
          v-model="manifestUrl"
          placeholder="https://raw.githubusercontent.com/.../app.yaml 或 ./apps/my-app/app.yaml"
          autocomplete="off"
          autocorrect="off"
          autocapitalize="off"
          spellcheck="false"
          data-lpignore="true"
          class="font-mono text-xs"
          @keydown.enter.prevent="handleApply"
        />
        <p class="text-[11px] text-muted-foreground">
          支持 GitHub Raw 直链、CDN 地址或服务端本地文件路径。
        </p>
      </div>

      <div v-else class="space-y-2">
        <Label class="text-xs font-medium">YAML 内容</Label>
        <textarea
          v-model="manifestYaml"
          rows="10"
          autocomplete="off"
          autocorrect="off"
          autocapitalize="off"
          spellcheck="false"
          data-lpignore="true"
          class="w-full font-mono text-xs p-3 rounded-lg border border-border bg-muted/10 focus:outline-none focus:ring-1 focus:ring-primary"
          placeholder="spec_version: v1&#10;id: my-app&#10;name: 我的应用..."
        ></textarea>
      </div>

      <!-- 可选参数与部署控制 -->
      <div class="border-t border-border/50 pt-3 space-y-3">
        <button
          type="button"
          class="text-xs font-medium text-muted-foreground hover:text-foreground flex items-center gap-1.5 transition-colors cursor-pointer"
          @click="showOptions = !showOptions"
        >
          <ChevronDown v-if="showOptions" class="w-3.5 h-3.5" />
          <ChevronRight v-else class="w-3.5 h-3.5" />
          <span>高级参数与构建选项（可选）</span>
        </button>

        <div v-if="showOptions" class="space-y-4 pt-1">
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div class="space-y-1.5">
              <Label class="text-xs font-medium">运行场景 (Scenario)</Label>
              <Input
                v-model="scenarioId"
                placeholder="留空使用默认场景"
                class="h-8 text-xs font-mono"
              />
            </div>
            <div class="space-y-1.5">
              <Label class="text-xs font-medium">调度规则覆盖 (Cron)</Label>
              <Input
                v-model="scheduleOverride"
                placeholder="留空继承清单配置"
                class="h-8 text-xs font-mono"
              />
            </div>
            <div class="space-y-1.5">
              <Label class="text-xs font-medium">分类 Tag</Label>
              <Input
                v-model="appTag"
                placeholder="留空使用默认 Tag"
                class="h-8 text-xs font-mono"
              />
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <label class="flex items-start gap-2 p-2.5 rounded-lg border border-border/60 hover:bg-muted/20 cursor-pointer select-none">
              <Checkbox
                v-model:checked="forceSetup"
                class="mt-0.5"
                @update:checked="(val) => { if (val) skipSetup = false }"
              />
              <div class="flex flex-col min-w-0">
                <span class="text-xs font-medium text-foreground">强制重新构建 (Force Setup)</span>
                <span class="text-[11px] text-muted-foreground">跳过探活，重新执行依赖安装与编译</span>
              </div>
            </label>

            <label class="flex items-start gap-2 p-2.5 rounded-lg border border-border/60 hover:bg-muted/20 cursor-pointer select-none">
              <Checkbox
                v-model:checked="skipSetup"
                class="mt-0.5"
                @update:checked="(val) => { if (val) forceSetup = false }"
              />
              <div class="flex flex-col min-w-0">
                <span class="text-xs font-medium text-foreground">跳过依赖安装 (Skip Setup)</span>
                <span class="text-[11px] text-muted-foreground">跳过 setup 阶段，仅同步变量与任务</span>
              </div>
            </label>

            <label class="flex items-start gap-2 p-2.5 rounded-lg border border-border/60 hover:bg-muted/20 cursor-pointer select-none">
              <Checkbox v-model:checked="skipSync" class="mt-0.5" />
              <div class="flex flex-col min-w-0">
                <span class="text-xs font-medium text-foreground">跳过代码源同步 (Skip Sync)</span>
                <span class="text-[11px] text-muted-foreground">使用本地已有代码，不重新拉取源码</span>
              </div>
            </label>

            <label class="flex items-start gap-2 p-2.5 rounded-lg border border-border/60 hover:bg-muted/20 cursor-pointer select-none">
              <Checkbox v-model:checked="overwriteEnv" class="mt-0.5" />
              <div class="flex flex-col min-w-0">
                <span class="text-xs font-medium text-foreground">覆盖已有环境变量</span>
                <span class="text-[11px] text-muted-foreground">默认关闭，保持已有环境变量原值</span>
              </div>
            </label>

            <label class="flex items-start gap-2 p-2.5 rounded-lg border border-border/60 hover:bg-muted/20 cursor-pointer select-none sm:col-span-2">
              <Checkbox v-model:checked="overwriteTask" class="mt-0.5" />
              <div class="flex flex-col min-w-0">
                <span class="text-xs font-medium text-foreground">覆盖和插入受控任务</span>
                <span class="text-[11px] text-muted-foreground">默认开启，自动同步更新 Manifest 中的受控任务</span>
              </div>
            </label>
          </div>
        </div>
      </div>

      <!-- 操作按钮栏 -->
      <div class="flex items-center justify-between gap-3 pt-2 border-t border-border/50">
        <Button
          v-if="deploySuccess"
          variant="outline"
          size="sm"
          class="text-xs gap-1.5"
          @click="router.push('/tasks?type=app')"
        >
          <span>前往调度实体查看</span>
          <ArrowRight class="w-3.5 h-3.5" />
        </Button>
        <div v-else />

        <div class="flex items-center gap-2">
          <Button
            v-if="deployLog && !deploying"
            variant="ghost"
            size="sm"
            class="text-xs"
            @click="resetForm"
          >
            重置
          </Button>
          <Button
            size="sm"
            :disabled="deploying || demoMode"
            class="gap-1.5"
            @click="handleApply"
          >
            <Loader2 v-if="deploying" class="w-3.5 h-3.5 animate-spin" />
            <Play v-else class="w-3.5 h-3.5" />
            <span>{{ deploying ? '正在安装...' : '开始安装 (Apply)' }}</span>
          </Button>
        </div>
      </div>
    </div>

    <!-- 实时日志输出区 -->
    <div ref="logSectionRef" v-if="deploying || deployLog" class="rounded-xl border border-border/70 bg-card p-4 sm:p-5 space-y-2.5 shadow-xs">
      <div class="flex items-center justify-between text-xs font-mono">
        <span class="flex items-center gap-1.5 font-bold text-foreground">
          <Terminal class="w-3.5 h-3.5" />
          执行输出日志 (Deployment Log)
        </span>

        <div class="flex items-center gap-3">
          <span v-if="deploying" class="text-primary flex items-center gap-1">
            <Loader2 class="w-3 h-3 animate-spin" />
            正在执行...
          </span>
          <span v-else-if="deploySuccess" class="text-emerald-500 font-semibold flex items-center gap-1">
            <CheckCircle2 class="w-3.5 h-3.5" />
            安装完成
          </span>
          <span v-else-if="deployError" class="text-destructive font-semibold flex items-center gap-1">
            <AlertCircle class="w-3.5 h-3.5" />
            执行失败
          </span>

          <button
            type="button"
            class="p-1 rounded hover:bg-muted text-muted-foreground hover:text-foreground transition-colors flex items-center gap-1 text-[11px] cursor-pointer"
            :title="isFullscreenLog ? '退出全屏日志' : '全屏展开日志'"
            @click="isFullscreenLog = !isFullscreenLog"
          >
            <Minimize2 v-if="isFullscreenLog" class="w-3.5 h-3.5" />
            <Maximize2 v-else class="w-3.5 h-3.5" />
            <span>{{ isFullscreenLog ? '还原' : '全屏' }}</span>
          </button>
        </div>
      </div>

      <div
        v-if="isFullscreenLog"
        class="fixed inset-4 z-50 flex flex-col bg-neutral-950/98 border border-neutral-700 rounded-xl shadow-2xl backdrop-blur-md overflow-hidden"
      >
        <div class="flex items-center justify-between px-4 py-2.5 bg-neutral-900/90 border-b border-neutral-800 text-xs font-mono text-neutral-300 select-none">
          <span class="flex items-center gap-2 font-bold">
            <Terminal class="w-4 h-4 text-primary" />
            执行输出日志 (Deployment Log - 全屏)
          </span>

          <div class="flex items-center gap-2">
            <Button
              variant="ghost"
              size="sm"
              class="h-7 px-2 text-xs text-neutral-300 hover:text-white hover:bg-neutral-800"
              @click="isFullscreenLog = false"
            >
              <Minimize2 class="w-3.5 h-3.5 mr-1" />
              退出全屏 (Esc)
            </Button>
            <Button
              variant="ghost"
              size="icon"
              class="h-7 w-7 text-neutral-400 hover:text-white hover:bg-neutral-800 rounded-lg"
              @click="isFullscreenLog = false"
            >
              <X class="w-4 h-4" />
            </Button>
          </div>
        </div>

        <pre
          ref="fullscreenLogContainerRef"
          class="flex-1 text-neutral-200 font-mono text-[12px] leading-relaxed p-4 overflow-y-auto overflow-x-auto select-text bg-transparent whitespace-pre-wrap break-all"
        >{{ deployLog || '正在初始化...' }}</pre>
      </div>

      <pre
        v-else
        ref="logContainerRef"
        class="bg-neutral-950 text-neutral-200 font-mono text-[11px] leading-relaxed p-3.5 rounded-lg overflow-y-auto overflow-x-auto max-h-80 select-text border border-neutral-800 transition-all duration-200 whitespace-pre-wrap break-all"
      >{{ deployLog || '正在初始化...' }}</pre>
    </div>
  </div>
</template>
