package response

import "github.com/gin-gonic/gin"

func Send(c *gin.Context, code int, data any) {
	Write(c, code, Response{Data: data})
}

// WithMeta keeps pagination and operation metadata next to the data field.
func WithMeta(c *gin.Context, code int, data any, metadata gin.H) {
	body := make(gin.H, len(metadata)+2)
	for key, value := range metadata {
		body[key] = value
	}
	body["status_code"] = code
	body["data"] = emptyList(data)
	c.JSON(code, body)
}
