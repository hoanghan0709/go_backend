package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	auth "github.com/han/go-ecommerce/internal/auth/model"
	"github.com/han/go-ecommerce/internal/database"
	"github.com/han/go-ecommerce/internal/learning"
	question "github.com/han/go-ecommerce/internal/question/model"
	"github.com/han/go-ecommerce/internal/server"
)

func TestLearningArchiveTransfer(t *testing.T) {
	source := setup(t)
	sourceRouter := server.NewRouter(source.db, source.jwt)
	const path = "/api/v1/admin/learning-archive"
	adminJWT, err := source.jwt.GenerateAccessToken(source.admin.ID)
	requireNoError(t, err)
	learnerJWT, err := source.jwt.GenerateAccessToken(source.user.ID)
	requireNoError(t, err)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if res := request(t, sourceRouter, "", method, path, nil); res.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s: %d", method, res.Code)
		}
		if res := request(t, sourceRouter, learnerJWT, method, path, nil); res.Code != http.StatusForbidden {
			t.Fatalf("learner %s: %d", method, res.Code)
		}
	}

	removed := &source.questions[1]
	requireNoError(t, source.db.Delete(removed).Error)
	requireNoError(t, source.db.Create(&learning.CommonMistake{QuestionID: source.questions[0].ID}).Error)
	lesson := learning.StudyLesson{StudyLessonInput: learning.StudyLessonInput{
		LicenseType: "A1", Title: "Bài học mẫu", Content: "Nội dung mẫu", Published: true,
	}}
	requireNoError(t, source.db.Create(&lesson).Error)

	exported := request(t, sourceRouter, adminJWT, http.MethodGet, path, nil)
	if exported.Code != http.StatusOK || exported.Header().Get("Content-Disposition") == "" {
		t.Fatalf("export: %d %s", exported.Code, exported.Body.String())
	}
	if strings.Contains(exported.Body.String(), source.user.Email) {
		t.Fatal("learner account included in export")
	}
	var archive learning.Archive
	requireNoError(t, json.Unmarshal(exported.Body.Bytes(), &archive))
	if len(archive.Tables["questions"]) != len(source.questions) ||
		len(archive.Tables["common_mistakes"]) != 1 || len(archive.Tables["study_lessons"]) != 1 {
		t.Fatal("archive is missing learning content")
	}

	dsn, file := testDatabaseConfig(t)
	target, err := database.Open(dsn, file)
	requireNoError(t, err)
	pool, err := target.DB()
	requireNoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	targetAdmin := auth.User{Email: "destination@example.com", Role: "admin"}
	requireNoError(t, target.Create(&targetAdmin).Error)
	category := source.questions[0].Category
	requireNoError(t, target.Create(&category).Error)
	targetJWT, err := source.jwt.GenerateAccessToken(targetAdmin.ID)
	requireNoError(t, err)
	targetRouter := server.NewRouter(target, source.jwt)

	valid := archive.Tables["common_mistakes"][0][0]
	bad := "999999"
	archive.Tables["common_mistakes"][0][0] = &bad
	if res := request(t, targetRouter, targetJWT, http.MethodPost, path, archive); res.Code != http.StatusBadRequest {
		t.Fatalf("orphan import: %d %s", res.Code, res.Body.String())
	}
	var count int64
	requireNoError(t, target.Unscoped().Model(&question.Question{}).Count(&count).Error)
	if count != 0 {
		t.Fatalf("failed import partially wrote %d questions", count)
	}
	archive.Tables["common_mistakes"][0][0] = valid

	requireNoError(t, target.Model(&category).Update("name", "Chủ đề riêng của máy đích").Error)
	if res := request(t, targetRouter, targetJWT, http.MethodPost, path, archive); res.Code != http.StatusConflict ||
		!strings.Contains(res.Body.String(), "bảng categories, ID ") {
		t.Fatalf("conflicting category: %d %s", res.Code, res.Body.String())
	}
	requireNoError(t, target.Unscoped().Model(&question.Question{}).Count(&count).Error)
	if count != 0 {
		t.Fatalf("conflicting import partially wrote %d questions", count)
	}
	requireNoError(t, target.Model(&category).Update("name", source.questions[0].Category.Name).Error)

	destinationQuestion := source.questions[0]
	destinationQuestion.ID = 999999
	requireNoError(t, target.Omit("Category", "Answers", "RoadSign").Create(&destinationQuestion).Error)
	if res := request(t, targetRouter, targetJWT, http.MethodPost, path, archive); res.Code != http.StatusConflict ||
		!strings.Contains(res.Body.String(), "ràng buộc duy nhất") {
		t.Fatalf("conflicting question position: %d %s", res.Code, res.Body.String())
	}
	requireNoError(t, target.Unscoped().Model(&question.Question{}).Count(&count).Error)
	if count != 1 {
		t.Fatalf("question conflict changed destination content: %d", count)
	}
	requireNoError(t, target.Unscoped().Delete(&destinationQuestion).Error)

	if res := request(t, targetRouter, targetJWT, http.MethodPost, path, archive); res.Code != http.StatusCreated {
		t.Fatalf("import: %d %s", res.Code, res.Body.String())
	} else if !strings.Contains(res.Body.String(), `"categories":0`) || !strings.Contains(res.Body.String(), `"skipped":1`) {
		t.Fatalf("existing category should be reused: %s", res.Body.String())
	}
	if res := request(t, targetRouter, targetJWT, http.MethodPost, path, archive); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"questions":0`) {
		t.Fatalf("repeat import: %d %s", res.Code, res.Body.String())
	}

	extra := append([]*string(nil), archive.Tables["answers"][0]...)
	extra[0] = &bad
	archive.Tables["answers"] = append(archive.Tables["answers"], extra)
	if res := request(t, targetRouter, targetJWT, http.MethodPost, path, archive); res.Code != http.StatusConflict ||
		!strings.Contains(res.Body.String(), "answers có liên kết khác") {
		t.Fatalf("extra answer for an existing question: %d %s", res.Code, res.Body.String())
	}

	var copied question.Question
	requireNoError(t, target.Unscoped().First(&copied, removed.ID).Error)
	if !copied.DeletedAt.Valid || copied.Content != removed.Content {
		t.Fatal("soft-deleted question did not round-trip")
	}
	requireNoError(t, target.Model(&auth.User{}).Count(&count).Error)
	if count != 1 {
		t.Fatalf("expected only the destination account, got %d", count)
	}
	newLesson := learning.StudyLesson{StudyLessonInput: lesson.StudyLessonInput}
	requireNoError(t, target.Create(&newLesson).Error)
	if newLesson.ID <= lesson.ID {
		t.Fatalf("sequence was not advanced: new ID %d, imported ID %d", newLesson.ID, lesson.ID)
	}
}
