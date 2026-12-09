package delivery

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/learning"
	"github.com/han/go-ecommerce/internal/question/dto"
	questionErrors "github.com/han/go-ecommerce/internal/question/errors"
	"github.com/han/go-ecommerce/internal/question/usecase"
)

type Handler struct {
	usecase usecase.QuestionService
}

func New(usecase usecase.QuestionService) *Handler {
	return &Handler{usecase: usecase}
}

func (h *Handler) GetListQuestion(c *gin.Context) {
	listQuestion, err := h.usecase.GetListQuestion()
	if err != nil {
		httpapi.Error(c, err)
		return
	}

	response.Send(c, http.StatusOK, dto.ToListQuestionResponse(listQuestion))
}

func (h *Handler) CreateQuestion(c *gin.Context) {
	var req dto.CreateQuestionRequest

	if !httpapi.Bind(c, &req) {
		return
	}

	if err := h.usecase.CreateQuestion(&req); err != nil {
		if errors.Is(err, learning.ErrInvalid) {
			httpapi.Error(c, err)
			return
		}
		if errors.Is(err, questionErrors.ErrInvalidAnswers) ||
			errors.Is(err, questionErrors.ErrDuplicateAnswerLabel) ||
			errors.Is(err, questionErrors.ErrDuplicateAnswerContent) ||
			errors.Is(err, questionErrors.ErrDuplicateAnswerOrder) ||
			errors.Is(err, questionErrors.ErrInvalidCorrectAnswer) {
			response.Fail(c, http.StatusBadRequest, err.Error())
			return
		}

		httpapi.Error(c, err)
		return
	}

	response.Write(c, http.StatusCreated, response.Response{Message: "Create question success"})
}
