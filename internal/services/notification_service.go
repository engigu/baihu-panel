package services

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/engigu/baihu-panel/internal/constant"
	"github.com/engigu/baihu-panel/internal/database"
	"github.com/engigu/baihu-panel/internal/eventbus"
	"github.com/engigu/baihu-panel/internal/logger"
	"github.com/engigu/baihu-panel/internal/models"
	"github.com/engigu/baihu-panel/internal/utils"

	"github.com/engigu/baihu-panel/internal/sdk/messenger"
	"gorm.io/gorm"
	"regexp"
	"strings"
)

// NotifyChannel 通知渠道配置
type NotifyChannel struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	Enabled   bool              `json:"enabled"`
	CreatedAt models.LocalTime  `json:"created_at"`
	Config    map[string]string `json:"config"`
}

// NotifyMessage 通知消息
type NotifyMessage struct {
	Title   string         `json:"title"`
	Content string         `json:"content"`
	Format  string         `json:"format"` // text/markdown/html，为空则按 text 处理
	Options map[string]any `json:"options"`
}

// NotifyResult 发送结果
type NotifyResult struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// SupportedChannelTypes 支持的渠道类型
var SupportedChannelTypes = []map[string]string{
	{"type": messenger.ChannelTelegram, "label": "Telegram"},
	{"type": messenger.ChannelBark, "label": "Bark"},
	{"type": messenger.ChannelDtalk, "label": "钉钉"},
	{"type": messenger.ChannelQyWeiXin, "label": "企业微信"},
	{"type": messenger.ChannelQyWeiXinApp, "label": "企业微信应用"},
	{"type": messenger.ChannelFeishu, "label": "飞书"},
	{"type": messenger.ChannelEmail, "label": "邮件"},
	{"type": messenger.ChannelCustom, "label": "自定义Webhook"},
	{"type": messenger.ChannelNtfy, "label": "Ntfy"},
	{"type": messenger.ChannelGotify, "label": "Gotify"},
	{"type": messenger.ChannelPushMe, "label": "PushMe"},
	// {"type": messenger.ChannelWeChatOFAccount, "label": "微信公众号"},
	{"type": messenger.ChannelAliyunSMS, "label": "阿里云短信"},
	{"type": messenger.ChannelPushPlus, "label": "PushPlus"},
	{"type": messenger.ChannelVoceChat, "label": "VoceChat"},
	{"type": messenger.ChannelWxPusher, "label": "WxPusher"},
	{"type": messenger.ChannelServerChan, "label": "Server酱"},
}

// SupportedEvents 支持的事件类型
var SupportedEvents = []map[string]string{
	{"type": constant.EventUserLogin, "label": "用户登录", "binding_type": constant.BindingTypeSystem},
	{"type": constant.EventBruteForceLogin, "label": "密码多次错误", "binding_type": constant.BindingTypeSystem},
	{"type": constant.EventPasswordChanged, "label": "密码修改", "binding_type": constant.BindingTypeSystem},
	{"type": constant.EventTaskSuccess, "label": "任务成功", "binding_type": constant.BindingTypeTask},
	{"type": constant.EventTaskFailed, "label": "任务失败", "binding_type": constant.BindingTypeTask},
	{"type": constant.EventTaskTimeout, "label": "任务超时", "binding_type": constant.BindingTypeTask},
}

type NotificationService struct {
	settingsService *SettingsService
	mu              sync.RWMutex
}

func NewNotificationService() *NotificationService {
	return &NotificationService{
		settingsService: NewSettingsService(),
	}
}

// GetChannels 获取所有渠道
func (s *NotificationService) GetChannels() []NotifyChannel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getChannelsInternal()
}

// SaveChannel 保存/更新渠道
func (s *NotificationService) SaveChannel(channel NotifyChannel) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	configJSON, err := json.Marshal(channel.Config)
	if err != nil {
		return err
	}

	if channel.ID == "" {
		// 新建
		channel.ID = utils.GenerateID()
		notifyWay := &models.NotifyWay{
			ID:      channel.ID,
			Name:    channel.Name,
			Type:    channel.Type,
			Config:  models.BigText(configJSON),
			Enabled: utils.BoolPtr(channel.Enabled),
		}
		return database.DB.Create(notifyWay).Error
	}

	// 更新
	updates := map[string]interface{}{
		"name":    channel.Name,
		"type":    channel.Type,
		"config":  models.BigText(configJSON),
		"enabled": &channel.Enabled,
	}
	return database.DB.Model(&models.NotifyWay{}).Where("id = ?", channel.ID).Updates(updates).Error
}

// DeleteChannel 删除渠道
func (s *NotificationService) DeleteChannel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 检查渠道是否存在
	var count int64
	database.DB.Model(&models.NotifyWay{}).Where("id = ?", id).Count(&count)
	if count == 0 {
		return fmt.Errorf("渠道 %s 不存在", id)
	}

	// 删除渠道
	if err := database.DB.Where("id = ?", id).Delete(&models.NotifyWay{}).Error; err != nil {
		return err
	}

	// 同时清理事件绑定中引用此渠道的配置
	if err := database.DB.Where("way_id = ?", id).Delete(&models.NotifyBinding{}).Error; err != nil {
		logger.Errorf("[Notify] 清理事件绑定失败: %v", err)
	}

	return nil
}

// GetBindings 获取事件绑定列表（新接口，用于前端展示）
func (s *NotificationService) GetBindings() []models.NotifyBinding {
	var bindings []models.NotifyBinding
	database.DB.Find(&bindings)
	return bindings
}

// SaveBinding 保存事件绑定
func (s *NotificationService) SaveBinding(binding *models.NotifyBinding) error {
	if binding.ID == "" {
		// 检查是否已经存在相同的绑定（按来源与规则隔离，避免手工与应用托管相互覆盖）
		var existing models.NotifyBinding
		query := database.DB.Where("type = ? AND event = ? AND way_id = ? AND data_id = ?",
			binding.Type, binding.Event, binding.WayID, binding.DataID)
		if binding.Source == "app" {
			query = query.Where("source = ? AND rule_id = ?", "app", binding.RuleID)
		} else {
			query = query.Where("source IS NULL OR source = '' OR source <> ?", "app")
		}
		res := query.Limit(1).Find(&existing)
		if res.Error == nil && res.RowsAffected > 0 {
			// 如果已存在且未删除，更新现有记录（特别是 Extra 字段）
			existing.Extra = binding.Extra
			err := database.DB.Save(&existing).Error
			if err == nil {
				*binding = existing
			}
			return err
		}

		binding.ID = utils.GenerateID()
		return database.DB.Create(binding).Error
	}
	return database.DB.Save(binding).Error
}

// BatchSaveBindings 批量保存事件绑定（仅操作手工绑定，保留应用托管绑定）
func (s *NotificationService) BatchSaveBindings(bindingType, dataID string, bindings []models.NotifyBinding) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		// 如果指定了 dataID，先清理该对象的手工绑定，保留 source='app' 的应用托管绑定
		if dataID != "" {
			if err := tx.Where("type = ? AND data_id = ? AND (source IS NULL OR source = '' OR source <> ?)", bindingType, dataID, "app").Delete(&models.NotifyBinding{}).Error; err != nil {
				return err
			}
		}

		// 批量插入新绑定
		for i := range bindings {
			bindings[i].ID = utils.GenerateID()
			bindings[i].Type = bindingType
			bindings[i].DataID = dataID
			if bindings[i].Source == "" || bindings[i].Source == "app" {
				bindings[i].Source = "manual"
			}
			bindings[i].AppID = ""
			bindings[i].RuleID = ""
			if err := tx.Create(&bindings[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteBinding 删除事件绑定
func (s *NotificationService) DeleteBinding(id string) error {
	return database.DB.Where("id = ?", id).Delete(&models.NotifyBinding{}).Error
}

// GetFilters 获取通知过滤规则列表
func (s *NotificationService) GetFilters() []models.NotifyFilter {
	var filters []models.NotifyFilter
	database.DB.Order("created_at desc").Find(&filters)
	return filters
}

// SaveFilter 保存/更新通知过滤规则
func (s *NotificationService) SaveFilter(filter *models.NotifyFilter) error {
	if filter.ID == "" {
		filter.ID = utils.GenerateID()
		return database.DB.Create(filter).Error
	}
	return database.DB.Save(filter).Error
}

// DeleteFilter 删除通知过滤规则
func (s *NotificationService) DeleteFilter(id string) error {
	return database.DB.Where("id = ?", id).Delete(&models.NotifyFilter{}).Error
}

// GetBindingsByEvent 根据事件类型和数据ID获取绑定
func (s *NotificationService) GetBindingsByEvent(bindingType, event, dataID string) []models.NotifyBinding {
	var bindings []models.NotifyBinding

	// 如果是任务事件且带有 dataID，只获取特定任务的绑定（禁用全局任务配置）
	if bindingType == constant.BindingTypeTask && dataID != "" {
		database.DB.Where("type = ? AND event = ? AND data_id = ?", constant.BindingTypeTask, event, dataID).Find(&bindings)
		return bindings
	}

	// 对于系统事件或其他情况
	query := database.DB.Where("event = ?", event)
	if bindingType != "" {
		query = query.Where("type = ?", bindingType)
	}

	if dataID != "" {
		query = query.Where("data_id = ?", dataID)
	} else {
		query = query.Where("data_id = ? OR data_id IS NULL", "")
	}

	query.Find(&bindings)
	return bindings
}

// SendToChannel 使用 messenger SDK 发送通知到指定渠道
func (s *NotificationService) SendToChannel(channel NotifyChannel, msg *NotifyMessage) *NotifyResult {
	m := &messenger.Message{Title: msg.Title, Text: msg.Content, Options: msg.Options}
	switch msg.Format {
	case "html":
		m.HTML = msg.Content
	case "markdown":
		m.Markdown = msg.Content
	}
	result, err := messenger.Send(channel.Type, messenger.ChannelConfig(channel.Config), m)

	payload := map[string]interface{}{
		"title":        msg.Title,
		"content":      msg.Content,
		"channel_id":   channel.ID,
		"channel_name": channel.Name,
		"success":      false,
		"error_msg":    "",
	}

	if err != nil {
		payload["error_msg"] = err.Error()
		eventbus.DefaultBus.Publish(eventbus.Event{
			Type:    constant.EventNotifySent,
			Payload: payload,
		})
		return &NotifyResult{Success: false, Error: err.Error()}
	}

	if !result.Success {
		payload["error_msg"] = result.Error
		eventbus.DefaultBus.Publish(eventbus.Event{
			Type:    constant.EventNotifySent,
			Payload: payload,
		})
		return &NotifyResult{Success: false, Error: result.Error}
	}

	payload["success"] = true
	eventbus.DefaultBus.Publish(eventbus.Event{
		Type:    constant.EventNotifySent,
		Payload: payload,
	})

	return &NotifyResult{Success: true}
}

// SendByChannelID 根据渠道ID发送通知
func (s *NotificationService) SendByChannelID(channelID string, msg *NotifyMessage) *NotifyResult {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var notifyWay models.NotifyWay
	res := database.DB.Where("id = ?", channelID).Limit(1).Find(&notifyWay)
	if res.Error != nil || res.RowsAffected == 0 {
		return &NotifyResult{Success: false, Error: "渠道不存在"}
	}

	if !utils.DerefBool(notifyWay.Enabled, true) {
		return &NotifyResult{Success: false, Error: "渠道已禁用"}
	}

	var config map[string]string
	if err := json.Unmarshal([]byte(notifyWay.Config), &config); err != nil {
		return &NotifyResult{Success: false, Error: "渠道配置解析失败"}
	}

	ch := NotifyChannel{
		ID:      notifyWay.ID,
		Name:    notifyWay.Name,
		Type:    notifyWay.Type,
		Enabled: utils.DerefBool(notifyWay.Enabled, true),
		Config:  config,
	}
	return s.SendToChannel(ch, msg)
}

// SendSystemNotice 向所有绑定并启用了系统通知事件的渠道直接发送通知（同步直发）
func (s *NotificationService) SendSystemNotice(title, content string) {
	bindings := s.GetBindingsByEvent(constant.BindingTypeSystem, constant.EventSystemNotice, "")
	if len(bindings) == 0 {
		return
	}

	prefix := s.settingsService.Get(constant.SectionNotify, constant.KeyNotifyPrefix)
	if prefix != "" && title != "" {
		title = fmt.Sprintf("%s %s", prefix, title)
	}

	channels := s.GetChannels()
	channelMap := make(map[string]NotifyChannel, len(channels))
	for _, ch := range channels {
		channelMap[ch.ID] = ch
	}

	for _, b := range bindings {
		ch, ok := channelMap[b.WayID]
		if !ok || !ch.Enabled {
			continue
		}
		s.SendToChannel(ch, &NotifyMessage{Title: title, Content: content})
	}
	logger.Infof("[Notify] 已直推系统通知「%s」到绑定渠道", title)
}

// SubscribeEvents 注册通知服务自身为事件流的订阅者
func (s *NotificationService) SubscribeEvents(bus *eventbus.EventBus) {
	// 系统事件
	systemEvents := []string{constant.EventUserLogin, constant.EventBruteForceLogin, constant.EventPasswordChanged}
	for _, evt := range systemEvents {
		bus.Subscribe(evt, s.handleEvent(constant.BindingTypeSystem))
	}

	// 任务事件
	taskEvents := []string{constant.EventTaskSuccess, constant.EventTaskFailed, constant.EventTaskTimeout}
	for _, evt := range taskEvents {
		bus.Subscribe(evt, s.handleEvent(constant.BindingTypeTask))
	}

	// 通用系统通知
	bus.Subscribe(constant.EventSystemNotice, s.handleEvent(constant.BindingTypeSystem))
}

var ansiRegexp = regexp.MustCompile(`[\x1b\x9b][\[()#;?]*([0-9]{1,4}(;[0-9]{0,4})*)?[0-9A-ORZcf-nqry=><]`)

// stripAnsi 移除字符串中的 ANSI 转义码（如颜色代码）
func stripAnsi(str string) string {
	return ansiRegexp.ReplaceAllString(str, "")
}

// parseTemplate 简单的 {{key}} 模板替换
func (s *NotificationService) parseTemplate(tmpl string, payload map[string]interface{}) string {
	result := tmpl
	for k, v := range payload {
		placeholder := fmt.Sprintf("{{%s}}", k)
		valStr := fmt.Sprintf("%v", v)
		result = strings.ReplaceAll(result, placeholder, valStr)
	}
	return result
}

// ExtractCustomVars 从控制台原始输出和配置规则中提取自定义模板变量
func ExtractCustomVars(rawOutput string, rules []models.CustomVarRule) map[string]string {
	customVars := make(map[string]string)

	// 首先注入规则的默认值（确保未匹配时也有默认值）
	for _, r := range rules {
		name := strings.TrimSpace(r.Name)
		if name != "" && r.Default != "" {
			customVars[name] = r.Default
		}
	}

	if rawOutput == "" {
		return customVars
	}

	cleanOutput := stripAnsi(rawOutput)

	// 1. 扫描脚本日志中的自声明键值对（免配置代码直出协议）
	// 支持格式: [BHP_VAR] key=value, [NOTIFY_VAR] key=value, [OUTPUT] key=value
	// 兼容标准: ::set-output name=key::value
	// 支持格式: [BHP_JSON] {"key": "value"}
	lines := strings.Split(cleanOutput, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[BHP_VAR]") || strings.HasPrefix(trimmed, "[NOTIFY_VAR]") || strings.HasPrefix(trimmed, "[OUTPUT]") {
			parts := strings.SplitN(trimmed, "]", 2)
			if len(parts) == 2 {
				kvStr := strings.TrimSpace(parts[1])
				kv := strings.SplitN(kvStr, "=", 2)
				if len(kv) == 2 {
					k := strings.TrimSpace(kv[0])
					v := strings.TrimSpace(kv[1])
					if k != "" {
						customVars[k] = v
					}
				}
			}
		} else if strings.HasPrefix(trimmed, "::set-output ") {
			rest := strings.TrimPrefix(trimmed, "::set-output ")
			if strings.HasPrefix(rest, "name=") {
				parts := strings.SplitN(strings.TrimPrefix(rest, "name="), "::", 2)
				if len(parts) == 2 {
					k := strings.TrimSpace(parts[0])
					v := strings.TrimSpace(parts[1])
					if k != "" {
						customVars[k] = v
					}
				}
			}
		} else if strings.HasPrefix(trimmed, "[BHP_JSON]") || strings.HasPrefix(trimmed, "[NOTIFY_JSON]") {
			parts := strings.SplitN(trimmed, "]", 2)
			if len(parts) == 2 {
				jsonStr := strings.TrimSpace(parts[1])
				var obj map[string]interface{}
				if err := json.Unmarshal([]byte(jsonStr), &obj); err == nil {
					for k, v := range obj {
						customVars[k] = fmt.Sprintf("%v", v)
					}
				}
			}
		}
	}

	// 2. 根据任务通知绑定配置的正则规则提取（适用于第三方开源脚本，无需修改源码）
	for _, rule := range rules {
		k := strings.TrimSpace(rule.Name)
		if k == "" || strings.TrimSpace(rule.Regex) == "" {
			continue
		}

		re, err := regexp.Compile(rule.Regex)
		if err != nil {
			logger.Warnf("[Notify] 自定义变量 %s 正则编译失败: %v", k, err)
			continue
		}

		matches := re.FindStringSubmatch(cleanOutput)
		if len(matches) > 1 {
			// 优先使用第 1 个捕获组
			customVars[k] = strings.TrimSpace(matches[1])
		} else if len(matches) == 1 {
			// 无括号捕获组时，使用全匹配
			customVars[k] = strings.TrimSpace(matches[0])
		}
	}

	return customVars
}

// getDefaultMessage 兜底默认消息内容
func (s *NotificationService) getDefaultMessage(eventType string, payload map[string]interface{}) (string, string) {
	var title, text string
	switch eventType {
	case constant.EventUserLogin:
		status, _ := payload["status"].(string)
		if status == "success" {
			title = "用户登录成功"
			text = fmt.Sprintf("用户 %v 在 IP %v 登录成功", payload["username"], payload["ip"])
		} else {
			title = "用户登录失败"
			reason, _ := payload["message"].(string)
			text = fmt.Sprintf("用户 %v 在 IP %v 登录失败\n原因: %v", payload["username"], payload["ip"], reason)
		}
	case constant.EventBruteForceLogin:
		title = "系统安全警告"
		text = fmt.Sprintf("检测到 IP %v 正在尝试暴力破解用户 %v", payload["ip"], payload["username"])
	case constant.EventPasswordChanged:
		title = "账户安全通知"
		text = fmt.Sprintf("用户 %v 刚刚修改了密码", payload["username"])
	case constant.EventTaskSuccess:
		title = fmt.Sprintf("任务[%v] 成功", payload["task_name"])
		text = fmt.Sprintf("任务 #%v %v\n状态: 成功\n执行时间: %v\n耗时: %s", payload["task_id"], payload["task_name"], payload["start_time"], formatPayloadDuration(payload["duration"]))
	case constant.EventTaskFailed:
		title = fmt.Sprintf("任务[%v] 失败", payload["task_name"])
		if errStr, ok := payload["error"]; ok {
			text = fmt.Sprintf("任务 #%v %v\n执行失败\n执行时间: %v\n错误: %v", payload["task_id"], payload["task_name"], payload["start_time"], errStr)
		} else {
			text = fmt.Sprintf("任务 #%v %v\n执行失败\n状态: %v\n执行时间: %v\n耗时: %s", payload["task_id"], payload["task_name"], payload["status"], payload["start_time"], formatPayloadDuration(payload["duration"]))
		}
	case constant.EventTaskTimeout:
		title = fmt.Sprintf("任务[%v] 超时", payload["task_name"])
		text = fmt.Sprintf("任务 #%v %v\n执行超时\n执行时间: %v\n耗时: %s", payload["task_id"], payload["task_name"], payload["start_time"], formatPayloadDuration(payload["duration"]))
	}
	return title, text
}

func formatPayloadDuration(val interface{}) string {
	if val == nil {
		return "0ms"
	}
	var d int64
	switch v := val.(type) {
	case int64:
		d = v
	case int:
		d = int64(v)
	case float64:
		d = int64(v)
	default:
		return fmt.Sprintf("%v", val)
	}
	return utils.FormatDuration(d)
}

// resolveEvent 解析不同事件类型，返回对应的模板Key、静态内容（非模板事件）和原始任务输出
func (s *NotificationService) resolveEvent(eventType string, payload map[string]interface{}) (tmplTitleKey, tmplTextKey, title, text, rawOutput string, ok bool) {
	switch eventType {
	case constant.EventUserLogin:
		tmplTitleKey = constant.KeyNotifyTemplateUserLoginTitle
		tmplTextKey = constant.KeyNotifyTemplateUserLoginText
		// 特殊处理登录状态
		status, _ := payload["status"].(string)
		if status == "success" {
			payload["status_label"] = "成功"
		} else {
			payload["status_label"] = "失败"
		}

	case constant.EventBruteForceLogin:
		tmplTitleKey = constant.KeyNotifyTemplateBruteForceLoginTitle
		tmplTextKey = constant.KeyNotifyTemplateBruteForceLoginText

	case constant.EventPasswordChanged:
		tmplTitleKey = constant.KeyNotifyTemplatePasswordChangedTitle
		tmplTextKey = constant.KeyNotifyTemplatePasswordChangedText

	case constant.EventTaskSuccess, constant.EventTaskFailed, constant.EventTaskTimeout:
		switch eventType {
		case constant.EventTaskSuccess:
			tmplTitleKey = constant.KeyNotifyTemplateTaskSuccessTitle
			tmplTextKey = constant.KeyNotifyTemplateTaskSuccessText
		case constant.EventTaskFailed:
			tmplTitleKey = constant.KeyNotifyTemplateTaskFailedTitle
			tmplTextKey = constant.KeyNotifyTemplateTaskFailedText
		case constant.EventTaskTimeout:
			tmplTitleKey = constant.KeyNotifyTemplateTaskTimeoutTitle
			tmplTextKey = constant.KeyNotifyTemplateTaskTimeoutText
		}

		// 处理输出内容，避免过长
		if output, ok := payload["output"].(string); ok {
			rawOutput = output
			// trimmed := utils.TrimLastRunes(output, 1000)
			// if len(trimmed) < len(output) {
			// 	payload["output"] = trimmed + "\n...(截断)"
			// }
		}

	case constant.EventSystemNotice:
		title, _ = payload["title"].(string)
		text, _ = payload["content"].(string)
	default:
		return "", "", "", "", "", false
	}
	return tmplTitleKey, tmplTextKey, title, text, rawOutput, true
}

// buildMessage 匹配并解析模板内容，提供兜底消息并拼接全局前缀
func (s *NotificationService) buildMessage(eventType string, tmplTitleKey, tmplTextKey, defaultTitle, defaultText, prefix string, payload map[string]interface{}) (title, text string) {
	title = defaultTitle
	text = defaultText

	if tmplTitleKey != "" {
		tmplTitle := s.settingsService.Get(constant.SectionNotify, tmplTitleKey)
		tmplText := s.settingsService.Get(constant.SectionNotify, tmplTextKey)

		if tmplTitle != "" {
			title = s.parseTemplate(tmplTitle, payload)
		}
		if tmplText != "" {
			text = s.parseTemplate(tmplText, payload)
		}

		// 如果模板为空，使用兜底默认逻辑（保持向上兼容）
		if title == "" || text == "" {
			title, text = s.getDefaultMessage(eventType, payload)
		}
	}

	// 添加全局前缀
	if prefix != "" && title != "" {
		title = fmt.Sprintf("%s %s", prefix, title)
	}
	return title, text
}

// handleEvent 处理事件订阅并发送通知
func (s *NotificationService) handleEvent(bindingType string) eventbus.Handler {
	return func(e eventbus.Event) {
		payload, ok := e.Payload.(map[string]interface{})
		if !ok {
			return
		}

		var dataID string
		if id, ok := payload["task_id"].(string); ok {
			dataID = id
		}

		// 获取全局前缀并解析事件数据
		prefix := s.settingsService.Get(constant.SectionNotify, constant.KeyNotifyPrefix)
		tmplTitleKey, tmplTextKey, title, text, rawOutput, ok := s.resolveEvent(e.Type, payload)
		if !ok {
			return
		}

		bindings := s.GetBindingsByEvent(bindingType, e.Type, dataID)
		if len(bindings) == 0 {
			return
		}

		// 收集所有绑定中配置的自定义变量提取规则
		var customRules []models.CustomVarRule
		for _, b := range bindings {
			if b.Extra != "" {
				var extra models.BindingExtra
				if err := json.Unmarshal([]byte(b.Extra), &extra); err == nil && len(extra.CustomVars) > 0 {
					customRules = append(customRules, extra.CustomVars...)
				}
			}
		}

		// 从脚本日志输出和配置规则中提取自定义模板变量，并合并至 payload 供后续模板与过滤器渲染
		customVars := ExtractCustomVars(rawOutput, customRules)
		for k, v := range customVars {
			if _, exists := payload[k]; !exists {
				payload[k] = v
			}
		}

		// 构建最终的通知标题和正文文本
		title, text = s.buildMessage(e.Type, tmplTitleKey, tmplTextKey, title, text, prefix, payload)

		// 失败通知启发式（design/app-update-proposal.md §7）：应用任务输出命中缺失变量特征时追加更新引导
		if e.Type == constant.EventTaskFailed {
			if taskID, ok := payload["task_id"].(string); ok {
				text = s.appendAppEnvHint(taskID, rawOutput, text)
			}
		}

		var cleanLog string
		var strippedLog string
		if rawOutput != "" {
			cleanLog = rawOutput
			strippedLog = stripAnsi(rawOutput)
		}

		channels := s.GetChannels()
		channelMap := make(map[string]NotifyChannel)
		for _, ch := range channels {
			channelMap[ch.ID] = ch
		}

		// 按渠道启用状态和规则级 send_when 条件过滤出实际需要下发的绑定
		type resolvedBinding struct {
			binding models.NotifyBinding
			extra   models.BindingExtra
			channel NotifyChannel
		}
		var activeBindings []resolvedBinding
		for _, binding := range bindings {
			ch, ok := channelMap[binding.WayID]
			if !ok || !ch.Enabled {
				continue
			}
			var extra models.BindingExtra
			if binding.Extra != "" {
				_ = json.Unmarshal([]byte(binding.Extra), &extra)
			}
			if extra.SendWhen != nil && strings.TrimSpace(extra.SendWhen.Regex) != "" {
				field := strings.TrimSpace(extra.SendWhen.Field)
				if field == "" || field == "log" {
					re, err := regexp.Compile(extra.SendWhen.Regex)
					if err != nil {
						logger.Warnf("[Notify] 规则 %s send_when 正则编译失败: %v", binding.RuleID, err)
						continue
					}
					if !re.MatchString(strippedLog) {
						continue
					}
				} else {
					continue
				}
			}
			activeBindings = append(activeBindings, resolvedBinding{
				binding: binding,
				extra:   extra,
				channel: ch,
			})
		}
		if len(activeBindings) == 0 {
			return
		}

		overriddenTitleByFilter := false
		overriddenTextByFilter := false

		// --- 注入全局通知匹配和过滤规则逻辑 ---
		var filters []models.NotifyFilter
		if err := database.DB.Where("enabled = ?", true).Find(&filters).Error; err == nil && len(filters) > 0 {
			for _, filter := range filters {
				// 匹配事件类型 ("all" 或特定事件类型)
				if filter.Event != "all" && filter.Event != e.Type {
					continue
				}

				// 确定要检测的内容字段
				checkStr := ""
				switch filter.MatchField {
				case "content":
					checkStr = text
				case "log":
					checkStr = cleanLog
				default:
					checkStr = title + " " + text + " " + cleanLog
				}

				// 检测关键字匹配
				matched := false
				if filter.IsRegex {
					if matched, _ = regexp.MatchString(filter.Keyword, checkStr); matched {
						matched = true
					}
				} else {
					if strings.Contains(checkStr, filter.Keyword) {
						matched = true
					}
				}

				if matched {
					origTitle := title
					origText := text
					
					if filter.Action == "silent" {
						logger.Infof("[Notify] 规则 %s(%s) 拦截成功，本次通知已静默", filter.Name, filter.ID)
						
						// 保存静默拦截日志
						eventbus.DefaultBus.Publish(eventbus.Event{
							Type: constant.EventSchedulerLog,
							Payload: map[string]interface{}{
								"type": "filter",
								"filter_id": filter.ID,
								"filter_name": filter.Name,
								"action": "silent",
								"title": origTitle,
								"content": fmt.Sprintf("匹配关键字: %s\n动作: 静默拦截(丢弃通知)\n原始正文:\n%s", filter.Keyword, origText),
								"level": constant.LogLevelWarning,
							},
						})
						return // 静默拦截直接返回，不再下发
					} else if filter.Action == "custom" {
						logger.Infof("[Notify] 规则 %s(%s) 匹配成功，已替换为自定义通知内容", filter.Name, filter.ID)
						if filter.CustomTitle != "" {
							title = s.parseTemplate(filter.CustomTitle, payload)
							overriddenTitleByFilter = true
						}
						if filter.CustomText != "" {
							text = s.parseTemplate(filter.CustomText, payload)
							overriddenTextByFilter = true
						}
						
						// 保存替换内容日志
						eventbus.DefaultBus.Publish(eventbus.Event{
							Type: constant.EventSchedulerLog,
							Payload: map[string]interface{}{
								"type": "filter",
								"filter_id": filter.ID,
								"filter_name": filter.Name,
								"action": "custom",
								"title": title,
								"content": fmt.Sprintf("匹配关键字: %s\n动作: 内容修改替换\n原始标题: %s\n原始正文:\n%s\n\n新标题: %s\n新正文:\n%s", filter.Keyword, origTitle, origText, title, text),
								"level": constant.LogLevelInfo,
							},
						})
					}
				}
			}
		}
		// --- 过滤逻辑结束 ---

		for _, item := range activeBindings {
			ch := item.channel
			extra := item.extra

			currentTitle := title
			if !overriddenTitleByFilter && extra.TitleTemplate != "" {
				currentTitle = s.parseTemplate(extra.TitleTemplate, payload)
				if prefix != "" && currentTitle != "" {
					currentTitle = fmt.Sprintf("%s %s", prefix, currentTitle)
				}
			}

			currentText := text
			if !overriddenTextByFilter && extra.ContentTemplate != "" {
				currentText = s.parseTemplate(extra.ContentTemplate, payload)
			}

			// 默认日志限制为 1000
			if extra.LogLimit <= 0 {
				extra.LogLimit = 1000
			}

			// 如果开启了日志推送
			if extra.EnableLog {
				if cleanLog != "" {
					trimmed := utils.TrimLastRunes(cleanLog, extra.LogLimit)
					if len(trimmed) < len(cleanLog) {
						trimmed = "...\n" + trimmed
					}
					currentText += "\n\n[执行日志]\n" + trimmed
				}
			}

			go func(channel NotifyChannel, msgTitle, msgText, msgFormat string) {
				result := s.SendToChannel(channel, &NotifyMessage{Title: msgTitle, Content: msgText, Format: msgFormat})
				if !result.Success {
					logger.Warnf("[Notify] 发送事件 %s 到渠道 %s(%s) 失败: %s", e.Type, channel.Name, channel.Type, result.Error)
				}
			}(ch, currentTitle, currentText, extra.Format)
		}
	}
}

// --- 内部方法 ---

// getChannelsInternal 从 notify_ways 表中读取所有渠道配置
func (s *NotificationService) getChannelsInternal() []NotifyChannel {
	var notifyWays []models.NotifyWay
	database.DB.Find(&notifyWays)

	channels := make([]NotifyChannel, 0, len(notifyWays))
	for _, nw := range notifyWays {
		var config map[string]string
		if err := json.Unmarshal([]byte(nw.Config), &config); err != nil {
			logger.Warnf("[Notify] 解析渠道 %s 配置失败: %v", nw.ID, err)
			continue
		}
		channels = append(channels, NotifyChannel{
			ID:        nw.ID,
			Name:      nw.Name,
			Type:      nw.Type,
			Enabled:   utils.DerefBool(nw.Enabled, true),
			CreatedAt: nw.CreatedAt,
			Config:    config,
		})
	}
	return channels
}

// --------------------------------------------------------------------------
// 失败通知启发式（design/app-update-proposal.md §7，P2）
// 调和窗口期「代码新、清单旧」的运行时失败多源于上游新增必填环境变量：
// 对应用主/子任务的失败通知扫描 stderr 常见缺失变量报错特征，命中则追加更新引导，
// 把静默失败变为有引导的提示（依托任务日志原始输出，无需额外配置）
// --------------------------------------------------------------------------

// missingEnvHintPatterns 缺失环境变量的常见 stderr 报错特征（覆盖 Python / Shell / Node 常见形态）
var missingEnvHintPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bkeyerror\b`),                                     // Python: KeyError: 'XXX'
	regexp.MustCompile(`(?i)\benviron\[`),                                      // Python: os.environ['XXX']
	regexp.MustCompile(`(?i): *parameter (?:null or )?not set`),                // sh: XXX: parameter not set
	regexp.MustCompile(`(?i)\bunbound variable\b`),                             // bash: XXX: unbound variable
	regexp.MustCompile(`(?i)environment variable\s+"?[A-Za-z_][A-Za-z0-9_]*"?\s+(?:is\s+)?(?:not set|missing|required|undefined)`), // Node/Go/通用英文描述
	regexp.MustCompile(`(?i)\bmissing required (?:environment variable|env var|env)\b`),
	regexp.MustCompile(`(?i)环境变量[^。\n]{0,30}(?:未设置|未配置|缺失|不能为空)`), // 中文自述脚本
}

// outputLooksLikeMissingEnv 判断任务输出是否命中缺失环境变量特征
func outputLooksLikeMissingEnv(output string) bool {
	if output == "" {
		return false
	}
	clean := stripAnsi(output)
	for _, re := range missingEnvHintPatterns {
		if re.MatchString(clean) {
			return true
		}
	}
	return false
}

// appendAppEnvHint 应用任务失败通知的启发式追加；非应用任务或未命中特征时原样返回，避免噪声
func (s *NotificationService) appendAppEnvHint(taskID, output, text string) string {
	if taskID == "" || output == "" {
		return text
	}
	// 仅应用主任务与其受控子任务生效
	var task models.Task
	if err := database.DB.Select("type", "source_id").Where("id = ?", taskID).First(&task).Error; err != nil {
		return text
	}
	isAppRelated := false
	switch task.Type {
	case constant.TaskTypeApp:
		isAppRelated = true
	case constant.TaskTypeNormal:
		if task.SourceID != "" {
			var master models.Task
			if err := database.DB.Select("id").Where("id = ? AND type = ?", task.SourceID, constant.TaskTypeApp).First(&master).Error; err == nil {
				isAppRelated = true
			}
		}
	}
	if !isAppRelated || !outputLooksLikeMissingEnv(output) {
		return text
	}
	return text + "\n💡 检测到输出中存在疑似缺少环境变量的报错：可能是上游新增了必填变量，请到调度实体「详情与更新」检查应用更新"
}
