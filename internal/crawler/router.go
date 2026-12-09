package crawler

import (
	"context"
	"errors"
	"net"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
)

func RegisterRoutes(r *gin.Engine, s *Service, auth, admin gin.HandlerFunc) {
	r.POST("/api/v1/admin/questions/crawl", auth, admin, func(c *gin.Context) {
		// Một thao tác cố định: không có body/query, không có URL do client điều khiển.
		if c.Request.URL.RawQuery != "" || c.Request.ContentLength > 0 || len(c.Request.TransferEncoding) > 0 {
			response.Fail(c, 400, "this endpoint accepts no query parameters or request body")
			return
		}
		result, err := s.Crawl(c.Request.Context())
		if err == nil {
			response.Send(c, 200, result)
			return
		}
		var networkError net.Error
		switch {
		case errors.Is(err, ErrBusy):
			response.Fail(c, 409, err.Error())
		case errors.Is(err, ErrCooldown):
			c.Header("Retry-After", "60")
			response.Fail(c, 429, err.Error())
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout()):
			response.Fail(c, 504, "crawl timed out; no partial import was committed")
		case errors.Is(err, ErrUpstream):
			response.Fail(c, 502, err.Error())
		default:
			httpapi.Error(c, err)
		}
	})
}
