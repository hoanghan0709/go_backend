package delivery

import (
	"crypto/sha256"
	"encoding/hex"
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
		mode := c.Query("mode")
		if mode != "" && mode != "copy" {
			c.JSON(http.StatusBadRequest, gin.H{"message": "Chế độ nhập học liệu không hợp lệ."})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, learning.ArchiveMaxBytes)
		digest := sha256.New()
		var body io.Reader = c.Request.Body
		if mode == "copy" {
			body = io.TeeReader(body, digest)
		}
		decoder := json.NewDecoder(body)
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
		copyDigest := ""
		if mode == "copy" {
			copyDigest = hex.EncodeToString(digest.Sum(nil))
		}
		counts, err := service.ImportArchive(c.Request.Context(), archive, copyDigest)
		if errors.Is(err, learning.ErrArchiveConflict) {
			c.JSON(http.StatusConflict, gin.H{"message": err.Error()})
			return
		}
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		added, skipped := 0, 0
		for table, count := range counts {
			added += count
			skipped += len(archive.Tables[table]) - count
		}
		status := http.StatusOK
		if added > 0 {
			status = http.StatusCreated
		}
		c.JSON(status, gin.H{"data": counts, "skipped": skipped})
	})
}
