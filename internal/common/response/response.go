package response

import (
	"reflect"

	"github.com/gin-gonic/gin"
)

type Response struct {
	StatusCode int    `json:"status_code"`
	Data       any    `json:"data"`
	Message    string `json:"message,omitempty"`
	Errors     any    `json:"errors,omitempty"`
}

func Write(c *gin.Context, code int, body Response) {
	body.StatusCode = code
	body.Data = emptyList(body.Data)
	c.JSON(code, body)
}

func Fail(c *gin.Context, code int, message string) {
	Write(c, code, Response{Message: message})
}

func Abort(c *gin.Context, code int, message string) {
	c.Abort()
	Fail(c, code, message)
}

func emptyList(data any) any {
	value := reflect.ValueOf(data)
	if value.Kind() == reflect.Slice && value.IsNil() {
		return []any{}
	}
	return data
}
