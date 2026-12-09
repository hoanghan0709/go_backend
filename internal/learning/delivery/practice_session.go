package delivery

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/learning"
)

func registerPracticeSessions(api *gin.RouterGroup, s *learning.Service, expire func(uint) error) {
	sessions := api.Group("/practice/sessions")
	sessions.POST("", func(c *gin.Context) {
		f, ok := mobileFilter(c, s, true)
		if !ok {
			return
		}
		var in struct {
			Mode   string `json:"mode" binding:"required,oneof=topic critical wrong common-mistakes exam-review"`
			ExamID uint   `json:"exam_id"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		user := httpapi.User(c)
		if in.Mode == "wrong" || in.Mode == "exam-review" {
			if err := expire(user); err != nil {
				httpapi.Error(c, err)
				return
			}
		}
		out, err := s.StartPracticeSession(user, in.Mode, in.ExamID, f)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 201, out)
	})
	sessions.GET("", func(c *gin.Context) {
		f, ok := mobileFilter(c, s, true)
		if !ok {
			return
		}
		rows := []learning.PracticeSession{}
		var total int64
		db := s.DB.Model(&learning.PracticeSession{}).Where("user_id = ?", httpapi.User(c))
		if f.License != "" {
			db = db.Where("license_type = ?", f.License)
		}
		if err := db.Count(&total).Error; err != nil {
			httpapi.Error(c, err)
			return
		}
		if err := db.Order("id DESC").Limit(f.Limit).Offset((f.Page - 1) * f.Limit).Find(&rows).Error; err != nil {
			httpapi.Error(c, err)
			return
		}
		httpapi.Page(c, rows, total, f)
	})
	sessions.GET("/:id", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		session, qs, err := s.PracticeSession(httpapi.User(c), id)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, gin.H{"session": session, "questions": learnerQuestions(qs)})
	})
	update := func(complete bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := httpapi.ID(c, "id")
			if !ok {
				return
			}
			var in struct {
				Position *int `json:"position" binding:"required,min=0"`
			}
			if !complete && !httpapi.Bind(c, &in) {
				return
			}
			session, err := s.UpdatePracticeSession(httpapi.User(c), id, in.Position, complete)
			if err != nil {
				practiceError(c, err)
				return
			}
			response.Send(c, 200, session)
		}
	}
	sessions.PUT("/:id/position", update(false))
	sessions.POST("/:id/complete", update(true))
	sessions.PUT("/:id/answers/:question_id", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		qid, ok := httpapi.ID(c, "question_id")
		if !ok {
			return
		}
		var in struct {
			AnswerID uint `json:"answer_id" binding:"required"`
		}
		if !httpapi.Bind(c, &in) {
			return
		}
		attempt, q, err := s.AnswerPracticeSession(httpapi.User(c), id, qid, in.AnswerID)
		if err != nil {
			practiceError(c, err)
			return
		}
		response.Send(c, 200, gin.H{"attempt": attempt, "question": q})
	})
}

func practiceError(c *gin.Context, err error) {
	if errors.Is(err, learning.ErrPracticeSessionClosed) {
		response.Fail(c, 409, err.Error())
		return
	}
	httpapi.Error(c, err)
}
