package server

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/media"
)

func registerMediaRoutes(r *gin.Engine, auth, admin gin.HandlerFunc) {
	databasePath := os.Getenv("DATABASE_PATH")
	if databasePath == "" {
		databasePath = "cmd/data/gorm.db"
	}
	directory := filepath.Join(filepath.Dir(databasePath), "media", "gplx")
	store := media.NewStore(directory)

	// Preserve public image URLs while keeping staged imports private.
	public := r.Group("", func(c *gin.Context) {
		for part := range strings.SplitSeq(c.Param("filepath"), "/") {
			if strings.HasPrefix(part, ".") {
				c.AbortWithStatus(http.StatusNotFound)
				return
			}
		}
		c.Header("X-Content-Type-Options", "nosniff")
	})
	public.Static("/media/gplx", directory)

	adminRoutes := r.Group("/api/v1/admin", auth, admin)
	adminRoutes.GET("/media-archive", func(c *gin.Context) {
		file, err := os.CreateTemp("", "driving-media-export-*.zip")
		if err != nil {
			mediaArchiveError(c, err)
			return
		}
		defer os.Remove(file.Name())
		defer file.Close()

		if err := store.Export(c.Request.Context(), file); err != nil {
			mediaArchiveError(c, err)
			return
		}
		size, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			mediaArchiveError(c, err)
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			mediaArchiveError(c, err)
			return
		}
		c.DataFromReader(http.StatusOK, size, "application/zip", file, map[string]string{
			"Cache-Control":       "no-store",
			"Content-Disposition": `attachment; filename="anh-hoc-lieu.zip"`,
		})
	})

	adminRoutes.POST("/media-archive", func(c *gin.Context) {
		if c.Request.ContentLength > media.MaxZIPBytes {
			mediaArchiveError(c, media.ErrTooLarge)
			return
		}
		file, err := os.CreateTemp("", "driving-media-import-*.zip")
		if err != nil {
			mediaArchiveError(c, err)
			return
		}
		defer os.Remove(file.Name())
		defer file.Close()

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, media.MaxZIPBytes)
		size, err := io.Copy(file, c.Request.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				err = media.ErrTooLarge
			}
			mediaArchiveError(c, err)
			return
		}
		result, err := store.Import(c.Request.Context(), file, size)
		if err != nil {
			mediaArchiveError(c, err)
			return
		}
		status := http.StatusOK
		if result.Added > 0 {
			status = http.StatusCreated
		}
		response.Send(c, status, result)
	})
}

func mediaArchiveError(c *gin.Context, err error) {
	status, message := http.StatusInternalServerError, "Không thể đọc hoặc ghi thư mục ảnh của backend."
	switch {
	case errors.Is(err, media.ErrEmpty):
		status, message = http.StatusNotFound, err.Error()
	case errors.Is(err, media.ErrInvalid):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, media.ErrTooLarge):
		status, message = http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, media.ErrConflict):
		status, message = http.StatusConflict, err.Error()
	default:
		_ = c.Error(err)
	}
	response.Fail(c, status, message)
}
