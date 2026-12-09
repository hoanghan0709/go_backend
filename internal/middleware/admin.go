package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	auth "github.com/han/go-ecommerce/internal/auth/model"
	"github.com/han/go-ecommerce/internal/common/response"
	"gorm.io/gorm"
)

// Đọc quyền từ DB thay vì tin role do client gửi hoặc role cũ trong JWT.
// Vì vậy thu hồi quyền có hiệu lực ngay với access token còn hạn.
func RequireAdmin(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var user auth.User
		id, exists := c.Get(UserIDContextKey)
		if !exists {
			response.Abort(c, http.StatusUnauthorized, "authentication required")
			return
		}
		if err := db.First(&user, id).Error; err != nil || user.Role != "admin" {
			response.Abort(c, http.StatusForbidden, "admin role required")
			return
		}
		c.Next()
	}
}
