package learning

import (
	"encoding/json"
	"errors"
	"github.com/han/go-ecommerce/internal/common/enums"
	exam "github.com/han/go-ecommerce/internal/exam/model"
	"slices"
	"time"

	question "github.com/han/go-ecommerce/internal/question/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrPracticeSessionClosed = errors.New("practice session is complete")

type PracticeSession struct {
	ID          uint                     `json:"id"`
	UserID      uint                     `gorm:"index" json:"-"`
	LicenseType string                   `json:"license_type"`
	Mode        string                   `json:"mode"`
	QuestionIDs []uint                   `gorm:"serializer:json" json:"question_ids"`
	Attempts    map[uint]PracticeAttempt `gorm:"serializer:json" json:"attempts"`
	Position    int                      `json:"position"`
	CreatedAt   time.Time                `json:"created_at"`
	CompletedAt *time.Time               `json:"completed_at"`
}

func (s *Service) StartPracticeSession(user uint, mode string, examID uint, f Filter) (PracticeSession, error) {
	session := PracticeSession{UserID: user, LicenseType: f.License, Mode: mode,
		QuestionIDs: []uint{}, Attempts: map[uint]PracticeAttempt{}}
	var questions []question.Question
	var err error
	if mode != "exam-review" && examID != 0 {
		return session, Invalid("exam_id is only supported for exam-review")
	}
	f.Page = 1
	switch mode {
	case "wrong":
		questions, _, err = s.WrongQuestions(user, f)
	case "common-mistakes":
		questions, _, err = s.CollectionQuestions(f, user, mode)
	case "critical":
		yes := true
		f.Critical = &yes
		questions, _, err = s.Questions(f, false)
	case "exam-review":
		if examID == 0 {
			return session, Invalid("exam_id is required for exam-review")
		}
		questions, session.LicenseType, err = s.examReviewQuestions(user, examID, f)
	case "topic":
		questions, _, err = s.Questions(f, false)
	default:
		return session, Invalid("invalid practice mode")
	}
	if err != nil {
		return session, err
	}
	if len(questions) == 0 {
		return session, Invalid("no published questions match this practice session")
	}
	for _, q := range questions {
		session.QuestionIDs = append(session.QuestionIDs, q.ID)
	}
	err = s.learnerWrite(user, func(tx *gorm.DB) error { return tx.Create(&session).Error })
	return session, err
}

func (s *Service) PracticeSession(user, id uint) (PracticeSession, []question.Question, error) {
	var session PracticeSession
	if err := s.DB.Where("user_id = ?", user).First(&session, id).Error; err != nil {
		return session, nil, err
	}
	rows := []question.Question{}
	err := s.DB.Preload("Answers", orderedPracticeAnswers).Where("published = ? AND id IN ?", true, session.QuestionIDs).Find(&rows).Error
	byID := make(map[uint]question.Question, len(rows))
	for _, q := range rows {
		byID[q.ID] = q
	}
	ordered := make([]question.Question, 0, len(rows))
	for _, id := range session.QuestionIDs {
		if q, found := byID[id]; found {
			ordered = append(ordered, q)
		}
	}
	return session, ordered, err
}

func orderedPracticeAnswers(db *gorm.DB) *gorm.DB { return db.Order("\"order\" ASC") }

func (s *Service) UpdatePracticeSession(user, id uint, position *int, complete bool) (PracticeSession, error) {
	var session PracticeSession
	err := s.learnerWrite(user, func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", user).First(&session, id).Error; err != nil {
			return err
		}
		if session.CompletedAt != nil {
			if complete {
				return nil
			}
			return ErrPracticeSessionClosed
		}
		if complete {
			now := time.Now()
			session.CompletedAt = &now
			return tx.Model(&session).Update("completed_at", now).Error
		}
		if position == nil || *position < 0 || *position >= len(session.QuestionIDs) {
			return Invalid("position is outside the session")
		}
		session.Position = *position
		return tx.Model(&session).Update("position", *position).Error
	})
	return session, err
}

func (s *Service) AnswerPracticeSession(user, id, qid, aid uint) (PracticeAttempt, question.Question, error) {
	var attempt PracticeAttempt
	var q question.Question
	err := s.learnerWrite(user, func(tx *gorm.DB) error {
		var session PracticeSession
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", user).First(&session, id).Error; err != nil {
			return err
		}
		if !slices.Contains(session.QuestionIDs, qid) {
			return Invalid("question is outside the session")
		}
		if old, ok := session.Attempts[qid]; ok {
			if old.AnswerID != aid {
				return Invalid("question is already answered in this session")
			}
			attempt = old
			return tx.Preload("Answers", orderedPracticeAnswers).Where("published = ?", true).First(&q, qid).Error
		}
		if session.CompletedAt != nil {
			return ErrPracticeSessionClosed
		}
		var err error
		attempt, q, err = recordPractice(tx, user, qid, aid)
		if err != nil {
			return err
		}
		session.Attempts[qid] = attempt
		return tx.Select("attempts").Updates(&session).Error
	})
	return attempt, q, err
}

func (s *Service) examReviewQuestions(user, id uint, f Filter) ([]question.Question, string, error) {
	var session exam.ExamSession
	if err := s.DB.Where("user_id = ? AND status IN ?", user, []enums.ExamStatus{enums.ExamCompleted, enums.ExamTimeout}).
		First(&session, id).Error; err != nil {
		return nil, "", err
	}
	var snapshot exam.Snapshot
	if err := json.Unmarshal([]byte(session.Snapshot), &snapshot); err != nil {
		return nil, "", err
	}
	var correct []uint
	if err := s.DB.Model(&exam.UserAnswer{}).Where("exam_session_id = ? AND is_correct = ?", id, true).Pluck("question_id", &correct).Error; err != nil {
		return nil, "", err
	}
	ids := make([]uint, 0, len(snapshot.Questions))
	for _, q := range snapshot.Questions {
		if !slices.Contains(correct, q.ID) {
			ids = append(ids, q.ID)
		}
	}
	f.License = snapshot.LicenseType
	rows, _, err := s.listQuestions(s.DB.Model(&question.Question{}).Where("id IN ?", ids), f, false)
	return rows, snapshot.LicenseType, err
}
