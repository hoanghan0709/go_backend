package account

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/auth/dto"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/learning"
)

func RegisterRoutes(r *gin.Engine, s *Service, auth gin.HandlerFunc) {
	r.POST("/auth/password/forgot", func(c *gin.Context) {
		var in struct {
			Email string `json:"email" binding:"required,email,max=255"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		if err := s.SendChallenge(c.Request.Context(), 0, in.Email, resetPassword); err != nil {
			accountError(c, err)
			return
		}
		response.Send(c, http.StatusAccepted, nil)
	})
	r.POST("/auth/password/reset", func(c *gin.Context) {
		var in struct {
			Token    string `json:"token" binding:"required,len=43"`
			Password string `json:"new_password" binding:"required,min=8,max=72"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		if err := s.ConsumeChallenge(c.Request.Context(), resetPassword, in.Token, in.Password, 0); err != nil {
			accountError(c, err)
			return
		}
		c.Status(204)
	})
	secured := r.Group("/auth", auth)
	secured.POST("/email/verification", func(c *gin.Context) {
		if err := s.SendChallenge(c.Request.Context(), httpapi.User(c), "", verifyEmail); err != nil {
			accountError(c, err)
			return
		}
		response.Send(c, http.StatusAccepted, nil)
	})
	secured.POST("/email/verify", func(c *gin.Context) {
		var in struct {
			Token string `json:"token" binding:"required,len=43"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		if err := s.ConsumeChallenge(c.Request.Context(), verifyEmail, in.Token, "", httpapi.User(c)); err != nil {
			accountError(c, err)
			return
		}
		c.Status(204)
	})
	secured.POST("/password/change", func(c *gin.Context) {
		var in struct {
			Current string `json:"current_password" binding:"required,max=72"`
			New     string `json:"new_password" binding:"required,min=8,max=72"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		if err := s.ChangePassword(c.Request.Context(), httpapi.User(c), in.Current, in.New); err != nil {
			accountError(c, err)
			return
		}
		c.Status(204)
	})
	secured.POST("/logout", func(c *gin.Context) {
		var in dto.RefreshTokenRequest
		if !httpapi.Bind(c, &in) {
			return
		}
		bearer := strings.Fields(c.GetHeader("Authorization"))[1]
		if err := s.Logout(c.Request.Context(), httpapi.User(c), in.RefreshToken, bearer); err != nil {
			accountError(c, err)
			return
		}
		c.Status(204)
	})
	me := r.Group("/api/v1/me", auth)
	me.PATCH("", func(c *gin.Context) {
		var in struct {
			Name   *string `json:"name" binding:"omitempty,min=2,max=100"`
			Avatar *string `json:"avatar_url" binding:"omitempty,max=2048"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		if (in.Name == nil && in.Avatar == nil) || (in.Name != nil && len([]rune(strings.TrimSpace(*in.Name))) < 2) {
			httpapi.Error(c, learning.Invalid("name or avatar_url is required; name must contain at least two characters"))
			return
		}
		if in.Avatar != nil && *in.Avatar != "" {
			avatar, err := url.Parse(*in.Avatar)
			if err != nil || avatar.Scheme != "https" || avatar.Hostname() == "" || avatar.User != nil {
				httpapi.Error(c, learning.Invalid("avatar_url must be an HTTPS URL"))
				return
			}
		}
		user, err := s.UpdateProfile(c.Request.Context(), httpapi.User(c), in.Name, in.Avatar)
		if err != nil {
			accountError(c, err)
			return
		}
		response.Send(c, 200, dto.ToUserResponse(&user))
	})
	me.DELETE("", func(c *gin.Context) {
		var in struct {
			Password string `json:"password" binding:"required,max=72"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		if err := s.Delete(c.Request.Context(), httpapi.User(c), in.Password); err != nil {
			accountError(c, err)
			return
		}
		c.Status(204)
	})
}

func accountError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errCredentials):
		response.Fail(c, 403, errCredentials.Error())
	case errors.Is(err, errChallenge):
		response.Fail(c, 400, errChallenge.Error())
	case errors.Is(err, errMailUnavailable):
		response.Fail(c, 503, errMailUnavailable.Error())
	default:
		httpapi.Error(c, err)
	}
}
