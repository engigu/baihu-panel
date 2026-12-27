package middleware

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/engigu/baihu-panel/internal/constant"
	"github.com/engigu/baihu-panel/internal/database"
	"github.com/engigu/baihu-panel/internal/models"
	"github.com/engigu/baihu-panel/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupTravelProxyTestDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	database.DB = db
	if err := db.AutoMigrate(&models.User{}, &models.InterconnectNode{}); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	if constant.Secret == "" {
		constant.Secret = "test-secret-key"
	}
}

func TestTravelProxyMiddlewareAuthAndCSRF(t *testing.T) {
	setupTravelProxyTestDB(t)

	var childHitCount atomic.Int32
	var receivedAuth atomic.Value
	childSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		childHitCount.Add(1)
		receivedAuth.Store(r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer childSrv.Close()

	node := models.InterconnectNode{
		ID:    "node_test_001",
		Name:  "child-node",
		URL:   childSrv.URL,
		Token: "child-secret-token",
	}
	if err := database.DB.Create(&node).Error; err != nil {
		t.Fatalf("create node failed: %v", err)
	}

	adminUser := models.User{
		ID:           "user_admin_1",
		Username:     "admin",
		Role:         constant.AdminRole,
		TokenVersion: 2,
	}
	normalUser := models.User{
		ID:           "user_normal_1",
		Username:     "viewer",
		Role:         constant.DefaultRole,
		TokenVersion: 1,
	}
	if err := database.DB.Create(&adminUser).Error; err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	if err := database.DB.Create(&normalUser).Error; err != nil {
		t.Fatalf("create normal user failed: %v", err)
	}

	r := gin.New()
	r.Use(TravelProxyMiddleware())
	r.Any("/api/v1/tasks", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"host": "main"})
	})

	// 1. 未登录携带节点 Cookie：必须拦截，禁止代理到子节点
	reqAnon := httptest.NewRequest(http.MethodGet, "/api/v1/tasks", nil)
	reqAnon.AddCookie(&http.Cookie{Name: constant.CookieActiveInterconnectNodeID, Value: node.ID})
	wAnon := httptest.NewRecorder()
	r.ServeHTTP(wAnon, reqAnon)
	if wAnon.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request expected 401, got %d", wAnon.Code)
	}
	if childHitCount.Load() != 0 {
		t.Fatalf("child node must not be hit by unauthenticated request")
	}

	// 2. 普通非管理员用户携带节点 Cookie：必须返回 403，禁止代理到子节点
	normalToken, err := utils.GenerateToken(normalUser.ID, normalUser.Username, normalUser.TokenVersion, 1, constant.Secret)
	if err != nil {
		t.Fatalf("generate normal token failed: %v", err)
	}
	reqNormal := httptest.NewRequest(http.MethodGet, "/api/v1/tasks", nil)
	reqNormal.AddCookie(&http.Cookie{Name: constant.CookieName, Value: normalToken})
	reqNormal.AddCookie(&http.Cookie{Name: constant.CookieActiveInterconnectNodeID, Value: node.ID})
	wNormal := httptest.NewRecorder()
	r.ServeHTTP(wNormal, reqNormal)
	if wNormal.Code != http.StatusForbidden {
		t.Fatalf("non-admin request expected 403, got %d", wNormal.Code)
	}
	if childHitCount.Load() != 0 {
		t.Fatalf("child node must not be hit by non-admin request")
	}

	// 3. 管理员旧版 TokenVersion 会话：必须返回 401，禁止代理到子节点
	staleToken, err := utils.GenerateToken(adminUser.ID, adminUser.Username, 1, 1, constant.Secret)
	if err != nil {
		t.Fatalf("generate stale token failed: %v", err)
	}
	reqStale := httptest.NewRequest(http.MethodGet, "/api/v1/tasks", nil)
	reqStale.AddCookie(&http.Cookie{Name: constant.CookieName, Value: staleToken})
	reqStale.AddCookie(&http.Cookie{Name: constant.CookieActiveInterconnectNodeID, Value: node.ID})
	wStale := httptest.NewRecorder()
	r.ServeHTTP(wStale, reqStale)
	if wStale.Code != http.StatusUnauthorized {
		t.Fatalf("stale admin token expected 401, got %d", wStale.Code)
	}
	if childHitCount.Load() != 0 {
		t.Fatalf("child node must not be hit by stale admin session")
	}

	// 4. 管理员有效会话但携带跨站 Origin 的 POST 请求：必须返回 403 CSRF 拦截
	gin.SetMode(gin.ReleaseMode)
	defer gin.SetMode(gin.TestMode)
	adminToken, err := utils.GenerateToken(adminUser.ID, adminUser.Username, adminUser.TokenVersion, 1, constant.Secret)
	if err != nil {
		t.Fatalf("generate admin token failed: %v", err)
	}
	reqCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", nil)
	reqCSRF.Host = "panel.local"
	reqCSRF.Header.Set("Origin", "https://evil.example")
	reqCSRF.AddCookie(&http.Cookie{Name: constant.CookieName, Value: adminToken})
	reqCSRF.AddCookie(&http.Cookie{Name: constant.CookieActiveInterconnectNodeID, Value: node.ID})
	wCSRF := httptest.NewRecorder()
	r.ServeHTTP(wCSRF, reqCSRF)
	if wCSRF.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST expected 403, got %d", wCSRF.Code)
	}
	if childHitCount.Load() != 0 {
		t.Fatalf("child node must not be hit on CSRF failure")
	}

	// 5. 合法管理员会话：允许正常代理并携带子节点 Token
	reqValid := httptest.NewRequest(http.MethodGet, "/api/v1/tasks", nil)
	reqValid.AddCookie(&http.Cookie{Name: constant.CookieName, Value: adminToken})
	reqValid.AddCookie(&http.Cookie{Name: constant.CookieActiveInterconnectNodeID, Value: node.ID})
	wValid := httptest.NewRecorder()
	r.ServeHTTP(wValid, reqValid)
	if wValid.Code != http.StatusOK {
		t.Fatalf("valid admin request expected 200, got %d (%s)", wValid.Code, wValid.Body.String())
	}
	if childHitCount.Load() != 1 {
		t.Fatalf("expected child node to be hit once, got %d", childHitCount.Load())
	}
	if gotAuth, _ := receivedAuth.Load().(string); gotAuth != "Bearer child-secret-token" {
		t.Fatalf("expected Bearer child-secret-token, got %q", gotAuth)
	}
}
