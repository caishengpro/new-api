package router

import (
	"net/http"

	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
)

func registerSupplierRoutes(apiRouter *gin.RouterGroup) {
	supplierRoute := apiRouter.Group("/supplier")
	supplierRoute.Use(middleware.SupplierPortalAuth())
	{
		supplierRoute.GET("/config", controller.GetSupplierConfig)
		supplierRoute.GET("/stats", controller.GetSupplierStats)
		supplierRoute.POST("/accounts", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("supplier-onboarding"), controller.CreateSupplierAccount)
		supplierRoute.PATCH("/accounts/:id", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("supplier-onboarding"), controller.UpdateSupplierAccount)
		supplierRoute.GET("/accounts", controller.ListSupplierAccounts)
		supplierRoute.GET("/accounts/:id", controller.GetSupplierAccount)
		supplierRoute.DELETE("/accounts/:id", controller.DeleteSupplierAccount)
		supplierRoute.POST("/import/api-keys", controller.ImportSupplierAccounts)
		supplierRoute.POST("/import/batches", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("supplier-onboarding"), controller.ImportSupplierBatches)
		supplierRoute.GET("/import/batches", controller.ListSupplierBatches)
		supplierRoute.POST("/oauth/start", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("supplier-onboarding"), controller.StartSupplierOAuth)
		supplierRoute.POST("/oauth/complete", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("supplier-onboarding"), controller.CompleteSupplierOAuth)
		supplierRoute.GET("/tokens", controller.ListSupplierTokens)
		supplierRoute.POST("/tokens", middleware.CriticalRateLimit(), controller.CreateSupplierToken)
		supplierRoute.DELETE("/tokens/:id", controller.DeleteSupplierToken)
	}

	adminRoute := apiRouter.Group("/admin/supplier")
	adminRoute.Use(middleware.SupplierAdminAuth())
	{
		handlePermissionRoute(adminRoute, http.MethodGet, "/accounts", authz.SupplierRead, controller.AdminListSupplierAccounts)
		handlePermissionRoute(adminRoute, http.MethodPost, "/accounts/:id/review", authz.SupplierReview, controller.AdminReviewSupplierAccount)
		handlePermissionRoute(adminRoute, http.MethodPost, "/accounts/:id/bind", authz.SupplierBind, controller.AdminBindSupplierAccount)
		handlePermissionRoute(adminRoute, http.MethodDelete, "/accounts/:id/bind", authz.SupplierBind, controller.AdminUnbindSupplierAccount)
	}
}

func registerSupplierPortalAuthRoutes(apiRouter *gin.RouterGroup) {
	authRoute := apiRouter.Group("/supplier-portal/auth")
	{
		authRoute.POST("/login", middleware.DisableCache(), middleware.CriticalRateLimit(), middleware.TurnstileCheck(), middleware.AnonymousRequestBodyLimit(), controller.SupplierPortalLogin)
		authRoute.POST("/login/verify", middleware.DisableCache(), middleware.CriticalRateLimit(), middleware.AnonymousRequestBodyLimit(), controller.SupplierPortalVerifyLogin)
		authRoute.POST("/refresh", middleware.SessionCookieOriginGuard(), middleware.DisableCache(), middleware.CriticalRateLimit(), controller.SupplierPortalRefresh)
		authRoute.POST("/logout", middleware.SessionCookieOriginGuard(), middleware.DisableCache(), middleware.CriticalRateLimit(), controller.SupplierPortalLogout)
	}
}
