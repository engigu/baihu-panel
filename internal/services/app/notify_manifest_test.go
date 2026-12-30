package app

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/engigu/baihu-panel/internal/constant"
	"github.com/engigu/baihu-panel/internal/database"
	"github.com/engigu/baihu-panel/internal/models"
	"github.com/engigu/baihu-panel/internal/utils"
)

func TestManifestNotificationsValidation(t *testing.T) {
	baseYAML := `spec_version: "v1"
id: "notify-val-app"
name: "通知校验测试"
setup:
  install: "echo ok"
tasks:
  - id: "check"
    name: "检查任务"
    command: "echo hi"
    default_cron: "0 0 8 * * *"
    enabled: true
`
	t.Run("ValidNotifications", func(t *testing.T) {
		yml := baseYAML + `notifications:
  schema_version: 1
  slots:
    - id: default
      label: 默认渠道
      required: true
  rules:
    - id: conditional-reminder
      task_id: check
      slot: default
      events:
        - task_success
      send_when:
        field: log
        regex: '(?m)^\[BHP_VAR\] should_notify=1$'
      title_template: 条件提醒
      content_template: '{{notice_text}}'
      format: markdown
      variables:
        - notice_text
`
		m, err := ParseManifestFromYAML([]byte(yml))
		if err != nil {
			t.Fatalf("期望合法 notifications 解析通过，实际错误: %v", err)
		}
		if m.Notifications == nil || len(m.Notifications.Slots) != 1 || len(m.Notifications.Rules) != 1 {
			t.Fatalf("解析结果结构不完整: %+v", m.Notifications)
		}
		if m.Notifications.Rules[0].Format != "markdown" {
			t.Fatalf("期望解析 format=markdown，实际: %q", m.Notifications.Rules[0].Format)
		}
	})

	t.Run("InvalidFormat", func(t *testing.T) {
		yml := baseYAML + `notifications:
  slots:
    - id: default
  rules:
    - id: r1
      task_id: check
      slot: default
      events: [task_success]
      format: rich-text
`
		if _, err := ParseManifestFromYAML([]byte(yml)); err == nil {
			t.Fatalf("期望不支持的 format 在校验阶段失败")
		}
	})

	t.Run("InvalidRegex", func(t *testing.T) {
		yml := baseYAML + `notifications:
  slots:
    - id: default
  rules:
    - id: r1
      task_id: check
      slot: default
      events: [task_success]
      send_when:
        field: log
        regex: '[unclosed'
`
		if _, err := ParseManifestFromYAML([]byte(yml)); err == nil {
			t.Fatalf("期望非法正则在校验阶段失败")
		}
	})

	t.Run("MissingTaskOrSlot", func(t *testing.T) {
		ymlMissingTask := baseYAML + `notifications:
  slots:
    - id: default
  rules:
    - id: r1
      task_id: unknown_task
      slot: default
      events: [task_success]
`
		if _, err := ParseManifestFromYAML([]byte(ymlMissingTask)); err == nil {
			t.Fatalf("期望引用不存在 task_id 时校验失败")
		}

		ymlMissingSlot := baseYAML + `notifications:
  slots:
    - id: default
  rules:
    - id: r1
      task_id: check
      slot: unknown_slot
      events: [task_success]
`
		if _, err := ParseManifestFromYAML([]byte(ymlMissingSlot)); err == nil {
			t.Fatalf("期望引用不存在 slot 时校验失败")
		}
	})
}

func TestAppNotificationsOrchestrationAndIsolation(t *testing.T) {
	tempDBFile, err := os.CreateTemp("", "baihu-app-notify-test-*.db")
	if err != nil {
		t.Fatalf("创建临时数据库失败: %v", err)
	}
	tempDBPath := tempDBFile.Name()
	tempDBFile.Close()
	defer os.RemoveAll(tempDBPath)

	if err := database.Init(&database.Config{Type: "sqlite", Path: tempDBPath}); err != nil {
		t.Fatalf("初始化 sqlite 失败: %v", err)
	}
	if err := database.AutoMigrate(
		&models.Task{},
		&models.EnvironmentVariable{},
		&models.DataStorage{},
		&models.DataRelation{},
		&models.NotifyWay{},
		&models.NotifyBinding{},
	); err != nil {
		t.Fatalf("迁移表结构失败: %v", err)
	}

	wayID := "way_test_1"
	manualWayID := "way_manual_2"
	database.DB.Create(&models.NotifyWay{ID: wayID, Name: "应用渠道", Type: "custom", Enabled: utils.BoolPtr(true), Config: `{}`})
	database.DB.Create(&models.NotifyWay{ID: manualWayID, Name: "手工渠道", Type: "custom", Enabled: utils.BoolPtr(true), Config: `{}`})

	ymlV1 := `spec_version: "v1"
id: "demo-notify-app"
name: "通知应用"
version: "1.0.0"
setup:
  install: "echo ok"
tasks:
  - id: "periodic-check"
    name: "巡检任务"
    command: "echo ok"
    default_cron: "0 0 8 * * *"
    enabled: true
notifications:
  schema_version: 1
  slots:
    - id: default
      label: 默认渠道
      required: true
  rules:
    - id: conditional-reminder
      task_id: periodic-check
      slot: default
      events:
        - task_success
      send_when:
        field: log
        regex: '(?m)^\[BHP_VAR\] should_notify=1$'
      title_template: 条件提醒
      content_template: '{{notice_text}}'
      format: markdown
`
	m1, err := ParseManifestFromYAML([]byte(ymlV1))
	if err != nil {
		t.Fatalf("解析 v1 失败: %v", err)
	}

	var out bytes.Buffer
	res1, err := DefaultApplier.Apply(m1, []byte(ymlV1), ApplyOptions{
		NotifySlots: map[string]string{"default": wayID},
		SkipSetup:   true,
		SkipSync:    true,
		LogWriter:   &out,
	})
	if err != nil {
		t.Fatalf("部署 v1 失败: %v", err)
	}

	// 验证子任务保存了 manifest_task_id 与应用托管绑定
	children, err := GetAppChildTasks(res1.ID)
	if err != nil || len(children) != 1 {
		t.Fatalf("预期 1 个子任务，实际: %v (err=%v)", len(children), err)
	}
	child := children[0]
	if common := child.GetCommonConfig(); common == nil || common.ManifestTaskID != "periodic-check" {
		t.Fatalf("预期子任务保存 manifest_task_id=periodic-check，实际: %+v", common)
	}

	var appBindings []models.NotifyBinding
	database.DB.Where("data_id = ? AND source = ?", child.ID, "app").Find(&appBindings)
	if len(appBindings) != 1 || appBindings[0].WayID != wayID || appBindings[0].RuleID != "conditional-reminder" {
		t.Fatalf("应用托管绑定不符合预期: %+v", appBindings)
	}
	var extra models.BindingExtra
	if err := json.Unmarshal([]byte(appBindings[0].Extra), &extra); err != nil || extra.SendWhen == nil || extra.TitleTemplate != "条件提醒" || extra.Format != "markdown" {
		t.Fatalf("BindingExtra 持久化异常: %+v, err=%v", extra, err)
	}

	// 注入一条用户手工绑定
	database.DB.Create(&models.NotifyBinding{
		ID:     utils.GenerateID(),
		Type:   constant.BindingTypeTask,
		Event:  constant.EventTaskFailed,
		WayID:  manualWayID,
		DataID: child.ID,
		Source: "manual",
	})

	// 模拟应用更新：任务改名但保留 task_id，且不传 NotifySlots（验证自动继承）
	ymlV2 := `spec_version: "v1"
id: "demo-notify-app"
name: "通知应用"
version: "2.0.0"
setup:
  install: "echo ok"
tasks:
  - id: "periodic-check"
    name: "巡检任务V2"
    command: "echo ok"
    default_cron: "0 0 9 * * *"
    enabled: true
notifications:
  schema_version: 1
  slots:
    - id: default
      label: 默认渠道
      required: true
  rules:
    - id: conditional-reminder
      task_id: periodic-check
      slot: default
      events:
        - task_success
        - task_timeout
      send_when:
        field: log
        regex: '(?m)^\[BHP_VAR\] should_notify=1$'
      title_template: 条件提醒V2
      content_template: '{{notice_text}}'
`
	m2, err := ParseManifestFromYAML([]byte(ymlV2))
	if err != nil {
		t.Fatalf("解析 v2 失败: %v", err)
	}
	if _, err := DefaultApplier.Apply(m2, []byte(ymlV2), ApplyOptions{
		SkipSetup: true,
		SkipSync:  true,
		LogWriter: &out,
	}); err != nil {
		t.Fatalf("更新 v2 失败: %v", err)
	}

	// 确认子任务沿用原 ID，手工绑定保留，应用绑定更新为 2 条且沿用继承的 wayID
	children2, _ := GetAppChildTasks(res1.ID)
	if len(children2) != 1 || children2[0].ID != child.ID || children2[0].Name != "巡检任务V2" {
		t.Fatalf("期望子任务原地更新保留 ID，实际: %+v", children2)
	}

	var manualCount int64
	database.DB.Model(&models.NotifyBinding{}).Where("data_id = ? AND source = ?", child.ID, "manual").Count(&manualCount)
	if manualCount != 1 {
		t.Fatalf("更新后用户手工绑定被意外覆盖或删除，剩余: %d", manualCount)
	}

	var appCountV2 int64
	database.DB.Model(&models.NotifyBinding{}).Where("data_id = ? AND source = ?", child.ID, "app").Count(&appCountV2)
	if appCountV2 != 2 {
		t.Fatalf("期望更新后托管绑定为 2 条，实际: %d", appCountV2)
	}

	// 卸载清理验证
	if _, err := DefaultAppService.RemoveAppWithOptions(res1.ID, AppRemoveOptions{CleanData: true, CleanEnvs: true}, &out); err != nil {
		t.Fatalf("卸载失败: %v", err)
	}
	var remainBindings int64
	database.DB.Model(&models.NotifyBinding{}).Count(&remainBindings)
	if remainBindings != 0 {
		t.Fatalf("期望卸载后通知绑定全部清理，剩余: %d", remainBindings)
	}
}
