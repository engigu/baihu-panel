package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/engigu/baihu-panel/internal/constant"
	"github.com/engigu/baihu-panel/internal/controllers"
	"github.com/engigu/baihu-panel/internal/database"
	"github.com/engigu/baihu-panel/internal/models"
	"github.com/engigu/baihu-panel/internal/services"
	"github.com/engigu/baihu-panel/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestSSOTestRoutesRequireAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	database.DB = db
	if err := db.AutoMigrate(&models.User{}, &models.Setting{}); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	if constant.Secret == "" {
		constant.Secret = "test-secret-key"
	}

	normalUser := models.User{
		ID:           "user_normal_sso",
		Username:     "viewer",
		Role:         constant.DefaultRole,
		TokenVersion: 1,
	}
	if err := database.DB.Create(&normalUser).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	normalToken, err := utils.GenerateToken(normalUser.ID, normalUser.Username, normalUser.TokenVersion, 1, constant.Secret)
	if err != nil {
		t.Fatalf("generate token failed: %v", err)
	}

	settings := services.NewSettingsService()
	ac := controllers.NewAuthController(services.NewUserService(), settings, services.NewLoginLogService())
	r := gin.New()
	apiV1 := r.Group("/api/v1")
	c := &Controllers{
		Auth:   ac,
		Public: controllers.NewPublicController(settings),
	}
	initPublicAPIRoutes(apiV1, c)
	// 只验证认证组路由注册（不依赖其他控制器）
	adminTestGroup := apiV1.Group("")
	adminTestGroup.Use(func(ctx *gin.Context) { ctx.Next() })
	_ = adminTestGroup

	// 验证未登录直接访问公开路由不再存在 /auth/oidc/test 与 /auth/oauth2/test
	for _, ep := range []string{"/api/v1/auth/oidc/test", "/api/v1/auth/oauth2/test"} {
		req := httptest.NewRequest(http.MethodPost, ep, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s should not be registered in public routes, got %d", ep, w.Code)
		}
	}

	// 验证完整 authorized+adminOnly 路由下：未登录 401、普通用户 403
	fullRouter := gin.New()
	fullAPI := fullRouter.Group("/api/v1")
	initAuthorizedAPIRoutes(fullAPI, &Controllers{
		Auth:         ac,
		Public:       controllers.NewPublicController(settings),
		Dashboard:    &controllers.DashboardController{},
		Task:         &controllers.TaskController{},
		Executor:     &controllers.ExecutorController{},
		Env:          &controllers.EnvController{},
		Script:       &controllers.ScriptController{},
		File:         &controllers.FileController{},
		Log:          &controllers.LogController{},
		LogSSE:       &controllers.LogSSEController{},
		Terminal:     &controllers.TerminalController{},
		Settings:     &controllers.SettingsController{},
		Dependency:   &controllers.DependencyController{},
		Agent:        &controllers.AgentController{},
		Mise:         &controllers.MiseController{},
		Notification: &controllers.NotificationController{},
		AppLog:       &controllers.AppLogController{},
		SystemWS:     &controllers.SystemWSController{},
		WebUI:        &controllers.WebUIController{},
		Monitor:      &controllers.MonitorController{},
		Interconnect: &controllers.InterconnectController{},
		Data:         &controllers.DataController{},
		Tag:          &controllers.TagController{},
		App:          &controllers.AppController{},
	})

	for _, ep := range []string{"/api/v1/auth/oidc/test", "/api/v1/auth/oauth2/test"} {
		reqAnon := httptest.NewRequest(http.MethodPost, ep, strings.NewReader(`{}`))
		reqAnon.Header.Set("Content-Type", "application/json")
		wAnon := httptest.NewRecorder()
		fullRouter.ServeHTTP(wAnon, reqAnon)
		if wAnon.Code != http.StatusUnauthorized {
			t.Fatalf("%s unauthenticated expected 401, got %d", ep, wAnon.Code)
		}

		reqNormal := httptest.NewRequest(http.MethodPost, ep, strings.NewReader(`{}`))
		reqNormal.Header.Set("Content-Type", "application/json")
		reqNormal.AddCookie(&http.Cookie{Name: constant.CookieName, Value: normalToken})
		wNormal := httptest.NewRecorder()
		fullRouter.ServeHTTP(wNormal, reqNormal)
		if wNormal.Code != http.StatusForbidden {
			t.Fatalf("%s non-admin expected 403, got %d", ep, wNormal.Code)
		}
	}
}
