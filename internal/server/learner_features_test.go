package server_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	authdto "github.com/han/go-ecommerce/internal/auth/dto"
	auth "github.com/han/go-ecommerce/internal/auth/model"
	"github.com/han/go-ecommerce/internal/common/enums"
	"github.com/han/go-ecommerce/internal/database"
	exam "github.com/han/go-ecommerce/internal/exam/model"
	examUsecase "github.com/han/go-ecommerce/internal/exam/usecase"
	"github.com/han/go-ecommerce/internal/learning"
	"github.com/han/go-ecommerce/internal/server"
	"github.com/han/go-ecommerce/internal/token"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type apiEnvelopeTarget struct{ out any }

func checkAPI(t *testing.T, r http.Handler, token, method, path string, in interface{}, want int, out interface{}) {
	t.Helper()
	res := request(t, r, token, method, path, in)
	if res.Code != want {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.Code, want, res.Body.String())
	}
	if target, ok := out.(apiEnvelopeTarget); ok {
		decodeEnvelope(t, res, want, target.out)
		return
	}
	decodeBody(t, res, want, out)
}

func TestLearnerCollectionsPreferencesAndPracticeSessions(t *testing.T) {
	f := setup(t)
	r := server.NewRouter(f.db, f.jwt)
	learner, err := f.jwt.GenerateAccessToken(f.user.ID)
	requireNoError(t, err)
	other, err := f.jwt.GenerateAccessToken(f.other.ID)
	requireNoError(t, err)
	admin, err := f.jwt.GenerateAccessToken(f.admin.ID)
	requireNoError(t, err)
	run := func(token, method, path string, in interface{}, want int, out interface{}) {
		t.Helper()
		checkAPI(t, r, token, method, "/api/v1"+path, in, want, out)
	}
	q := f.questions[0]
	qid := fmt.Sprint(q.ID)
	run(learner, "PUT", "/bookmarks/"+qid, nil, 204, nil)
	run(learner, "PUT", "/bookmarks/"+qid, nil, 204, nil)
	run(learner, "PUT", "/admin/common-mistakes/"+qid, nil, 403, nil)
	run(admin, "PUT", "/admin/common-mistakes/"+qid, nil, 204, nil)
	var page struct {
		Total int                      `json:"total"`
		Data  []map[string]interface{} `json:"data"`
	}
	run(learner, "GET", "/bookmarks", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 1 || len(page.Data) != 1 || page.Data[0]["explanation"] != nil {
		t.Fatalf("unexpected bookmark page: %+v", page)
	}
	run(other, "GET", "/bookmarks", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 0 {
		t.Fatal("bookmark leaked to another learner")
	}
	run(learner, "GET", "/practice/common-mistakes", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 1 {
		t.Fatal("curated question not listed")
	}
	run(admin, "GET", "/admin/common-mistakes?license_type=A1", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 1 || len(page.Data) != 1 || page.Data[0]["id"] != float64(q.ID) {
		t.Fatalf("unexpected admin collection: %+v", page)
	}

	var prefs learning.StudyPreferences
	run(learner, "GET", "/me/preferences", nil, 200, &prefs)
	if prefs.Theme != "system" {
		t.Fatalf("unexpected defaults: %+v", prefs)
	}
	prefs = learning.StudyPreferences{DailyGoal: 10, Theme: "dark", ReminderEnabled: true, ReminderTime: "19:30", ReminderDays: []int{1, 5}}
	run(learner, "PUT", "/me/preferences", prefs, 200, nil)
	run(learner, "GET", "/me/preferences", nil, 200, &prefs)
	if prefs.Theme != "dark" || prefs.DailyGoal != 10 {
		t.Fatalf("preferences not saved: %+v", prefs)
	}
	run(learner, "PUT", "/me/preferences", learning.StudyPreferences{Theme: "dark", ReminderEnabled: true}, 400, nil)
	var session learning.PracticeSession
	run(learner, "POST", "/practice/sessions?limit=2", map[string]string{"mode": "common-mistakes"}, 201, &session)
	path := fmt.Sprintf("/practice/sessions/%d", session.ID)
	run(other, "GET", path, nil, 404, nil)
	run(learner, "PUT", path+"/position", map[string]int{"position": 0}, 200, nil)
	run(learner, "PUT", path+"/answers/"+qid, map[string]uint{"answer_id": q.Answers[0].ID}, 200, nil)
	run(learner, "PUT", path+"/answers/"+qid, map[string]uint{"answer_id": q.Answers[0].ID}, 200, nil)
	run(learner, "POST", path+"/complete", nil, 200, &session)
	if session.CompletedAt == nil || len(session.Attempts) != 1 || !session.Attempts[q.ID].IsCorrect {
		t.Fatalf("unexpected session: %+v", session)
	}
	var activity learning.StudyActivity
	run(learner, "GET", "/progress/activity", nil, 200, &activity)
	if len(activity.Days) != 7 || activity.TodayAnswers != 1 || activity.DailyGoal != 10 {
		t.Fatalf("unexpected activity: %+v", activity)
	}
	run(learner, "GET", "/practice/mastered-questions", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 1 {
		t.Fatalf("wrong mastered count: %d", page.Total)
	}
	run(learner, "GET", "/practice/unattempted-questions", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 1 {
		t.Fatalf("wrong unattempted count: %d", page.Total)
	}
	var questionHistory struct {
		Total      int `json:"total"`
		WrongCount int `json:"wrong_count"`
	}
	run(learner, "GET", "/practice/questions/"+qid+"/history", nil, 200, apiEnvelopeTarget{&questionHistory})
	if questionHistory.Total != 1 || questionHistory.WrongCount != 0 {
		t.Fatalf("unexpected history: %+v", questionHistory)
	}
	run(other, "GET", "/practice/questions/"+qid+"/history", nil, 200, apiEnvelopeTarget{&questionHistory})
	if questionHistory.Total != 0 {
		t.Fatal("practice history leaked to another learner")
	}
	var availability learning.LicenseAvailability
	run(learner, "GET", "/license-types/A1/availability", nil, 200, &availability)
	if availability.PublishedQuestions != 2 || availability.PublishedTests != 1 {
		t.Fatalf("unexpected availability: %+v", availability)
	}
	collectionPath := "/admin/common-mistakes/" + qid
	run(learner, "DELETE", collectionPath, nil, 403, nil)
	run(admin, "DELETE", collectionPath, nil, 204, nil)
	run(admin, "DELETE", collectionPath, nil, 204, nil)
	run(learner, "GET", "/practice/common-mistakes?license_type=A1", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 0 || len(page.Data) != 0 {
		t.Fatalf("removed question still visible: %+v", page)
	}
	run(admin, "GET", "/admin/questions/"+qid, nil, 200, nil)

	var feedback learning.Feedback
	run(learner, "POST", "/feedback", map[string]interface{}{"question_id": q.ID, "reason": "Ảnh", "description": "Cần kiểm tra ảnh"}, 201, &feedback)
	if feedback.ID == 0 || feedback.Status != "OPEN" {
		t.Fatalf("unexpected feedback: %+v", feedback)
	}
	run(other, "GET", "/feedback", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 0 {
		t.Fatal("feedback leaked to another learner")
	}
	run(learner, "GET", "/admin/feedback", nil, 403, nil)
	run(admin, "PUT", fmt.Sprintf("/admin/feedback/%d/status", feedback.ID), map[string]string{"status": "RESOLVED"}, 204, nil)
	var lesson learning.StudyLesson
	run(admin, "POST", "/admin/study-lessons", learning.StudyLessonInput{Title: "Mẫu", Content: "Nội dung mẫu", LicenseType: "A1"}, 201, &lesson)
	run(learner, "GET", "/study-lessons", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 0 {
		t.Fatal("draft lesson leaked")
	}
	lesson.Published = true
	run(admin, "PUT", fmt.Sprintf("/admin/study-lessons/%d", lesson.ID), lesson.StudyLessonInput, 200, nil)
	run(learner, "GET", "/study-lessons", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 1 {
		t.Fatal("published lesson missing")
	}
}

func TestNotificationsAfterLearnerSchemaUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	requireNoError(t, err)
	legacyConn, err := legacy.DB()
	requireNoError(t, err)
	t.Cleanup(func() { _ = legacyConn.Close() })
	requireNoError(t, legacy.AutoMigrate(&auth.User{}, &learning.Notification{}))
	requireNoError(t, legacy.Exec("CREATE TABLE feature_migrations (version text PRIMARY KEY)").Error)
	requireNoError(t, legacy.Exec("INSERT INTO feature_migrations (version) VALUES (?)", "20261206_learner_features").Error)
	user := auth.User{Name: "Learner", Email: "legacy@example.com"}
	requireNoError(t, legacy.Create(&user).Error)
	notification := learning.Notification{UserID: user.ID, Kind: "EXAM_RESULT"}
	requireNoError(t, legacy.Create(&notification).Error)

	db, err := database.Open("", path)
	requireNoError(t, err)
	conn, err := db.DB()
	requireNoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	jwt, err := token.New("test-secret-only", time.Hour)
	requireNoError(t, err)
	access, err := jwt.GenerateAccessToken(user.ID)
	requireNoError(t, err)

	var page struct {
		Data   []learning.Notification `json:"data"`
		Unread int                     `json:"unread_count"`
	}
	checkAPI(t, server.NewRouter(db, jwt), access, "GET", "/api/v1/notifications", nil, http.StatusOK, apiEnvelopeTarget{&page})
	if len(page.Data) != 1 || page.Data[0].ID != notification.ID || page.Unread != 1 {
		t.Fatalf("existing notification missing after migration: %+v", page)
	}
}

func TestCancelExamAndFilterHistory(t *testing.T) {
	f := setup(t)
	r := server.NewRouter(f.db, f.jwt)
	learner, err := f.jwt.GenerateAccessToken(f.user.ID)
	requireNoError(t, err)
	other, err := f.jwt.GenerateAccessToken(f.other.ID)
	requireNoError(t, err)
	cancelled, err := f.exams.Start(f.user.ID, f.test.ID)
	requireNoError(t, err)
	cancelPath := fmt.Sprintf("/api/v1/exams/%d", cancelled.ID)
	checkAPI(t, r, other, "POST", cancelPath+"/cancel", nil, 404, nil)
	checkAPI(t, r, learner, "POST", cancelPath+"/cancel", nil, 200, &cancelled)
	if cancelled.Status != enums.ExamCancelled || cancelled.Exam.Questions[0].Answers[0].IsCorrect != nil {
		t.Fatal("cancelled exam has a score or leaked answers")
	}
	checkAPI(t, r, learner, "POST", cancelPath+"/cancel", nil, 200, nil)
	checkAPI(t, r, learner, "POST", cancelPath+"/submit", nil, 409, nil)
	finished, err := f.exams.Start(f.user.ID, f.test.ID)
	requireNoError(t, err)
	submitPath := fmt.Sprintf("/api/v1/exams/%d/submit", finished.ID)
	checkAPI(t, r, learner, "POST", submitPath, nil, 200, nil)
	checkAPI(t, r, learner, "POST", submitPath, nil, 200, nil)

	var page struct {
		Total  int                     `json:"total"`
		Unread int                     `json:"unread_count"`
		Data   []learning.Notification `json:"data"`
	}
	checkAPI(t, r, learner, "GET", "/api/v1/notifications?unread=true", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 1 || page.Unread != 1 || *page.Data[0].ExamID != finished.ID {
		t.Fatalf("unexpected notifications: %+v", page)
	}
	read := fmt.Sprintf("/api/v1/notifications/%d/read", page.Data[0].ID)
	checkAPI(t, r, other, "PUT", read, nil, 404, nil)
	checkAPI(t, r, learner, "PUT", read, nil, 204, nil)
	checkAPI(t, r, learner, "GET", "/api/v1/notifications?unread=true", nil, 200, apiEnvelopeTarget{&page})
	if page.Total != 0 || page.Unread != 0 {
		t.Fatalf("notification was not marked read: %+v", page)
	}
	var history struct {
		Total int `json:"total"`
	}
	requireNoError(t, f.db.Model(&exam.ExamSession{}).Where("id = ?", finished.ID).
		Update("started_at", time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC)).Error)
	checkAPI(t, r, learner, "GET", "/api/v1/exams?outcome=FAILED&from=2026-12-06&to=2026-12-06", nil, 200, apiEnvelopeTarget{&history})
	if history.Total != 1 {
		t.Fatal("finished failing exam missing")
	}
	checkAPI(t, r, learner, "GET", "/api/v1/exams?status=CANCELLED", nil, 200, apiEnvelopeTarget{&history})
	if history.Total != 1 {
		t.Fatal("cancelled exam missing")
	}
	checkAPI(t, r, learner, "GET", "/api/v1/exams?from=2099-01-01&to=2000-01-01", nil, 400, nil)
	checkAPI(t, r, learner, "POST", "/api/v1/practice/sessions", map[string]interface{}{"mode": "exam-review", "exam_id": finished.ID}, 201, nil)
	checkAPI(t, r, other, "POST", "/api/v1/practice/sessions", map[string]interface{}{"mode": "exam-review", "exam_id": finished.ID}, 404, nil)
}

type capturedEmail struct{ email, purpose, code string }

func (m *capturedEmail) Send(_ context.Context, email, purpose, code string) error {
	*m = capturedEmail{email: email, purpose: purpose, code: code}
	return nil
}

func TestAccountEmailPasswordAndAnonymization(t *testing.T) {
	f := setup(t)
	mailer := &capturedEmail{}
	r := server.NewRouterWithMailer(f.db, f.jwt, mailer)
	run := func(token, method, path string, in interface{}, want int, out interface{}) {
		t.Helper()
		checkAPI(t, r, token, method, path, in, want, out)
	}
	const email = "feature-test@example.com"
	const password = "test-password"
	const changed = "new-test-password"
	run("", "POST", "/auth/register", authdto.RegisterRequest{Name: "Test Learner", Email: email, Password: password}, 201, nil)
	var login struct{ Data authdto.LoginResponse }
	run("", "POST", "/auth/login", authdto.LoginRequest{Email: email, Password: password}, 200, apiEnvelopeTarget{&login})
	access, refresh, uid := login.Data.AccessToken, login.Data.RefreshToken, login.Data.ID
	run(access, "PATCH", "/api/v1/me", map[string]string{"name": "Updated Learner", "avatar_url": "https://example.org/avatar.png"}, 200, nil)
	run(access, "POST", "/auth/email/verification", nil, 202, nil)
	if mailer.email != email || mailer.purpose != "verify" {
		t.Fatal("verification email missing")
	}
	verify := map[string]string{"token": mailer.code}
	run(access, "POST", "/auth/email/verify", verify, 204, nil)
	run(access, "POST", "/auth/email/verify", verify, 400, nil)
	var profile authdto.UserResponse
	run(access, "GET", "/api/v1/me", nil, 200, &profile)
	if !profile.EmailVerified || profile.Name != "Updated Learner" || profile.AvatarURL == "" {
		t.Fatalf("profile update missing: %+v", profile)
	}
	run("", "POST", "/auth/password/forgot", map[string]string{"email": email}, 202, nil)
	if mailer.purpose != "reset" {
		t.Fatal("reset email missing")
	}
	reset := map[string]string{"token": mailer.code, "new_password": changed}
	run("", "POST", "/auth/password/reset", reset, 204, nil)
	run("", "POST", "/auth/password/reset", reset, 400, nil)
	run("", "POST", "/auth/refresh", map[string]string{"refresh_token": refresh}, 401, nil)
	run(access, "GET", "/api/v1/me", nil, 401, nil)
	run("", "POST", "/auth/login", authdto.LoginRequest{Email: email, Password: changed}, 200, apiEnvelopeTarget{&login})
	access, refresh = login.Data.AccessToken, login.Data.RefreshToken
	run(access, "POST", "/auth/logout", map[string]string{"refresh_token": refresh}, 204, nil)
	run("", "POST", "/auth/refresh", map[string]string{"refresh_token": refresh}, 401, nil)
	run(access, "GET", "/api/v1/me", nil, 401, nil)

	run("", "POST", "/auth/login", authdto.LoginRequest{Email: email, Password: changed}, 200, apiEnvelopeTarget{&login})
	access = login.Data.AccessToken

	var finished examUsecase.View
	run(access, "POST", "/api/v1/exams", map[string]uint{"test_id": f.test.ID}, 201, &finished)
	run(access, "POST", fmt.Sprintf("/api/v1/exams/%d/submit", finished.ID), nil, 200, nil)
	run(access, "DELETE", "/api/v1/me", map[string]string{"password": "bad-password"}, 403, nil)
	run(access, "DELETE", "/api/v1/me", map[string]string{"password": changed}, 204, nil)
	run(access, "GET", "/api/v1/me", nil, 401, nil)
	var removed auth.User
	requireNoError(t, f.db.Unscoped().First(&removed, uid).Error)
	if !removed.DeletedAt.Valid || strings.Contains(removed.Email, "@example.com") || removed.Name != "" || removed.Password != "" || removed.AvatarURL != "" {
		t.Fatal("deleted account retained profile fields")
	}
	var retained exam.ExamSession
	requireNoError(t, f.db.First(&retained, finished.ID).Error)
	if retained.UserID != uid || retained.Status != enums.ExamCompleted {
		t.Fatal("finished exam was not retained")
	}
}
