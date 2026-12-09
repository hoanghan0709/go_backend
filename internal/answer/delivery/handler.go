package delivery

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/answer/dto"
	answerErrors "github.com/han/go-ecommerce/internal/answer/errors"
	usecaseAnswer "github.com/han/go-ecommerce/internal/answer/usecase"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/learning"
)

type Handler struct {
	usecase usecaseAnswer.AnswerI
}

func New(usecase usecaseAnswer.AnswerI) *Handler {
	return &Handler{usecase: usecase}
}

func parseUintParam(
	ctx *gin.Context,
	name string,
) (uint, error) {
	value, err := strconv.ParseUint(
		ctx.Param(name),
		10,
		64,
	)
	if err != nil {
		return 0, err
	}

	return uint(value), nil
}

func (h *Handler) Create(ctx *gin.Context) {
	questionID, err := parseUintParam(ctx, "question_id")
	if err != nil {
		response.Fail(ctx, http.StatusBadRequest, "Invalid question ID")
		return
	}

	var req dto.AnswerRequest
	if !httpapi.Bind(ctx, &req) {
		return
	}

	if err := h.usecase.Create(questionID, &req); err != nil {
		httpapi.Error(ctx, err)
		return
	}

	response.Write(ctx, http.StatusCreated, response.Response{Message: "Create answer success"})
}

func (h *Handler) GetListByQuestionID(ctx *gin.Context) {
	questionID, err := parseUintParam(ctx, "question_id")
	if err != nil {
		response.Fail(ctx, http.StatusBadRequest, "Invalid question ID")
		return
	}

	answers, err := h.usecase.GetListByQuestionID(questionID)
	if err != nil {
		httpapi.Error(ctx, err)
		return
	}

	response.Write(ctx, http.StatusOK, response.Response{
		Message: "Success",
		Data:    answers,
	})
}
func (h *Handler) Update(ctx *gin.Context) {
	questionID, err := parseUintParam(ctx, "question_id")
	if err != nil {
		response.Fail(ctx, http.StatusBadRequest, "Invalid question ID")
		return
	}

	answerID, err := parseUintParam(ctx, "answer_id")
	if err != nil {
		response.Fail(ctx, http.StatusBadRequest, "Invalid answer ID")
		return
	}

	var req dto.AnswerRequest
	if !httpapi.Bind(ctx, &req) {
		return
	}

	if err := h.usecase.Update(questionID, answerID, &req); err != nil {
		if errors.Is(err, learning.ErrInvalid) {
			httpapi.Error(ctx, err)
			return
		}
		if errors.Is(err, answerErrors.ErrNotFound) {
			response.Fail(ctx, http.StatusNotFound, "Answer not found")
			return
		}
		if errors.Is(err, answerErrors.ErrDuplicateLabel) ||
			errors.Is(err, answerErrors.ErrDuplicateOrder) {
			response.Fail(ctx, http.StatusConflict, err.Error())
			return
		}

		httpapi.Error(ctx, err)
		return
	}

	response.Write(ctx, http.StatusOK, response.Response{Message: "Update answer success"})
}
func (h *Handler) Delete(ctx *gin.Context) {

	questionID, err := parseUintParam(ctx, "question_id")
	if err != nil {
		response.Fail(ctx, http.StatusBadRequest, "Invalid question ID")
		return
	}

	answerID, err := parseUintParam(ctx, "answer_id")
	if err != nil {
		response.Fail(ctx, http.StatusBadRequest, "Invalid answer ID")
		return
	}

	if err := h.usecase.Delete(questionID, answerID); err != nil {
		if errors.Is(err, answerErrors.ErrNotFound) {
			response.Fail(ctx, 404, "answer not found")
			return
		}
		if errors.Is(err, learning.ErrInvalid) {
			httpapi.Error(ctx, err)
			return
		}
		httpapi.Error(ctx, err)
		return
	}

	response.Write(ctx, http.StatusOK, response.Response{Message: "Delete answer success"})
}

func (h *Handler) GetListAnswer(ctx *gin.Context) {
	answers, err := h.usecase.GetListAnswer()
	if err != nil {
		httpapi.Error(ctx, err)
		return
	}

	response.Write(ctx, http.StatusOK, response.Response{
		Message: "Success",
		Data:    answers,
	})
}
