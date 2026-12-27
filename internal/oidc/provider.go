package oidc

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	coreos_oidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/engigu/baihu-panel/internal/constant"
	"golang.org/x/oauth2"
)

// ProviderCache 缓存发现文档与 JWKS，避免每次登录都远程拉取
type ProviderCache struct {
	mu       sync.Mutex
	issuer   string
	clientID string
	provider *coreos_oidc.Provider
	verifier *coreos_oidc.IDTokenVerifier
}

var globalCache = &ProviderCache{}

// validateSSOURL 校验 SSO 端点 URL，允许内网自建 IdP，但拦截非 http/https 协议与云元数据/链路本地地址
func validateSSOURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("无效的地址: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("不支持的协议: %s", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("主机名不能为空")
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := checkSSOIP(ip); err != nil {
			return err
		}
	}
	return nil
}

func checkSSOIP(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("无效的 IP 地址")
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsUnspecified() || (len(ip) == net.IPv4len && ip[0] == 0) {
		return fmt.Errorf("禁止访问未指定地址")
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || strings.EqualFold(ip.String(), "fd00:ec2::254") {
		return fmt.Errorf("禁止访问链路本地或云元数据地址")
	}
	if ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("禁止访问组播地址")
	}
	return nil
}

// NewSSOHTTPClient 创建统一的 SSO HTTP 客户端（支持私有自签名证书与内网代理环境）
func NewSSOHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // 兼容自建与私有部署环境的自签名证书与内网 IP
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if ip := net.ParseIP(host); ip != nil {
				if err := checkSSOIP(ip); err != nil {
					return nil, err
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("无法解析主机地址: %s", host)
			}
			for _, entry := range ips {
				if err := checkSSOIP(entry.IP); err != nil {
					return nil, err
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("重定向次数过多")
			}
			if err := validateSSOURL(req.URL.String()); err != nil {
				return fmt.Errorf("重定向地址被拦截: %w", err)
			}
			return nil
		},
	}
}

// GetProviderFor 返回可用的 verifier 与 oauth2.Config（动态组装避免脏缓存）
func GetProviderFor(ctx context.Context, cfg *Config) (*coreos_oidc.IDTokenVerifier, *oauth2.Config, error) {
	if cfg == nil {
		return nil, nil, fmt.Errorf("配置不能为空")
	}

	// 通用 OAuth 2.0 模式：直接构建标准 oauth2.Config，不需要 OIDC Provider 与 JWKS 验签器
	if cfg.Type == constant.SSOTypeOAuth2 {
		oauthCfg := &oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			Endpoint: oauth2.Endpoint{
				AuthURL:  cfg.AuthURL,
				TokenURL: cfg.TokenURL,
			},
			RedirectURL: cfg.RedirectURL,
			Scopes:      cfg.Scopes,
		}
		return nil, oauthCfg, nil
	}

	var provider *coreos_oidc.Provider
	var verifier *coreos_oidc.IDTokenVerifier

	globalCache.mu.Lock()
	if globalCache.provider != nil && globalCache.issuer == cfg.Issuer && globalCache.clientID == cfg.ClientID {
		provider = globalCache.provider
		verifier = globalCache.verifier
		globalCache.mu.Unlock()
	} else {
		globalCache.mu.Unlock()

		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()

		httpClient := NewSSOHTTPClient()
		reqCtx = coreos_oidc.ClientContext(reqCtx, httpClient)
		reqCtx = context.WithValue(reqCtx, oauth2.HTTPClient, httpClient)

		// 优先使用 InsecureIssuerURLContext 允许用户输入的 Issuer 与发现文档宽松匹配
		issuerCtx := coreos_oidc.InsecureIssuerURLContext(reqCtx, cfg.Issuer)

		p, err := coreos_oidc.NewProvider(issuerCtx, cfg.Issuer)
		if err != nil {
			// 若因末尾斜杠不一致（例如发现文档定义了尾部斜杠），自动切换斜杠重试
			altIssuer := strings.TrimRight(cfg.Issuer, "/")
			if altIssuer == cfg.Issuer {
				altIssuer = cfg.Issuer + "/"
			}
			altCtx := coreos_oidc.InsecureIssuerURLContext(reqCtx, altIssuer)
			if p2, err2 := coreos_oidc.NewProvider(altCtx, altIssuer); err2 == nil {
				p = p2
				err = nil
			}
		}
		if err != nil {
			return nil, nil, err
		}

		provider = p
		verifier = p.Verifier(&coreos_oidc.Config{ClientID: cfg.ClientID})

		globalCache.mu.Lock()
		globalCache.provider = provider
		globalCache.verifier = verifier
		globalCache.issuer = cfg.Issuer
		globalCache.clientID = cfg.ClientID
		globalCache.mu.Unlock()
	}

	// 始终根据当前请求动态构造 oauth2.Config（保证多域名/反代/更换密钥时 100% 精确生效）
	oauthCfg := &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  cfg.RedirectURL,
		Scopes:       cfg.Scopes,
	}

	return verifier, oauthCfg, nil
}

// TestRequest 连通性测试请求参数
type TestRequest struct {
	Type        string `json:"type"`
	Issuer      string `json:"issuer"`
	AuthURL     string `json:"oauth2_auth_url"`
	TokenURL    string `json:"oauth2_token_url"`
	UserinfoURL string `json:"oauth2_userinfo_url"`
}

// TestResult 连通性测试返回结果
type TestResult struct {
	Message   string         `json:"message"`
	Endpoints *oauth2.Endpoint `json:"endpoints,omitempty"`
	Claims    map[string]any `json:"claims,omitempty"`
}

// TestConnection 测试端点连通性（支持 OIDC 发现文档嗅探与通用 OAuth 2.0 端点网络探测）
func TestConnection(ctx context.Context, req TestRequest) (*TestResult, error) {
	httpClient := NewSSOHTTPClient()

	if req.Type == constant.SSOTypeOAuth2 || req.AuthURL != "" {
		endpoints := map[string]string{
			"授权端点": req.AuthURL,
			"令牌端点": req.TokenURL,
			"用户信息": req.UserinfoURL,
		}
		for name, rawURL := range endpoints {
			u := strings.TrimSpace(rawURL)
			if u == "" {
				return nil, fmt.Errorf("%s 不能为空", name)
			}
			if err := validateSSOURL(u); err != nil {
				return nil, fmt.Errorf("%s 地址非法: %w", name, err)
			}
			reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			reqObj, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
			if err != nil {
				cancel()
				return nil, fmt.Errorf("%s 地址非法: %w", name, err)
			}
			reqObj.Header.Set("User-Agent", "Baihu-Panel-SSO/1.0")
			resp, err := httpClient.Do(reqObj)
			cancel()
			if err != nil {
				return nil, fmt.Errorf("%s 无法连接: %w", name, err)
			}
			resp.Body.Close()
		}
		return &TestResult{
			Message: "OAuth 2.0 端点网络连通性测试通过",
		}, nil
	}

	// OIDC 模式
	issuer := NormalizeIssuer(req.Issuer)
	if issuer == "" {
		return nil, fmt.Errorf("Issuer（发现文档地址）不能为空")
	}
	if err := validateSSOURL(issuer); err != nil {
		return nil, fmt.Errorf("Issuer 地址非法: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	reqCtx = coreos_oidc.ClientContext(reqCtx, httpClient)
	reqCtx = coreos_oidc.InsecureIssuerURLContext(reqCtx, issuer)

	provider, err := coreos_oidc.NewProvider(reqCtx, issuer)
	if err != nil {
		altIssuer := strings.TrimRight(issuer, "/")
		if altIssuer == issuer {
			altIssuer = issuer + "/"
		}
		altCtx := coreos_oidc.InsecureIssuerURLContext(reqCtx, altIssuer)
		if p2, err2 := coreos_oidc.NewProvider(altCtx, altIssuer); err2 == nil {
			provider = p2
			err = nil
		}
	}
	if err != nil {
		errDetail := err.Error()
		if strings.Contains(errDetail, "404") && strings.Contains(errDetail, "API endpoint not found") {
			return nil, fmt.Errorf("连接提供方失败 (404 Not Found)。当前身份系统（如 Pocket ID）端点未响应发现文档。请检查：1. Issuer 只需填写根域名（如 https://id.example.com，不可包含 /.well-known 等后缀）；2. 确保反向代理已将 /.well-known 转发至认证容器；或建议直接切换为【通用 OAuth 2.0】模式手动配置端点。原始错误: %s", errDetail)
		}
		return nil, fmt.Errorf("连接提供方失败: %s", errDetail)
	}

	claims := map[string]any{}
	_ = provider.Claims(&claims)
	ep := provider.Endpoint()

	return &TestResult{
		Message:   "发现文档解析成功，OIDC 通道连通正常",
		Endpoints: &ep,
		Claims:    claims,
	}, nil
}
