package delivery

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/learning"
)

func registerArchiveRoutes(admin *gin.RouterGroup, service *learning.Service) {
	admin.GET("/learning-archive", func(c *gin.Context) {
		archive, err := service.ExportArchive(c.Request.Context())
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		encoded, err := json.Marshal(archive)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		if len(encoded) > learning.ArchiveMaxBytes {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"message": "Bản sao vượt quá 64 MiB. Hãy dùng công cụ dòng lệnh."})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Disposition", `attachment; filename="hoc-lieu.json"`)
		c.Data(http.StatusOK, "application/json; charset=utf-8", encoded)
	})
	admin.POST("/learning-archive", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, learning.ArchiveMaxBytes)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		var archive learning.Archive
		err := decoder.Decode(&archive)
		if err == nil {
			err = decoder.Decode(new(json.RawMessage))
			if errors.Is(err, io.EOF) {
				err = nil
			} else if err == nil {
				err = errors.New("unexpected data after archive")
			}
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"message": "Tệp vượt quá 64 MiB."})
			} else {
				c.JSON(http.StatusBadRequest, gin.H{"message": "Tệp JSON học liệu không hợp lệ."})
			}
			return
		}
		counts, err := service.ImportArchive(c.Request.Context(), archive)
		if errors.Is(err, learning.ErrArchiveTargetNotEmpty) {
			c.JSON(http.StatusConflict, gin.H{"message": "Cơ sở dữ liệu đích đã có học liệu. Chỉ có thể nhập vào các bảng học liệu còn trống."})
			return
		}
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": counts})
	})
}
