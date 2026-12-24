package message

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultNotifyTimeout   = 15 * time.Second
	maxNotifyResponseBytes = 64 * 1024
	maxNotifyRedirects     = 5
)

// ValidateNotifyURL 校验通知目标 URL 的协议与目标地址合法性。
// 默认拦截非 http/https 协议、云元数据/链路本地地址、未指定地址及组播地址；
// 设置 BH_BLOCK_INTRANET_NOTIFY=true 时，额外拦截环回地址与私有内网网段。
func ValidateNotifyURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("unsupported url scheme: %s", u.Scheme)
	}

	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("url host is empty")
	}

	if ip := net.ParseIP(host); ip != nil {
		if err := checkNotifyIP(ip); err != nil {
			return nil, err
		}
	}

	return u, nil
}

// blockIntranetNotify 判断是否开启了严禁内网推送模式。
func blockIntranetNotify() bool {
	val := strings.TrimSpace(strings.ToLower(os.Getenv("BH_BLOCK_INTRANET_NOTIFY")))
	return val == "1" || val == "true" || val == "yes"
}

// checkNotifyIP 校验目标 IP 是否允许作为通知推送目标。
func checkNotifyIP(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("empty ip address")
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}

	if ip.IsUnspecified() || (len(ip) == net.IPv4len && ip[0] == 0) {
		return fmt.Errorf("blocked unspecified ip address")
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return fmt.Errorf("blocked link-local or metadata ip address")
	}
	if ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("blocked multicast ip address")
	}
	// AWS IMDSv2 IPv6 等保留元数据地址段 (fd00:ec2::254)
	if strings.EqualFold(ip.String(), "fd00:ec2::254") {
		return fmt.Errorf("blocked cloud metadata ip address")
	}

	if blockIntranetNotify() {
		if ip.IsLoopback() || ip.IsPrivate() {
			return fmt.Errorf("blocked intranet ip address")
		}
	}

	return nil
}

// NewSafeHTTPClient 构造带超时、IP 安全校验及重定向校验的 HTTP 客户端。
func NewSafeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultNotifyTimeout
	}

	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return safeDialContext(ctx, dialer, network, addr)
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxNotifyRedirects {
				return fmt.Errorf("stopped after %d redirects", maxNotifyRedirects)
			}
			if _, err := ValidateNotifyURL(req.URL.String()); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
}

// safeDialContext 在建立连接前解析 DNS 并校验真实目标 IP，直接连接已校验的 IP 以避免 DNS Rebinding。
func safeDialContext(ctx context.Context, dialer *net.Dialer, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	if ip := net.ParseIP(host); ip != nil {
		if err := checkNotifyIP(ip); err != nil {
			return nil, err
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no ip found for host: %s", host)
	}

	var firstValid net.IP
	for _, entry := range ips {
		if err := checkNotifyIP(entry.IP); err != nil {
			return nil, err
		}
		if firstValid == nil {
			firstValid = entry.IP
		}
	}

	return dialer.DialContext(ctx, network, net.JoinHostPort(firstValid.String(), port))
}

// readLimitedBody 限制单次响应体读取上限，防止超大响应导致内存耗尽。
func readLimitedBody(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxNotifyResponseBytes))
}
