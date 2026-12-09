package delivery

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	commonError "github.com/han/go-ecommerce/internal/auth/common_error"
	"github.com/han/go-ecommerce/internal/auth/dto"
	"github.com/han/go-ecommerce/internal/auth/usecase"
	"github.com/han/go-ecommerce/internal/common/httpapi"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/middleware"
)

type Handler struct {
	service usecase.AuthService
}

func New(service usecase.AuthService) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Register(c *gin.Context) {
	var req dto.RegisterRequest
	if !httpapi.Bind(c, &req) {
		return
	}

	user, err := h.service.Register(req)
	if errors.Is(err, commonError.ErrEmailAlreadyExists) {
		response.Fail(c, http.StatusConflict, "Email already exists")
		return
	}
	if err != nil {
		response.Fail(c, http.StatusInternalServerError, "Cannot create user")
		return
	}

	response.Write(c, http.StatusCreated, response.Response{
		Message: "Register success",
		Data:    dto.ToUserResponse(user),
	})
}

func (h *Handler) GetUser(c *gin.Context) {

	value, exists := c.Get(middleware.UserIDContextKey)
	if !exists {
		response.Fail(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	userID, ok := value.(uint)
	if !ok {
		response.Fail(c, http.StatusInternalServerError, "Invalid user context")
		return
	}
	user, err := h.service.GetUser(strconv.FormatUint(uint64(userID), 10))

	// id := c.Param("id")
	// user, err := h.service.GetUser(id)
	if err != nil {
		httpapi.Error(c, err)
		return
	}
	response.Send(c, http.StatusOK, dto.ToUserResponse(user))
}

func (h *Handler) Login(c *gin.Context) {
	var request dto.LoginRequest
	if !httpapi.Bind(c, &request) {
		return
	}
	result, errLogin := h.service.Login(request)
	if errors.Is(errLogin, commonError.ErrInvalidCredentials) {
		response.Fail(c, http.StatusUnauthorized, "Invalid email or password")
		return
	}
	if errLogin != nil {
		response.Fail(c, http.StatusBadRequest, errLogin.Error())
		return
	}
	response.Write(c, http.StatusOK, response.Response{
		Message: "Login success",
		Data: dto.ToLoginResponse(
			result.User,
			result.AccessToken,
			result.RefreshToken,
		),
	})
}
func (h *Handler) Refresh(c *gin.Context) {
	var request dto.RefreshTokenRequest

	if !httpapi.Bind(c, &request) {
		return
	}

	result, err :=
		h.service.Refresh(request.RefreshToken)

	if errors.Is(err, usecase.ErrInvalidRefreshToken) ||
		errors.Is(err, usecase.ErrExpiredRefreshToken) {
		response.Fail(c, http.StatusUnauthorized, "Invalid or expired refresh token")
		return
	}

	if err != nil {
		httpapi.Error(c, err)
		return
	}

	response.Write(c, http.StatusOK, response.Response{
		Message: "Refresh token success",
		Data: dto.TokenResponse{
			AccessToken:  result.AccessToken,
			RefreshToken: result.RefreshToken,
			ExpiresIn:    12 * 60 * 60, //30, //
		},
	})
}
