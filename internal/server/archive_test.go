package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	answer "github.com/han/go-ecommerce/internal/answer/model"
	auth "github.com/han/go-ecommerce/internal/auth/model"
	"github.com/han/go-ecommerce/internal/database"
	"github.com/han/go-ecommerce/internal/learning"
	question "github.com/han/go-ecommerce/internal/question/model"
	"github.com/han/go-ecommerce/internal/server"
	test "github.com/han/go-ecommerce/internal/test/model"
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

func TestLearningArchiveCopyWithConflictingIDs(t *testing.T) {
	source, destination := setup(t), setup(t)
	srcCategory, err := source.service.SaveCategory(0, learning.CategoryInput{Name: "Chủ đề từ máy local", Type: "SIGN"})
	requireNoError(t, err)
	dstCategory, err := destination.service.SaveCategory(0, learning.CategoryInput{Name: "Chủ đề của server", Type: "SIGN"})
	requireNoError(t, err)
	if srcCategory.ID != dstCategory.ID {
		t.Fatal("test requires conflicting category IDs")
	}
	sourceSign, err := source.service.SaveRoadSign(0, learning.RoadSignInput{
		Code: "LOCAL-EXAMPLE", Name: "Biển báo minh họa local", Image: "/media/gplx/example.png",
		Meaning: "Dữ liệu kiểm thử", SignType: "WARNING", LicenseType: "A1", CategoryID: srcCategory.ID, Published: true,
	})
	requireNoError(t, err)
	destSign, err := destination.service.SaveRoadSign(0, learning.RoadSignInput{
		Code: "SERVER-EXAMPLE", Name: "Biển báo minh họa server", SignType: "WARNING", LicenseType: "A1", CategoryID: dstCategory.ID,
	})
	requireNoError(t, err)
	localQuestion := source.input
	localQuestion.CategoryID = srcCategory.ID
	localQuestion.RoadSignID = &sourceSign.ID
	localQuestion.Title = "Câu hỏi mẫu từ máy local"
	_, err = source.service.SaveQuestion(source.questions[0].ID, localQuestion)
	requireNoError(t, err)
	template := learning.ExamTemplate{
		Name: "Cấu hình mẫu local", LicenseType: "A1",
		Config: learning.GenerateInput{Quotas: []learning.Quota{{CategoryID: srcCategory.ID, Count: 1}}},
	}
	requireNoError(t, source.db.Create(&template).Error)

	for _, side := range []*fixture{source, destination} {
		requireNoError(t, side.db.Create(&learning.CrawlRecord{
			Source: "archive-test", LicenseType: "A1", RemoteID: 1, QuestionID: side.questions[0].ID,
			Fingerprint: "test-only",
		}).Error)
	}
	const path = "/api/v1/admin/learning-archive"
	sourceToken, err := source.jwt.GenerateAccessToken(source.admin.ID)
	requireNoError(t, err)
	destToken, err := destination.jwt.GenerateAccessToken(destination.admin.ID)
	requireNoError(t, err)
	exported := request(t, server.NewRouter(source.db, source.jwt), sourceToken, http.MethodGet, path, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export: %d %s", exported.Code, exported.Body.String())
	}
	router := server.NewRouter(destination.db, destination.jwt)
	payload := json.RawMessage(exported.Body.Bytes())
	if res := request(t, router, destToken, http.MethodPost, path, payload); res.Code != http.StatusConflict ||
		!strings.Contains(res.Body.String(), "bảng categories, ID ") {
		t.Fatalf("expected category conflict: %d %s", res.Code, res.Body.String())
	}
	requireNoError(t, destination.db.Model(destSign).Update("code", sourceSign.Code).Error)
	if res := request(t, router, destToken, http.MethodPost, path+"?mode=copy", payload); res.Code != http.StatusConflict ||
		!strings.Contains(res.Body.String(), "biển báo") {
		t.Fatalf("unsafe sign reuse: %d %s", res.Code, res.Body.String())
	}
	requireNoError(t, destination.db.Model(destSign).Update("code", "SERVER-EXAMPLE").Error)
	if res := request(t, router, destToken, http.MethodPost, path+"?mode=copy", payload); res.Code != http.StatusCreated ||
		!strings.Contains(res.Body.String(), `"questions":2`) || !strings.Contains(res.Body.String(), `"crawl_records":0`) {
		t.Fatalf("copy: %d %s", res.Code, res.Body.String())
	}
	if res := request(t, router, destToken, http.MethodPost, path+"?mode=copy", payload); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"questions":0`) {
		t.Fatalf("repeat copy: %d %s", res.Code, res.Body.String())
	}

	var copied question.Question
	requireNoError(t, destination.db.Preload("Category").Preload("RoadSign").Preload("Answers").
		Where("title = ?", localQuestion.Title).First(&copied).Error)
	if copied.ID <= destination.questions[1].ID || copied.CategoryID == dstCategory.ID ||
		copied.Category.Name != srcCategory.Name || copied.RoadSign == nil || copied.RoadSign.ID == destSign.ID ||
		copied.RoadSign.CategoryID != copied.CategoryID || len(copied.Answers) != 2 {
		t.Fatal("copied question, sign and answers are not linked to the copied category")
	}
	var archived answer.Answer
	requireNoError(t, destination.db.Unscoped().Where("question_id = ? AND deleted_at IS NOT NULL", copied.ID).First(&archived).Error)
	if archived.Label != fmt.Sprintf("archived-%d", archived.ID) || archived.Order != -int(archived.ID) {
		t.Fatal("copied archived answer still uses its old ID")
	}
	var importedTemplate learning.ExamTemplate
	requireNoError(t, destination.db.Where("name = ?", template.Name).First(&importedTemplate).Error)
	if importedTemplate.Config.Quotas[0].CategoryID != copied.CategoryID {
		t.Fatal("template quota has the old category ID")
	}
	var copiedLinks []test.TestQuestion
	requireNoError(t, destination.db.Where("test_id > ?", destination.test.ID).Find(&copiedLinks).Error)
	if len(copiedLinks) != 2 {
		t.Fatalf("expected two copied test links, got %d", len(copiedLinks))
	}
	for _, link := range copiedLinks {
		if link.QuestionID <= destination.questions[1].ID {
			t.Fatal("copied test references an original destination question")
		}
	}
	requireNoError(t, destination.db.First(dstCategory, dstCategory.ID).Error)
	if dstCategory.Name != "Chủ đề của server" {
		t.Fatal("copy overwrote an existing category")
	}
}
