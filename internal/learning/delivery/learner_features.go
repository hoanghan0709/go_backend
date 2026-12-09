package delivery

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/learning"
	"gorm.io/gorm"
)

func registerLearnerFeatures(api, admin *gin.RouterGroup, s *learning.Service, expire func(uint) error) {
	collection := func(name string) gin.HandlerFunc {
		return func(c *gin.Context) {
			f, ok := mobileFilter(c, s, true)
			if !ok {
				return
			}
			user := httpapi.User(c)
			if name == "mastered" || name == "unattempted" {
				if err := expire(user); err != nil {
					httpapi.Error(c, err)
					return
				}
			}
			questions, total, err := s.CollectionQuestions(f, user, name)
			if err != nil {
				httpapi.Error(c, err)
				return
			}
			httpapi.Page(c, learnerQuestions(questions), total, f)
		}
	}
	api.GET("/bookmarks", collection("bookmarks"))
	api.GET("/practice/common-mistakes", collection("common-mistakes"))
	api.GET("/practice/mastered-questions", collection("mastered"))
	api.GET("/practice/unattempted-questions", collection("unattempted"))
	changeCollection := func(curated, enabled bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := httpapi.ID(c, "id")
			if !ok {
				return
			}
			if err := s.SetQuestionCollection(httpapi.User(c), id, curated, enabled); err != nil {
				httpapi.Error(c, err)
				return
			}
			c.Status(204)
		}
	}
	api.PUT("/bookmarks/:id", changeCollection(false, true))
	api.DELETE("/bookmarks/:id", changeCollection(false, false))
	admin.GET("/common-mistakes", collection("common-mistakes"))
	admin.PUT("/common-mistakes/:id", changeCollection(true, true))
	admin.DELETE("/common-mistakes/:id", changeCollection(true, false))
	api.GET("/me/preferences", func(c *gin.Context) {
		out, err := s.Preferences(httpapi.User(c))
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, out)
	})
	api.PUT("/me/preferences", func(c *gin.Context) {
		var p learning.StudyPreferences
		if !httpapi.Bind(c, &p) {
			return
		}
		p.UserID = httpapi.User(c)
		if err := s.SavePreferences(p); err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, p)
	})
	api.GET("/progress/activity", func(c *gin.Context) {
		f, ok := mobileFilter(c, s, true)
		if !ok {
			return
		}
		user := httpapi.User(c)
		if err := expire(user); err != nil {
			httpapi.Error(c, err)
			return
		}
		out, err := s.Activity(user, f.License)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, out)
	})
	api.GET("/notifications", func(c *gin.Context) {
		f, ok := httpapi.Filter(c)
		if !ok {
			return
		}
		list := []learning.Notification{}
		var total, unread int64
		db := s.DB.Model(&learning.Notification{}).Where("user_id = ?", httpapi.User(c))
		if err := db.Session(&gorm.Session{}).Where("read_at IS NULL").Count(&unread).Error; err != nil {
			httpapi.Error(c, err)
			return
		}
		switch c.Query("unread") {
		case "true":
			db = db.Where("read_at IS NULL")
		case "", "false":
		default:
			httpapi.Error(c, learning.Invalid("unread must be true or false"))
			return
		}
		if err := db.Count(&total).Error; err != nil {
			httpapi.Error(c, err)
			return
		}
		if err := db.Order("id DESC").Limit(f.Limit).Offset((f.Page - 1) * f.Limit).Find(&list).Error; err != nil {
			httpapi.Error(c, err)
			return
		}
		response.WithMeta(c, 200, list, gin.H{"total": total, "page": f.Page, "limit": f.Limit, "unread_count": unread})
	})
	api.PUT("/notifications/:id/read", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		if err := s.MarkNotificationRead(httpapi.User(c), id); err != nil {
			httpapi.Error(c, err)
			return
		}
		c.Status(204)
	})
	api.GET("/license-types/:code/availability", func(c *gin.Context) {
		out, err := s.Availability(c.Param("code"))
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, out)
	})
	api.GET("/practice/questions/:id/history", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		f, ok := httpapi.Filter(c)
		if !ok {
			return
		}
		user := httpapi.User(c)
		if err := expire(user); err != nil {
			httpapi.Error(c, err)
			return
		}
		rows, total, wrong, err := s.QuestionHistory(user, id, f)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.WithMeta(c, 200, rows, gin.H{"total": total, "page": f.Page, "limit": f.Limit, "wrong_count": wrong})
	})
	registerFeedback(api, admin, s)
	registerLessons(api, admin, s)
	registerPracticeSessions(api, s, expire)
}

func registerFeedback(api, admin *gin.RouterGroup, s *learning.Service) {
	api.POST("/feedback", func(c *gin.Context) {
		var input learning.FeedbackInput
		if !httpapi.Bind(c, &input) {
			return
		}
		if input.QuestionID != nil && *input.QuestionID == 0 {
			httpapi.Error(c, learning.Invalid("question_id must be positive"))
			return
		}
		out, err := s.CreateFeedback(httpapi.User(c), input)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 201, out)
	})
	list := func(own bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			f, ok := httpapi.Filter(c)
			if !ok {
				return
			}
			rows := []learning.Feedback{}
			db := s.DB.Model(&learning.Feedback{})
			if own {
				db = db.Where("user_id = ?", httpapi.User(c))
			}
			var total int64
			if err := db.Count(&total).Error; err != nil {
				httpapi.Error(c, err)
				return
			}
			if err := db.Order("id DESC").Limit(f.Limit).Offset((f.Page - 1) * f.Limit).Find(&rows).Error; err != nil {
				httpapi.Error(c, err)
				return
			}
			httpapi.Page(c, rows, total, f)
		}
	}
	api.GET("/feedback", list(true))
	admin.GET("/feedback", list(false))
	admin.PUT("/feedback/:id/status", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Status string `json:"status" binding:"required,oneof=OPEN REVIEWED RESOLVED"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		if err := s.SetFeedbackStatus(id, in.Status); err != nil {
			httpapi.Error(c, err)
			return
		}
		c.Status(204)
	})
}

func registerLessons(api, admin *gin.RouterGroup, s *learning.Service) {
	list := func(isAdmin bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			f, ok := mobileFilter(c, s, !isAdmin)
			if !ok {
				return
			}
			rows := []learning.StudyLesson{}
			db := s.DB.Model(&learning.StudyLesson{})
			if !isAdmin {
				db = db.Where("published = ?", true)
			}
			if f.License != "" {
				db = db.Where("license_type = ?", f.License)
			}
			var total int64
			if err := db.Count(&total).Error; err != nil {
				httpapi.Error(c, err)
				return
			}
			if err := db.Order("id").Limit(f.Limit).Offset((f.Page - 1) * f.Limit).Find(&rows).Error; err != nil {
				httpapi.Error(c, err)
				return
			}
			httpapi.Page(c, rows, total, f)
		}
	}
	api.GET("/study-lessons", list(false))
	admin.GET("/study-lessons", list(true))
	save := func(update bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var id uint
			if update {
				var ok bool
				id, ok = httpapi.ID(c, "id")
				if !ok {
					return
				}
			}
			var in learning.StudyLessonInput
			if !httpapi.Bind(c, &in) {
				return
			}
			if !learning.ValidLicense(in.LicenseType) || strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Content) == "" {
				httpapi.Error(c, learning.Invalid("valid license_type, title and content are required"))
				return
			}
			out, err := s.SaveLesson(id, in)
			if err != nil {
				httpapi.Error(c, err)
				return
			}
			if update {
				response.Send(c, 200, out)
				return
			}
			response.Send(c, 201, out)
		}
	}
	admin.POST("/study-lessons", save(false))
	admin.PUT("/study-lessons/:id", save(true))
}
