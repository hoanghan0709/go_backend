package delivery

import (
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/exam/dto"
	"github.com/han/go-ecommerce/internal/exam/usecase"
	"github.com/han/go-ecommerce/internal/learning"
)

func RegisterRoutes(r *gin.Engine, h *Handler, auth gin.HandlerFunc) {
	api := r.Group("/api/v1/exams", auth)
	api.POST("/random", func(c *gin.Context) {
		var in usecase.RandomRequest
		if !httpapi.Bind(c, &in) {
			return
		}
		out, err := h.usecase.StartRandom(httpapi.User(c), in)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 201, out)
	})
	api.POST("", func(c *gin.Context) {
		var in dto.StartRequest
		if !httpapi.Bind(c, &in) {
			return
		}
		out, err := h.usecase.Start(httpapi.User(c), in.TestID)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 201, out)
	})
	api.GET("", func(c *gin.Context) {
		f, ok := httpapi.Filter(c)
		if !ok {
			return
		}
		if err := parseHistoryFilters(c, &f); err != nil {
			httpapi.Error(c, err)
			return
		}
		out, n, err := h.usecase.HistoryFiltered(httpapi.User(c), f)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		items, err := dto.ToHistory(out)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		httpapi.Page(c, items, n, f)
	})
	api.GET("/:id", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		out, err := h.usecase.Get(httpapi.User(c), id)
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, out)
	})
	api.PUT("/:id/answers/:question_id", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		qid, ok := httpapi.ID(c, "question_id")
		if !ok {
			return
		}
		var in dto.AnswerRequest
		if !httpapi.Bind(c, &in) {
			return
		}
		out, err := h.usecase.SaveAnswer(httpapi.User(c), id, qid, *in.AnswerID)
		if errors.Is(err, usecase.ErrClosed) {
			response.Fail(c, 409, err.Error())
			return
		}
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, out)
	})
	api.POST("/:id/cancel", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		out, err := h.usecase.Cancel(httpapi.User(c), id)
		if errors.Is(err, usecase.ErrClosed) {
			response.Fail(c, 409, err.Error())
			return
		}
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, out)
	})
	api.POST("/:id/submit", func(c *gin.Context) {
		id, ok := httpapi.ID(c, "id")
		if !ok {
			return
		}
		out, err := h.usecase.Submit(httpapi.User(c), id)
		if errors.Is(err, usecase.ErrClosed) {
			response.Fail(c, 409, err.Error())
			return
		}
		if err != nil {
			httpapi.Error(c, err)
			return
		}
		response.Send(c, 200, out)
	})
}

func parseHistoryFilters(c *gin.Context, f *learning.Filter) error {
	f.Outcome = c.Query("outcome")
	if f.Outcome != "" && f.Outcome != "PASSED" && f.Outcome != "FAILED" {
		return learning.Invalid("outcome must be PASSED or FAILED")
	}
	zone := time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)
	if raw := c.Query("from"); raw != "" {
		from, err := time.ParseInLocation("2006-01-02", raw, zone)
		if err != nil {
			return learning.Invalid("from must be YYYY-MM-DD")
		}
		f.StartedFrom = &from
	}
	if raw := c.Query("to"); raw != "" {
		to, err := time.ParseInLocation("2006-01-02", raw, zone)
		if err != nil {
			return learning.Invalid("to must be YYYY-MM-DD")
		}
		before := to.AddDate(0, 0, 1)
		f.StartedBefore = &before
	}
	if f.StartedFrom != nil && f.StartedBefore != nil && !f.StartedFrom.Before(*f.StartedBefore) {
		return learning.Invalid("from must be on or before to")
	}
	return nil
}
