package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/learning"
	"gorm.io/gorm"
)

func Error(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "internal server error"
	if errors.Is(err, gorm.ErrRecordNotFound) {
		status = 404
		message = "not found"
	} else if errors.Is(err, learning.ErrInvalid) {
		status = 400
		message = err.Error()
	}
	if status == 500 {
		_ = c.Error(err)
	} // Ghi lỗi nội bộ vào Gin, không lộ SQL ra client.
	response.Fail(c, status, message)
}
func ID(c *gin.Context, name string) (uint, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 32)
	if err != nil || id == 0 {
		response.Fail(c, 400, name+" must be a positive integer")
		return 0, false
	}
	return uint(id), true
}
func User(c *gin.Context) uint { return c.MustGet("userID").(uint) }
func Bind(c *gin.Context, out interface{}) bool {
	// Giới hạn import/request để tránh một body quá lớn giữ bộ nhớ của server.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 5<<20)
	if err := c.ShouldBindJSON(out); err != nil {
		BindingError(c, out, err)
		return false
	}
	return true
}
func Filter(c *gin.Context) (learning.Filter, bool) {
	f := learning.Filter{License: c.Query("license_type"), Search: c.Query("search"), Status: c.Query("status"), CategoryType: c.Query("category_type"), SignType: c.Query("sign_type")}
	if f.Status != "" && f.Status != "DOING" && f.Status != "COMPLETED" && f.Status != "TIMEOUT" && f.Status != "CANCELLED" {
		response.Fail(c, 400, "invalid status")
		return f, false
	}
	if f.CategoryType != "" && !learning.ValidCategoryType(f.CategoryType) {
		response.Fail(c, 400, "invalid category_type")
		return f, false
	}
	if f.SignType != "" && !learning.ValidSignType(f.SignType) {
		response.Fail(c, 400, "invalid sign_type")
		return f, false
	}
	if raw := c.Query("published"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			response.Fail(c, 400, "published must be boolean")
			return f, false
		}
		f.Published = &v
	}
	if f.License != "" && !learning.ValidLicense(f.License) {
		response.Fail(c, 400, "invalid license_type")
		return f, false
	}
	for _, name := range []string{"page", "limit", "category_id", "road_sign_id"} {
		raw := c.Query(name)
		if raw == "" {
			continue
		}
		n, err := strconv.ParseUint(raw, 10, 31)
		if name == "page" && err == nil && n > 1000000 {
			response.Fail(c, 400, "page must be between 1 and 1000000")
			return f, false
		}
		if err != nil || n == 0 {
			response.Fail(c, 400, name+" must be a positive integer")
			return f, false
		}
		switch name {
		case "page":
			f.Page = int(n)
		case "limit":
			f.Limit = int(n)
		case "category_id":
			f.CategoryID = uint(n)
		case "road_sign_id":
			f.RoadSignID = uint(n)
		}
	}
	if raw := c.Query("is_critical"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			response.Fail(c, 400, "is_critical must be a boolean (true or false)")
			return f, false
		}
		f.Critical = &v
	}
	f.Page, f.Limit = f.Bounds()
	return f, true
}
func Page(c *gin.Context, data interface{}, total int64, f learning.Filter) {
	response.WithMeta(c, 200, data, gin.H{"total": total, "page": f.Page, "limit": f.Limit})
}

// BindingError uses JSON field paths so clients can highlight nested inputs without
// depending on Go struct names. Never echo submitted values (passwords/tokens).
func BindingError(c *gin.Context, out interface{}, err error) {
	type issue struct {
		Field   string `json:"field"`
		Rule    string `json:"rule"`
		Message string `json:"message"`
	}
	issues := []issue{}
	var ve validator.ValidationErrors
	var syntax *json.SyntaxError
	var mismatch *json.UnmarshalTypeError
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &ve):
		for _, e := range ve {
			field := jsonPath(reflect.TypeOf(out), e.StructNamespace())
			message := field + " is invalid"
			unit := ""
			switch e.Kind() {
			case reflect.String:
				unit = " characters"
			case reflect.Slice, reflect.Array, reflect.Map:
				unit = " items"
			}
			switch e.Tag() {
			case "required":
				message = field + " is required and must not be empty"
			case "email":
				message = field + " must be a valid email address"
			case "min":
				message = field + " must be at least " + e.Param() + unit
			case "max":
				message = field + " must be at most " + e.Param() + unit
			}
			issues = append(issues, issue{field, e.Tag(), message})
		}
	case errors.As(err, &large):
		issues = append(issues, issue{"body", "max_size", "request body must not exceed 5 MiB"})
	case errors.As(err, &mismatch):
		field := mismatch.Field
		if field == "" {
			field = "body"
		}
		issues = append(issues, issue{field, "type", field + " must have JSON type compatible with " + mismatch.Type.String()})
	case errors.As(err, &syntax):
		issues = append(issues, issue{"body", "json", fmt.Sprintf("malformed JSON near byte %d", syntax.Offset)})
	case errors.Is(err, io.EOF):
		issues = append(issues, issue{"body", "required", "request body is required; send a JSON object"})
	case errors.Is(err, io.ErrUnexpectedEOF):
		issues = append(issues, issue{"body", "json", "incomplete JSON; check closing quotes, braces and brackets"})
	default:
		issues = append(issues, issue{"body", "json", "request body must contain valid JSON matching the documented request"})
	}
	messages := make([]string, len(issues))
	for i, item := range issues {
		messages[i] = item.Message
	}
	response.Write(c, http.StatusBadRequest, response.Response{Message: strings.Join(messages, "; "), Errors: issues})
}

func jsonPath(t reflect.Type, namespace string) string {
	parts := strings.Split(namespace, ".")
	result := []string{}
	for _, part := range parts[1:] {
		for t.Kind() == reflect.Ptr || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			t = t.Elem()
		}
		name, suffix := part, ""
		if i := strings.Index(part, "["); i >= 0 {
			name, suffix = part[:i], part[i:]
		}
		if t.Kind() != reflect.Struct {
			result = append(result, part)
			continue
		}
		f, ok := t.FieldByName(name)
		if !ok {
			result = append(result, part)
			continue
		}
		t = f.Type
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		if f.Anonymous && tag == "" {
			continue
		}
		if tag == "" {
			tag = name
		}
		result = append(result, tag+suffix)
	}
	return strings.Join(result, ".")
}
