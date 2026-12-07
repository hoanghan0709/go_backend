package learning

import (
	"strings"
	"time"

	authrepo "github.com/han/go-ecommerce/internal/auth/repository"
	question "github.com/han/go-ecommerce/internal/question/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Bookmark struct {
	UserID     uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	QuestionID uint      `gorm:"primaryKey;autoIncrement:false" json:"question_id"`
	CreatedAt  time.Time `json:"created_at"`
}

type CommonMistake struct {
	QuestionID uint `gorm:"primaryKey;autoIncrement:false"`
}

type StudyPreferences struct {
	UserID          uint   `gorm:"primaryKey;autoIncrement:false" json:"-"`
	DailyGoal       int    `json:"daily_goal" binding:"min=0,max=1000"`
	ReminderEnabled bool   `json:"reminder_enabled"`
	ReminderTime    string `json:"reminder_time" binding:"omitempty,datetime=15:04"`
	ReminderDays    []int  `json:"reminder_days" gorm:"serializer:json" binding:"max=7,unique,dive,min=1,max=7"`
	Theme           string `json:"theme" binding:"required,oneof=system light dark"`
}

type Notification struct {
	ID        uint       `json:"id"`
	UserID    uint       `gorm:"index" json:"-"`
	Kind      string     `json:"kind"`
	ExamID    *uint      `gorm:"uniqueIndex" json:"exam_id,omitempty"`
	ReadAt    *time.Time `json:"read_at"`
	CreatedAt time.Time  `json:"created_at"`
}

type FeedbackInput struct {
	QuestionID   *uint  `json:"question_id"`
	Reason       string `json:"reason" binding:"required,max=120"`
	Description  string `json:"description" binding:"required,max=2000"`
	ContactEmail string `json:"contact_email,omitempty" binding:"omitempty,email,max=255"`
}

type Feedback struct {
	ID           uint      `json:"id"`
	UserID       uint      `gorm:"index" json:"-"`
	QuestionID   *uint     `json:"question_id,omitempty"`
	Reason       string    `json:"reason" binding:"required,max=120"`
	Description  string    `json:"description" binding:"required,max=2000"`
	ContactEmail string    `json:"contact_email,omitempty" binding:"omitempty,email,max=255"`
	Status       string    `json:"status" gorm:"size:20;not null"`
	CreatedAt    time.Time `json:"created_at"`
}

type StudyLessonInput struct {
	LicenseType string `json:"license_type" gorm:"index" binding:"required"`
	Title       string `json:"title" binding:"required,max=150"`
	Content     string `json:"content" binding:"required,max=20000"`
	SourceURL   string `json:"source_url,omitempty" binding:"omitempty,http_url,max=2000"`
	Published   bool   `json:"published"`
}

type StudyLesson struct {
	ID uint `json:"id"`
	StudyLessonInput
}

func (s *Service) SetQuestionCollection(user, id uint, curated, enabled bool) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if !curated {
			if err := authrepo.LockActiveUser(tx, user); err != nil {
				return err
			}
		}
		var row interface{} = &Bookmark{UserID: user, QuestionID: id}
		query := tx.Where("user_id = ? AND question_id = ?", user, id)
		if curated {
			row = &CommonMistake{QuestionID: id}
			query = tx.Where("question_id = ?", id)
		}
		if !enabled {
			return query.Delete(row).Error
		}
		var q question.Question
		if err := tx.Where("published = ?", true).First(&q, id).Error; err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error
	})
}

func (s *Service) Preferences(user uint) (StudyPreferences, error) {
	p := StudyPreferences{UserID: user, Theme: "system", ReminderDays: []int{}}
	err := s.DB.Where("user_id = ?", user).Limit(1).Find(&p).Error
	if p.ReminderDays == nil {
		p.ReminderDays = []int{}
	}
	return p, err
}

func (s *Service) SavePreferences(p StudyPreferences) error {
	if p.ReminderEnabled && (p.ReminderTime == "" || len(p.ReminderDays) == 0) {
		return Invalid("enabled reminders require reminder_time and reminder_days")
	}
	if p.ReminderDays == nil {
		p.ReminderDays = []int{}
	}
	return s.learnerWrite(p.UserID, func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&p).Error
	})
}

func (s *Service) CreateFeedback(user uint, input FeedbackInput) (Feedback, error) {
	report := Feedback{UserID: user, QuestionID: input.QuestionID, Reason: strings.TrimSpace(input.Reason),
		Description: strings.TrimSpace(input.Description), ContactEmail: input.ContactEmail, Status: "OPEN"}
	if report.Reason == "" || report.Description == "" {
		return report, Invalid("reason and description must not be blank")
	}
	err := s.learnerWrite(user, func(tx *gorm.DB) error {
		if report.QuestionID != nil {
			var q question.Question
			if err := tx.Where("published = ?", true).First(&q, *report.QuestionID).Error; err != nil {
				return err
			}
		}
		return tx.Create(&report).Error
	})
	return report, err
}

func (s *Service) SetFeedbackStatus(id uint, status string) error {
	return requireUpdate(s.DB.Model(&Feedback{}).Where("id = ?", id).Update("status", status))
}

func (s *Service) MarkNotificationRead(user, id uint) error {
	return requireUpdate(s.DB.Model(&Notification{}).Where("user_id = ? AND id = ?", user, id).
		Update("read_at", gorm.Expr("COALESCE(read_at, ?)", time.Now())))
}

func requireUpdate(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s *Service) SaveLesson(id uint, in StudyLessonInput) (StudyLesson, error) {
	lesson := StudyLesson{ID: id, StudyLessonInput: in}
	if id == 0 {
		err := s.DB.Create(&lesson).Error
		return lesson, err
	}
	err := requireUpdate(s.DB.Model(&StudyLesson{}).Where("id = ?", id).
		Select("license_type", "title", "content", "source_url", "published").Updates(&lesson))
	return lesson, err
}

func (s *Service) learnerWrite(user uint, write func(*gorm.DB) error) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := authrepo.LockActiveUser(tx, user); err != nil {
			return err
		}
		return write(tx)
	})
}
