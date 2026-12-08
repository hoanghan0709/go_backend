package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	authModel "github.com/han/go-ecommerce/internal/auth/model"
	common "github.com/han/go-ecommerce/internal/common/model"
	"github.com/han/go-ecommerce/internal/token"
	"gorm.io/gorm"
)

const UserIDContextKey = "userID"

func RequireAuth(tokenService *token.Service, db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		authorization := c.GetHeader("Authorization")

		parts := strings.Fields(authorization)
		if len(parts) != 2 ||

			!strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				common.Response{
					StatusCode: http.StatusUnauthorized,
					Message:    "Missing or invalid authorization header",
				},
			)

			return
		}

		claims, err := tokenService.Parse(parts[1])
		if err != nil {
			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				common.Response{
					StatusCode: http.StatusUnauthorized,
					Message:    "Invalid or expired token",
				},
			)
			return
		}

		var active authModel.User
		query := db.WithContext(c.Request.Context())
		blocked := query.Model(&authModel.RevokedAccessToken{}).Select("1").
			Where("token_hash = ?", tokenService.HashRefreshToken(parts[1]))
		err = query.Select("id", "credentials_changed_at").Where("NOT EXISTS (?)", blocked).First(&active, claims.UserID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !credentialsAreCurrent(active, claims)) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, common.Response{StatusCode: http.StatusUnauthorized, Message: "Account or session unavailable"})
			return
		}
		if err != nil {
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, common.Response{StatusCode: http.StatusInternalServerError, Message: "internal server error"})
			return
		}
		c.Set(UserIDContextKey, claims.UserID)
		c.Next()
	}
}

func credentialsAreCurrent(user authModel.User, claims *token.Claims) bool {
	if user.CredentialsChangedAt == nil {
		return true
	}
	if claims.IssuedAtNano != 0 {
		return claims.IssuedAtNano >= user.CredentialsChangedAt.UnixNano()
	}
	return claims.IssuedAt != nil && !claims.IssuedAt.Before(*user.CredentialsChangedAt)
}
