package services

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/engigu/baihu-panel/internal/constant"
	"github.com/engigu/baihu-panel/internal/database"
	"github.com/engigu/baihu-panel/internal/eventbus"
	"github.com/engigu/baihu-panel/internal/models"
	"github.com/engigu/baihu-panel/internal/sdk/messenger"
	"github.com/engigu/baihu-panel/internal/systime"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupTestDB(t *testing.T) {
	time.Local = systime.CST
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("无法开启 SQLite 内存测试库: %v", err)
	}

	database.DB = db

	err = db.AutoMigrate(
		&models.Setting{},
		&models.NotifyWay{},
		&models.NotifyBinding{},
		&models.NotifyFilter{},
		&models.AppLog{},
	)
	if err != nil {
		t.Fatalf("测试数据迁移失败: %v", err)
	}
}

func TestNotificationFilterRules(t *testing.T) {
	setupTestDB(t)

	db := database.DB
	
	enabledVal := true
	db.Create(&models.NotifyWay{
		ID:      "ch_test",
		Name:    "测试渠道",
		Type:    "dingtalk",
		Config:  `{"webhook":"http://localhost"}`,
		Enabled: &enabledVal,
	})

	db.Create(&models.NotifyBinding{
		ID:     "b_test",
		Type:   "task",
		Event:  "task_failed",
		WayID:  "ch_test",
		DataID: "t_verify",
	})

	// 注入静默规则
	db.Create(&models.NotifyFilter{
		ID:         "f_silent",
		Name:       "静默规则",
		Event:      "task_failed",
		Keyword:    "BAD_ERROR_SILENT",
		MatchField: "content",
		Action:     "silent",
		Enabled:    true,
	})

	// 注入替换规则
	db.Create(&models.NotifyFilter{
		ID:          "f_custom",
		Name:        "替换规则",
		Event:       "task_failed",
		Keyword:     "BAD_ERROR_CUSTOM",
		MatchField:  "content",
		Action:      "custom",
		CustomTitle: "【已拦截】{{task_name}} 运行失败",
		CustomText:  "测试警告: 原始日志中出现了敏感错误，输出摘要: {{output}}",
		Enabled:     true,
	})

	svc := NewNotificationService()

	// 订阅 Eventbus 日志发布以断言
	var mu sync.Mutex
	var loggedEvents []eventbus.Event
	eventbus.DefaultBus.Subscribe(constant.EventSchedulerLog, func(event eventbus.Event) {
		mu.Lock()
		loggedEvents = append(loggedEvents, event)
		mu.Unlock()
	})

	// 1. 验证静默拦截 (silent) 触发后不会投递，且能触发 filter 过滤日志生成
	t.Run("Verify Silent Notification Rule", func(t *testing.T) {
		mu.Lock()
		loggedEvents = nil
		mu.Unlock()
		
		eventPayload := eventbus.Event{
			Type: constant.EventTaskFailed,
			Payload: map[string]interface{}{
				"task_id":   "t_verify",
				"task_name": "测试任务",
				"output":    "出错了，日志中带有 BAD_ERROR_SILENT 敏感关键字",
				"error":     "exit status 1",
			},
		}

		handler := svc.handleEvent("task")
		handler(eventPayload)

		// 由于 Eventbus Publish 启动 goroutine 异步发送，这里加 50ms 等待
		time.Sleep(50 * time.Millisecond)

		mu.Lock()
		defer mu.Unlock()
		if len(loggedEvents) == 0 {
			t.Errorf("静默规则命中时，应该通过 eventbus 抛出 filter 记录日志事件，但当前并未捕获")
		} else {
			payload := loggedEvents[0].Payload.(map[string]interface{})
			if payload["action"] != "silent" || payload["type"] != "filter" {
				t.Errorf("捕获的拦截事件属性不正确，期望 action: silent, 实际: %v", payload["action"])
			}
		}
	})

	// 2. 验证内容替换 (custom) 触发后改写模板并捕获日志发布
	t.Run("Verify Custom Content Replacement Rule", func(t *testing.T) {
		mu.Lock()
		loggedEvents = nil
		mu.Unlock()

		eventPayload := eventbus.Event{
			Type: constant.EventTaskFailed,
			Payload: map[string]interface{}{
				"task_id":   "t_verify",
				"task_name": "测试任务",
				"output":    "出错了，日志中带有 BAD_ERROR_CUSTOM 替换关键字",
				"error":     "exit status 1",
			},
		}

		handler := svc.handleEvent("task")
		handler(eventPayload)

		// 同样加 50ms 异步等待
		time.Sleep(50 * time.Millisecond)

		mu.Lock()
		defer mu.Unlock()
		if len(loggedEvents) == 0 {
			t.Errorf("替换规则命中时，没有发出对应的过滤落库日志事件")
		} else {
			payload := loggedEvents[0].Payload.(map[string]interface{})
			if payload["action"] != "custom" || payload["type"] != "filter" {
				t.Errorf("捕获的替换事件属性不正确，期望 action: custom, 实际: %v", payload["action"])
			}
			expectedTitle := "【已拦截】测试任务 运行失败"
			if payload["title"] != expectedTitle {
				t.Errorf("自定义标题解析模板错误，期望: %s, 实际: %s", expectedTitle, payload["title"])
			}
		}
	})

	t.Run("Verify ServerChan channel registration", func(t *testing.T) {
		ch, err := messenger.GetChannel(messenger.ChannelServerChan)
		if err != nil {
			t.Fatalf("无法获取 ServerChan 渠道: %v", err)
		}
		if ch == nil {
			t.Fatalf("ServerChan 渠道实例为空")
		}

		found := false
		for _, ct := range SupportedChannelTypes {
			if ct["type"] == messenger.ChannelServerChan {
				found = true
				if ct["label"] != "Server酱" {
					t.Errorf("ServerChan 标签不匹配: got %s, want Server酱", ct["label"])
				}
				break
			}
		}
		if !found {
			t.Errorf("SupportedChannelTypes 中未找到 ServerChan 渠道类型")
		}
	})
}

func TestExtractCustomVars(t *testing.T) {
	output := `
初始化任务开始...
[BHP_VAR] coins=100
[OUTPUT] count=42
::set-output name=branch::feature/notify
[BHP_JSON] {"summary":"签到成功","level":"VIP6"}
[System] 本次签到获得积分: 888 点
[System] 备份耗时: 12.5s
任务结束
`

	rules := []models.CustomVarRule{
		{
			Name:  "points",
			Regex: `本次签到获得积分:\s*(\d+)`,
		},
		{
			Name:  "backup_time",
			Regex: `备份耗时:\s*([0-9.]+s)`,
		},
		{
			Name:    "missing_var",
			Regex:   `未出现的匹配:\s*(\w+)`,
			Default: "默认统计",
		},
	}

	vars := ExtractCustomVars(output, rules)

	expected := map[string]string{
		"coins":       "100",
		"count":       "42",
		"branch":      "feature/notify",
		"summary":     "签到成功",
		"level":       "VIP6",
		"points":      "888",
		"backup_time": "12.5s",
		"missing_var": "默认统计",
	}

	for k, want := range expected {
		if got := vars[k]; got != want {
			t.Errorf("变量 %s 提取失败: got %q, want %q", k, got, want)
		}
	}

	// 验证模板替换效果
	svc := NewNotificationService()
	payload := map[string]interface{}{
		"task_name": "日常签到",
	}
	for k, v := range vars {
		payload[k] = v
	}

	tmpl := "任务[{{task_name}}] 结果: {{summary}}, 获得: {{points}}分, 金币: {{coins}}, 等级: {{level}}, 耗时: {{backup_time}}, 兜底: {{missing_var}}"
	rendered := svc.parseTemplate(tmpl, payload)
	expectedRendered := "任务[日常签到] 结果: 签到成功, 获得: 888分, 金币: 100, 等级: VIP6, 耗时: 12.5s, 兜底: 默认统计"
	if rendered != expectedRendered {
		t.Errorf("模板渲染不匹配:\n got  %q\n want %q", rendered, expectedRendered)
	}
}

func TestExtractCustomVars_OverwriteAndPrecedence(t *testing.T) {
	// 场景：
	// 1. 先输出 coins=10，后输出 coins=50（应该得到 50）
	// 2. 先输出 JSON {"exp": 20, "summary": "step1"}，后输出 JSON {"exp": 100, "status": "done"}（exp 变为 100，summary 和 status 均保留）
	// 3. 协议输出了 override_by_regex=proto_val，但 rules 正则命中 override_by_regex=regex_val（正则应该覆盖协议值）
	// 4. 协议输出了 keep_proto=proto_val，rules 配置了正则但未命中且有 Default="default_val"（应该保留协议值 proto_val，不被 default 冲掉）
	// 5. 协议未输出 missing_val，rules 正则未命中但有 Default="default_val"（应该得到 default_val）
	output := `
[BHP_VAR] coins=10
[BHP_VAR] coins=50
[BHP_JSON] {"exp": 20, "summary": "step1"}
[BHP_JSON] {"exp": 100, "status": "done"}
[BHP_VAR] override_by_regex=proto_val
[System] 正则匹配目标: regex_val
[BHP_VAR] keep_proto=proto_val
`

	rules := []models.CustomVarRule{
		{
			Name:  "override_by_regex",
			Regex: `正则匹配目标:\s*(\w+)`,
		},
		{
			Name:    "keep_proto",
			Regex:   `不存在的目标:\s*(\w+)`,
			Default: "default_val",
		},
		{
			Name:    "missing_val",
			Regex:   `不存在的目标:\s*(\w+)`,
			Default: "fallback_val",
		},
	}

	vars := ExtractCustomVars(output, rules)

	expected := map[string]string{
		"coins":             "50",
		"exp":               "100",
		"summary":           "step1",
		"status":            "done",
		"override_by_regex": "regex_val",
		"keep_proto":        "proto_val",
		"missing_val":       "fallback_val",
	}

	for k, want := range expected {
		if got := vars[k]; got != want {
			t.Errorf("优先级测试失败 - key: %s, got: %q, want: %q", k, got, want)
		}
	}
}


func TestOutputLooksLikeMissingEnv(t *testing.T) {
	hits := []string{
		"Traceback (most recent call last):\nKeyError: 'API_KEY'",
		"config = os.environ['JWT_SECRET']",
		"sh: 1: BARK_URL: parameter not set",
		"bash: line 1: WS_KEY: unbound variable",
		"Error: environment variable TG_TOKEN is not set",
		"缺少配置：环境变量 XX_TOKEN 不能为空",
	}
	for _, out := range hits {
		if !outputLooksLikeMissingEnv(out) {
			t.Errorf("应命中缺失变量特征但未命中: %q", out)
		}
	}

	misses := []string{
		"",
		"任务执行完成，共处理 100 条记录",
		"Connected to database successfully",
		"2026-10-24 12:00:00 INFO job done",
	}
	for _, out := range misses {
		if outputLooksLikeMissingEnv(out) {
			t.Errorf("不应命中缺失变量特征但命中: %q", out)
		}
	}
}

func TestBatchSaveBindings_IsolateAppBindings(t *testing.T) {
	setupTestDB(t)
	svc := NewNotificationService()

	// 写入应用托管绑定与原有手工绑定
	database.DB.Create(&models.NotifyBinding{
		ID:     "b_app_1",
		Type:   constant.BindingTypeTask,
		Event:  constant.EventTaskSuccess,
		WayID:  "way_1",
		DataID: "task_1",
		Source: "app",
		AppID:  "app_1",
		RuleID: "rule_1",
	})
	database.DB.Create(&models.NotifyBinding{
		ID:     "b_manual_old",
		Type:   constant.BindingTypeTask,
		Event:  constant.EventTaskFailed,
		WayID:  "way_2",
		DataID: "task_1",
		Source: "manual",
	})

	// 批量保存新的手工绑定
	err := svc.BatchSaveBindings(constant.BindingTypeTask, "task_1", []models.NotifyBinding{
		{
			Event: constant.EventTaskTimeout,
			WayID: "way_3",
		},
	})
	if err != nil {
		t.Fatalf("BatchSaveBindings 失败: %v", err)
	}

	var all []models.NotifyBinding
	database.DB.Where("data_id = ?", "task_1").Find(&all)
	if len(all) != 2 {
		t.Fatalf("期望保留应用托管绑定并更新手工绑定共 2 条，实际: %d", len(all))
	}

	var appCount, manualCount int
	for _, b := range all {
		if b.Source == "app" && b.ID == "b_app_1" {
			appCount++
		} else if b.Source == "manual" && b.Event == constant.EventTaskTimeout {
			manualCount++
		}
	}
	if appCount != 1 || manualCount != 1 {
		t.Fatalf("隔离结果异常: appCount=%d, manualCount=%d, all=%+v", appCount, manualCount, all)
	}
}

func TestHandleEvent_SendWhenAndRuleTemplate(t *testing.T) {
	setupTestDB(t)

	var mu sync.Mutex
	var received []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, string(raw))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	enabledVal := true
	cfgJSON, _ := json.Marshal(map[string]string{
		"webhook": srv.URL,
	})
	database.DB.Create(&models.NotifyWay{
		ID:      "way_rule",
		Name:    "规则渠道",
		Type:    messenger.ChannelCustom,
		Config:  models.BigText(cfgJSON),
		Enabled: &enabledVal,
	})
	database.DB.Create(&models.NotifyWay{
		ID:      "way_manual",
		Name:    "手工渠道",
		Type:    messenger.ChannelCustom,
		Config:  models.BigText(cfgJSON),
		Enabled: &enabledVal,
	})

	extraBytes, _ := json.Marshal(models.BindingExtra{
		SendWhen: &models.NotifySendCondition{
			Field: "log",
			Regex: `(?m)^\[BHP_VAR\] should_notify=1$`,
		},
		TitleTemplate:   "条件提醒",
		ContentTemplate: "提醒内容: {{notice_text}}",
	})

	database.DB.Create(&models.NotifyBinding{
		ID:     "b_app_cond",
		Type:   constant.BindingTypeTask,
		Event:  constant.EventTaskSuccess,
		WayID:  "way_rule",
		DataID: "t_cond",
		Source: "app",
		AppID:  "app_1",
		RuleID: "conditional-reminder",
		Extra:  models.BigText(extraBytes),
	})

	svc := NewNotificationService()
	handler := svc.handleEvent(constant.BindingTypeTask)

	var sentMu sync.Mutex
	var sentTitles []string
	eventbus.DefaultBus.Subscribe(constant.EventNotifySent, func(ev eventbus.Event) {
		if p, ok := ev.Payload.(map[string]interface{}); ok {
			if tStr, ok := p["title"].(string); ok {
				sentMu.Lock()
				sentTitles = append(sentTitles, tStr)
				sentMu.Unlock()
			}
		}
	})

	// 1. 未命中 send_when：不发送
	handler(eventbus.Event{
		Type: constant.EventTaskSuccess,
		Payload: map[string]interface{}{
			"task_id":    "t_cond",
			"task_name":  "巡检",
			"start_time": "2026-12-14 08:00:00",
			"duration":   int64(100),
			"output":     "[BHP_VAR] should_notify=0\n[BHP_VAR] notice_text=无需提醒",
		},
	})
	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	if len(received) != 0 {
		t.Fatalf("未命中 send_when 时不应发送通知，实际收到 %d 条", len(received))
	}
	mu.Unlock()

	// 2. 命中 send_when（带 ANSI 颜色码）：发送且使用规则级标题和正文模板
	handler(eventbus.Event{
		Type: constant.EventTaskSuccess,
		Payload: map[string]interface{}{
			"task_id":    "t_cond",
			"task_name":  "巡检",
			"start_time": "2026-12-14 08:05:00",
			"duration":   int64(120),
			"output":     "\x1b[32m[BHP_VAR] should_notify=1\x1b[0m\n[BHP_VAR] notice_text=余额不足请充值",
		},
	})
	time.Sleep(150 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 {
		t.Fatalf("命中 send_when 时应发送 1 条通知，实际收到 %d 条", len(received))
	}
	if received[0] != "提醒内容: 余额不足请充值" {
		t.Fatalf("规则正文模板渲染结果不符合预期: %q", received[0])
	}
	sentMu.Lock()
	defer sentMu.Unlock()
	if len(sentTitles) != 1 || sentTitles[0] != "[白虎面板] 条件提醒" {
		t.Fatalf("规则标题模板渲染结果不符合预期: %+v", sentTitles)
	}
}

type capturedNotifyMessage struct {
	selectedFormat string
	content        string
	message        messenger.Message
}

type notifyCaptureState struct {
	mu       sync.Mutex
	messages []capturedNotifyMessage
	sent     chan struct{}
}

type notifyCaptureChannel struct {
	*messenger.BaseChannel
	state *notifyCaptureState
}

func (c *notifyCaptureChannel) Send(_ messenger.ChannelConfig, msg *messenger.Message) (*messenger.Result, error) {
	format, content := c.FormatContent(msg)
	c.state.mu.Lock()
	c.state.messages = append(c.state.messages, capturedNotifyMessage{
		selectedFormat: format,
		content:        content,
		message:        *msg,
	})
	c.state.mu.Unlock()
	select {
	case c.state.sent <- struct{}{}:
	default:
	}
	return messenger.SuccessResult("ok"), nil
}

func registerNotifyCapture(channelType string, formats []string) *notifyCaptureState {
	state := &notifyCaptureState{sent: make(chan struct{}, 4)}
	messenger.RegisterChannel(channelType, func() messenger.Channel {
		return &notifyCaptureChannel{
			BaseChannel: messenger.NewBaseChannel(channelType, formats),
			state:       state,
		}
	})
	return state
}

func TestHandleEvent_PassesRuleFormatToChannel(t *testing.T) {
	setupTestDB(t)

	channelType := "test_capture_markdown_format"
	state := registerNotifyCapture(channelType, []string{messenger.FormatTypeMarkdown, messenger.FormatTypeText})
	enabled := true
	database.DB.Create(&models.NotifyWay{
		ID:      "way_format",
		Name:    "格式捕获渠道",
		Type:    channelType,
		Config:  models.BigText(`{}`),
		Enabled: &enabled,
	})

	content := "# 调仓摘要\n\n- **买入**基金一 1 份"
	extraBytes, _ := json.Marshal(models.BindingExtra{
		Format:          "markdown",
		TitleTemplate:   "Markdown 通知",
		ContentTemplate: content,
	})
	database.DB.Create(&models.NotifyBinding{
		ID:     "b_format",
		Type:   constant.BindingTypeTask,
		Event:  constant.EventTaskSuccess,
		WayID:  "way_format",
		DataID: "t_format",
		Source: "app",
		AppID:  "app_format",
		RuleID: "format-rule",
		Extra:  models.BigText(extraBytes),
	})

	svc := NewNotificationService()
	handler := svc.handleEvent(constant.BindingTypeTask)
	handler(eventbus.Event{
		Type: constant.EventTaskSuccess,
		Payload: map[string]interface{}{
			"task_id":   "t_format",
			"task_name": "格式测试",
			"output":    "done",
		},
	})

	select {
	case <-state.sent:
	case <-time.After(time.Second):
		t.Fatal("等待格式通知发送超时")
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	if len(state.messages) != 1 {
		t.Fatalf("期望发送 1 条通知，实际 %d 条", len(state.messages))
	}
	got := state.messages[0]
	if got.selectedFormat != messenger.FormatTypeMarkdown {
		t.Fatalf("期望支持 Markdown 的渠道选择 markdown，实际 %q", got.selectedFormat)
	}
	if got.content != content || got.message.Markdown != content {
		t.Fatalf("Markdown 内容未正确透传: selected=%q markdown=%q", got.content, got.message.Markdown)
	}
	if got.message.Text != content {
		t.Fatalf("纯文本回退内容未保留: %q", got.message.Text)
	}
}

func TestSendToChannel_MarkdownFallsBackToText(t *testing.T) {
	channelType := "test_capture_text_fallback"
	state := registerNotifyCapture(channelType, []string{messenger.FormatTypeText})
	svc := NewNotificationService()
	content := "## 标题\n- 项目"

	result := svc.SendToChannel(NotifyChannel{
		ID:      "way_text",
		Name:    "纯文本渠道",
		Type:    channelType,
		Enabled: true,
		Config:  map[string]string{},
	}, &NotifyMessage{
		Title:   "标题",
		Content: content,
		Format:  "markdown",
	})
	if !result.Success {
		t.Fatalf("发送失败: %s", result.Error)
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	if len(state.messages) != 1 {
		t.Fatalf("期望发送 1 条通知，实际 %d 条", len(state.messages))
	}
	got := state.messages[0]
	if got.selectedFormat != messenger.FormatTypeText || got.content != content {
		t.Fatalf("纯文本渠道回退异常: format=%q content=%q", got.selectedFormat, got.content)
	}
}

func TestFeishuChannelSelectsMarkdownContent(t *testing.T) {
	ch, err := messenger.GetChannel(messenger.ChannelFeishu)
	if err != nil {
		t.Fatalf("获取飞书渠道失败: %v", err)
	}
	formatter, ok := ch.(interface {
		FormatContent(*messenger.Message) (string, string)
	})
	if !ok {
		t.Fatal("飞书渠道未暴露 FormatContent")
	}
	content := "**今日调仓提醒**\n\n- **涉及计划**：长赢指数150计划"
	format, selected := formatter.FormatContent(&messenger.Message{
		Text:     content,
		Markdown: content,
	})
	if format != messenger.FormatTypeMarkdown || selected != content {
		t.Fatalf("飞书渠道未选择 Markdown: format=%q content=%q", format, selected)
	}
}
