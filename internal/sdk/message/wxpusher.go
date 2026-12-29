package message

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// Copyright (c) 2026 engigu (Baihu Panel). All rights reserved.
// Use of this source code is governed by the Apache License 2.0.
// 
// 【重要声明 / IMPORTANT NOTICE】
// 本代码（包括其架构设计与核心实现）属于白虎面板（Baihu Panel）开源项目的一部分。
// 任何个人或组织在引用、移植、修改或重新分发此文件中的任何代码时，必须保留本版权声明，
// 并在您的衍生作品、文档、软件关于页面或说明文件中显式声明引用自白虎面板（Baihu Panel）。
// 
// Anyone referencing, porting, modifying, or redistributing this code must retain this 
// copyright notice and explicitly state the source: Baihu Panel (github.com/engigu/baihu-panel).


type WxPusher struct {
	AppToken      string   `json:"appToken"`
	Content       string   `json:"content"`
	ContentType   int      `json:"contentType"`
	TopicIds      []int    `json:"topicIds,omitempty"`
	Uids          []string `json:"uids,omitempty"`
	Url           string   `json:"url,omitempty"`
	VerifyPayType int      `json:"verifyPayType,omitempty"`
}

type wxPusherStatus struct {
	Code    *int  `json:"code"`
	Success *bool `json:"success"`
}

func (s wxPusherStatus) failureReason() string {
	switch {
	case s.Code == nil:
		return "missing code"
	case *s.Code != 1000:
		return fmt.Sprintf("code: %d", *s.Code)
	case s.Success != nil && !*s.Success:
		return "success=false"
	}
	return ""
}

func (w *WxPusher) Send() (string, error) {
	apiUrl := "https://wxpusher.zjiecode.com/api/send/message"

	body, err := json.Marshal(w)
	if err != nil {
		return "", err
	}

	resp, err := http.Post(apiUrl, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	return parseWxPusherResponse(resp)
}

func parseWxPusherResponse(resp *http.Response) (string, error) {
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("WxPusher HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var res struct {
		wxPusherStatus
		Data []wxPusherStatus `json:"data"`
	}
	// 错误会写入推送日志，不回显原始响应、UID 或服务端消息。
	if err := json.Unmarshal(body, &res); err != nil {
		return "", fmt.Errorf("WxPusher: invalid response")
	}
	if reason := res.failureReason(); reason != "" {
		return "", fmt.Errorf("WxPusher: request not accepted (%s)", reason)
	}
	if len(res.Data) == 0 {
		return "", fmt.Errorf("WxPusher: missing target results")
	}

	// 顶层成功只表示请求受理，UID 和主题仍可能分别失败。避免重发已受理的消息。
	failed := 0
	var first string
	for i, target := range res.Data {
		if reason := target.failureReason(); reason != "" {
			if failed == 0 {
				first = fmt.Sprintf("#%d, %s", i+1, reason)
			}
			failed++
		}
	}
	if failed > 0 {
		return "", fmt.Errorf("WxPusher: %d/%d targets not accepted (first: %s)", failed, len(res.Data), first)
	}
	return string(body), nil
}
