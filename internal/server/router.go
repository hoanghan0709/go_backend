package server

import (
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/han/go-ecommerce/internal/account"
	"github.com/han/go-ecommerce/internal/adminui"
	answerDelivery "github.com/han/go-ecommerce/internal/answer/delivery"
	answerRepo "github.com/han/go-ecommerce/internal/answer/repository"
	answerUsecase "github.com/han/go-ecommerce/internal/answer/usecase"
	authDelivery "github.com/han/go-ecommerce/internal/auth/delivery"
	authRepo "github.com/han/go-ecommerce/internal/auth/repository"
	authUsecase "github.com/han/go-ecommerce/internal/auth/usecase"
	"github.com/han/go-ecommerce/internal/common/response"
	"github.com/han/go-ecommerce/internal/crawler"
	examDelivery "github.com/han/go-ecommerce/internal/exam/delivery"
	examRepo "github.com/han/go-ecommerce/internal/exam/repository"
	examUsecase "github.com/han/go-ecommerce/internal/exam/usecase"
	"github.com/han/go-ecommerce/internal/learning"
	learningDelivery "github.com/han/go-ecommerce/internal/learning/delivery"
	"github.com/han/go-ecommerce/internal/middleware"
	questionDelivery "github.com/han/go-ecommerce/internal/question/delivery"
	questionRepo "github.com/han/go-ecommerce/internal/question/repository"
	questionUsecase "github.com/han/go-ecommerce/internal/question/usecase"
	"github.com/han/go-ecommerce/internal/token"
	"gorm.io/gorm"
)

// NewRouter dùng chung cho server thật và integration test, tránh test một bộ
// route khác với bộ route thực sự được deploy.
func NewRouter(db *gorm.DB, jwt *token.Service) *gin.Engine {
	return NewRouterWithMailer(db, jwt, nil)
}

func NewRouterWithMailer(db *gorm.DB, jwt *token.Service, mail account.Mailer) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.CustomRecovery(func(c *gin.Context, _ any) {
		response.Abort(c, http.StatusInternalServerError, "internal server error")
	}), middleware.CORS(os.Getenv("CORS_ALLOWED_ORIGINS")))
	r.NoRoute(func(c *gin.Context) { response.Fail(c, http.StatusNotFound, "not found") })
	adminui.RegisterRoutes(r)
	auth, admin := middleware.RequireAuth(jwt, db), middleware.RequireAdmin(db)
	registerMediaRoutes(r, auth, admin)
	authService := authUsecase.New(authRepo.NewRepository(db), authRepo.NewRefreshTokenRepository(db), jwt, 7*24*time.Hour)
	authDelivery.RegisterRoutes(r, authDelivery.New(authService), auth)
	account.RegisterRoutes(r, account.New(db, jwt, mail), auth)
	questionDelivery.RegisterRoutes(r, questionDelivery.New(questionUsecase.New(questionRepo.New(db))), auth, admin)
	answerDelivery.RegisterRoutes(r, answerDelivery.New(answerUsecase.New(answerRepo.New(db))), auth, admin)
	exams := examUsecase.New(examRepo.New(db))
	examDelivery.RegisterRoutes(r, examDelivery.New(exams), auth)
	learningService := learning.New(db)
	learningDelivery.RegisterRoutes(r, learningService, auth, admin, exams.ExpireUser)
	crawler.RegisterRoutes(r, crawler.New(learningService), auth, admin)
	r.GET("/health", func(c *gin.Context) { response.Send(c, http.StatusOK, gin.H{"status": "ok"}) })
	return r
}
