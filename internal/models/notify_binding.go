package models

import (
	"github.com/engigu/baihu-panel/internal/constant"
)

// NotifyBinding 事件绑定表
type NotifyBinding struct {
	ID        string    `json:"id" gorm:"primaryKey;size:20"`
	Type      string    `json:"type" gorm:"size:20;not null;index"`   // system 或 task
	Event     string    `json:"event" gorm:"size:50;not null;index"`  // 事件类型
	WayID     string    `json:"way_id" gorm:"size:20;not null;index"` // 通知渠道ID
	DataID    string    `json:"data_id" gorm:"size:20;index"`         // 关联ID，系统事件为空，任务事件为任务ID
	Source    string    `json:"source,omitempty" gorm:"size:20;default:'';index"` // 来源标识: ""/"manual" 手工绑定, "app" 应用托管绑定
	AppID     string    `json:"app_id,omitempty" gorm:"size:20;index"`            // 关联主应用 TaskID（source=app 时有效）
	RuleID    string    `json:"rule_id,omitempty" gorm:"size:64;index"`           // 应用规则 ID（source=app 时有效）
	Extra     BigText   `json:"extra"`                                // 额外配置（对应 BindingExtra 结构）
	CreatedAt LocalTime `json:"created_at"`
	UpdatedAt LocalTime `json:"updated_at"`
}

// NotifySendCondition 条件发送规则
type NotifySendCondition struct {
	Field string `json:"field,omitempty" yaml:"field,omitempty"` // 匹配字段，目前支持 log
	Regex string `json:"regex,omitempty" yaml:"regex,omitempty"` // Go RE2 正则表达式
}

// CustomVarRule 从日志中提取自定义变量的规则
type CustomVarRule struct {
	Name    string `json:"name"`              // 变量名，在模板中通过 {{name}} 使用
	Regex   string `json:"regex"`             // 正则表达式，捕获组 $1 将作为变量值（若无捕获组则取整体匹配）
	Default string `json:"default,omitempty"` // 匹配失败时的兜底默认值
}

// BindingExtra 存储在 Extra 字段中的 JSON 配置
type BindingExtra struct {
	EnableLog       bool                 `json:"enable_log"`
	LogLimit        int                  `json:"log_limit"` // 日志字数限制，默认 1000
	Format          string               `json:"format,omitempty"`
	CustomVars      []CustomVarRule      `json:"custom_vars,omitempty"`
	SendWhen        *NotifySendCondition `json:"send_when,omitempty"`
	TitleTemplate   string               `json:"title_template,omitempty"`
	ContentTemplate string               `json:"content_template,omitempty"`
	Variables       []string             `json:"variables,omitempty"`
}

func (NotifyBinding) TableName() string {
	return constant.TablePrefix + "notify_bindings"
}
