package message

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"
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


type Ntfy struct {
	Url      string
	Topic    string
	Priority string
	Icon     string
	Token    string
	Username string
	Password string
	Actions  string
}

func encodeRFC2047(text string) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	return fmt.Sprintf("=?utf-8?B?%s?=", encoded)
}

func (n *Ntfy) Request(title, content string) ([]byte, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(n.Url), "/")
	if baseURL == "" {
		baseURL = "https://ntfy.sh"
	}
	targetURL := fmt.Sprintf("%s/%s", baseURL, strings.TrimLeft(n.Topic, "/"))
	if _, err := ValidateNotifyURL(targetURL); err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", targetURL, bytes.NewBufferString(content))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Title", encodeRFC2047(title))
	priority := n.Priority
	if priority == "" {
		priority = "3"
	}
	req.Header.Set("Priority", priority)
	if n.Icon != "" {
		req.Header.Set("Icon", n.Icon)
	}
	if n.Actions != "" {
		req.Header.Set("Actions", encodeRFC2047(n.Actions))
	}

	if n.Token != "" {
		req.Header.Set("Authorization", "Bearer "+n.Token)
	} else if n.Username != "" && n.Password != "" {
		authStr := n.Username + ":" + n.Password
		encodedAuth := base64.StdEncoding.EncodeToString([]byte(authStr))
		req.Header.Set("Authorization", "Basic "+encodedAuth)
	}

	// 显式超时与安全校验：避免默认 http.Client 无超时或 SSRF 风险
	client := NewSafeHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ntfy response error (status %d)", resp.StatusCode)
	}

	return body, nil
}
