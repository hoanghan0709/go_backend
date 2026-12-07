package learning

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/han/go-ecommerce/internal/common/enums"
	exam "github.com/han/go-ecommerce/internal/exam/model"
	question "github.com/han/go-ecommerce/internal/question/model"
	"gorm.io/gorm"
)

type QuestionResult struct {
	Source     string    `json:"source"`
	ExamID     uint      `json:"exam_id,omitempty"`
	AnswerID   uint      `json:"answer_id,omitempty"`
	IsCorrect  bool      `json:"is_correct"`
	RecordedAt time.Time `json:"recorded_at"`
	id         uint
}

func (s *Service) QuestionHistory(user, qid uint, f Filter) ([]QuestionResult, int, int, error) {
	var q question.Question
	if err := s.DB.Select("id").Where("published = ?", true).First(&q, qid).Error; err != nil {
		return nil, 0, 0, err
	}
	var practice []PracticeAttempt
	if err := s.DB.Where("user_id = ? AND question_id = ?", user, qid).Find(&practice).Error; err != nil {
		return nil, 0, 0, err
	}
	rows := make([]QuestionResult, 0, len(practice))
	for _, p := range practice {
		rows = append(rows, QuestionResult{Source: "practice", AnswerID: p.AnswerID, IsCorrect: p.IsCorrect, RecordedAt: p.CreatedAt, id: p.ID})
	}

	sessions := s.DB.Model(&exam.ExamSession{}).Where("user_id = ? AND status IN ?", user, []enums.ExamStatus{enums.ExamCompleted, enums.ExamTimeout})
	var exams []exam.ExamSession
	if err := sessions.Select("id", "snapshot", "started_at", "finished_at").Find(&exams).Error; err != nil {
		return nil, 0, 0, err
	}
	var answers []exam.UserAnswer
	ids := s.DB.Session(&gorm.Session{NewDB: true}).Model(&exam.ExamSession{}).Select("id").
		Where("user_id = ? AND status IN ?", user, []enums.ExamStatus{enums.ExamCompleted, enums.ExamTimeout})
	if err := s.DB.Where("question_id = ? AND exam_session_id IN (?)", qid, ids).Find(&answers).Error; err != nil {
		return nil, 0, 0, err
	}
	byExam := make(map[uint]exam.UserAnswer, len(answers))
	for _, answer := range answers {
		byExam[answer.ExamSessionID] = answer
	}
	for _, exam := range exams {
		var snapshot examSnapshot
		if err := json.Unmarshal([]byte(exam.Snapshot), &snapshot); err != nil {
			return nil, 0, 0, err
		}
		for _, q := range snapshot.Questions {
			if q.ID != qid {
				continue
			}
			answer := byExam[exam.ID]
			at := exam.StartedAt
			if exam.FinishedAt != nil {
				at = *exam.FinishedAt
			}
			rows = append(rows, QuestionResult{Source: "exam", ExamID: exam.ID, AnswerID: answer.AnswerID, IsCorrect: answer.IsCorrect, RecordedAt: at, id: exam.ID})
			break
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if !a.RecordedAt.Equal(b.RecordedAt) {
			return a.RecordedAt.After(b.RecordedAt)
		}
		if a.Source != b.Source {
			return a.Source == "exam"
		}
		return a.id > b.id
	})
	wrong := 0
	for _, result := range rows {
		if !result.IsCorrect {
			wrong++
		}
	}
	p, l := f.Bounds()
	start := min(len(rows), (p-1)*l)
	end := min(len(rows), start+l)
	return rows[start:end], len(rows), wrong, nil
}

// Parse only the question identity when joining completed attempts to the history.
type examSnapshot struct {
	Questions []struct {
		ID uint `json:"id"`
	} `json:"questions"`
}
