package account

import (
	"context"
	"errors"
	"strings"
	"time"

	auth "github.com/han/go-ecommerce/internal/auth/model"
	"github.com/han/go-ecommerce/internal/common/enums"
	exam "github.com/han/go-ecommerce/internal/exam/model"
	"github.com/han/go-ecommerce/internal/learning"
	"github.com/han/go-ecommerce/internal/token"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var (
	errCredentials     = errors.New("incorrect current password")
	errChallenge       = errors.New("invalid or expired email token")
	errMailUnavailable = errors.New("email delivery is unavailable")
)

const (
	verifyEmail   = "verify"
	resetPassword = "reset"
)

type Mailer interface {
	Send(ctx context.Context, email, purpose, code string) error
}

type Service struct {
	db     *gorm.DB
	tokens *token.Service
	mail   Mailer
}

func New(db *gorm.DB, tokens *token.Service, mail Mailer) *Service {
	return &Service{db: db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}), tokens: tokens, mail: mail}
}

func (s *Service) SendChallenge(ctx context.Context, userID uint, email, purpose string) error {
	if s.mail == nil {
		return errMailUnavailable
	}
	token, err := s.tokens.GenerateRefreshToken()
	if err != nil {
		return err
	}
	now := time.Now()
	record := auth.EmailChallenge{Purpose: purpose, TokenHash: s.tokens.HashRefreshToken(token),
		SentAt: now, ExpiresAt: now.Add(30 * time.Minute)}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user auth.User
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"})
		if userID != 0 {
			query = query.Where("id = ?", userID)
		} else {
			query = query.Where("email = ?", strings.TrimSpace(email))
		}
		if err := query.First(&user).Error; err != nil {
			return err
		}
		if purpose == verifyEmail && user.EmailVerifiedAt != nil {
			return nil
		}
		var existing auth.EmailChallenge
		err := tx.Where("user_id = ? AND purpose = ?", user.ID, purpose).First(&existing).Error
		if err == nil && now.Sub(existing.SentAt) < time.Minute {
			return nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		record.UserID = user.ID
		email = user.Email
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&record).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) && purpose == resetPassword {
		return nil
	}
	if err != nil || record.UserID == 0 {
		return err
	}
	if err := s.mail.Send(ctx, email, purpose, token); err != nil {
		// Only clear the attempt we just made. A newer request may already exist.
		if cleanup := s.db.Where("token_hash = ?", record.TokenHash).Delete(&auth.EmailChallenge{}).Error; cleanup != nil {
			return errors.Join(errMailUnavailable, cleanup)
		}
		// Keep the public reset response identical for known and unknown accounts.
		if purpose == resetPassword {
			return nil
		}
		return errMailUnavailable
	}
	return nil
}

func (s *Service) ConsumeChallenge(ctx context.Context, purpose, token, password string, userID uint) error {
	if len(password) > 72 {
		return learning.Invalid("password must be at most 72 bytes")
	}
	hash := s.tokens.HashRefreshToken(token)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var record auth.EmailChallenge
		if err := tx.Where("token_hash = ? AND purpose = ?", hash, purpose).First(&record).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errChallenge
			}
			return err
		}
		if userID != 0 && record.UserID != userID {
			return errChallenge
		}
		var user auth.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, record.UserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errChallenge
			}
			return err
		}
		now := time.Now()
		result := tx.Model(&auth.EmailChallenge{}).Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", hash, now).Update("used_at", now)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errChallenge
		}
		if purpose == verifyEmail {
			return tx.Model(&user).Update("email_verified_at", now).Error
		}
		passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if err := tx.Model(&user).Updates(map[string]interface{}{"password": string(passwordHash), "credentials_changed_at": now}).Error; err != nil {
			return err
		}
		return revokeRefresh(tx, user.ID, "")
	})
}

func revokeRefresh(tx *gorm.DB, user uint, tokenHash string) error {
	query := tx.Model(&auth.RefreshToken{}).Where("user_id = ? AND revoked_at IS NULL", user)
	if tokenHash != "" {
		query = query.Where("token_hash = ?", tokenHash)
	}
	return query.Update("revoked_at", time.Now()).Error
}

func (s *Service) Logout(ctx context.Context, user uint, refreshToken, accessToken string) error {
	claims, err := s.tokens.Parse(accessToken)
	if err != nil || claims.ExpiresAt == nil || claims.UserID != user {
		return errCredentials
	}
	blocked := auth.RevokedAccessToken{TokenHash: s.tokens.HashRefreshToken(accessToken), UserID: user, ExpiresAt: claims.ExpiresAt.Time}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owner auth.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&owner, user).Error; err != nil {
			return err
		}
		if err := tx.Where("expires_at <= ?", time.Now()).Delete(&auth.RevokedAccessToken{}).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&blocked).Error; err != nil {
			return err
		}
		return revokeRefresh(tx, user, s.tokens.HashRefreshToken(refreshToken))
	})
}

func (s *Service) ChangePassword(ctx context.Context, id uint, current, newPassword string) error {
	if len(newPassword) > 72 {
		return learning.Invalid("password must be at most 72 bytes")
	}
	return s.withPassword(ctx, id, current, func(tx *gorm.DB, user *auth.User) error {
		hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if err := tx.Model(user).Updates(map[string]interface{}{"password": string(hash), "credentials_changed_at": time.Now()}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ? AND purpose = ?", id, resetPassword).Delete(&auth.EmailChallenge{}).Error; err != nil {
			return err
		}
		return revokeRefresh(tx, id, "")
	})
}

func (s *Service) UpdateProfile(ctx context.Context, user uint, name, avatar *string) (auth.User, error) {
	var out auth.User
	fields := map[string]interface{}{}
	if name != nil {
		fields["name"] = strings.TrimSpace(*name)
	}
	if avatar != nil {
		fields["avatar_url"] = *avatar
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&out, user).Error; err != nil {
			return err
		}
		return tx.Model(&out).Updates(fields).Error
	})
	return out, err
}

func (s *Service) Delete(ctx context.Context, id uint, password string) error {
	return s.withPassword(ctx, id, password, func(tx *gorm.DB, user *auth.User) error {
		// Finished results retain their internal owner key. Close unfinished exams before deleting notification and study data.
		now := time.Now()
		if err := tx.Model(&exam.ExamSession{}).Where("user_id = ? AND status = ?", id, enums.ExamDoing).
			Updates(map[string]interface{}{"status": enums.ExamCancelled, "finished_at": now}).Error; err != nil {
			return err
		}
		models := []interface{}{&auth.EmailChallenge{}, &auth.RefreshToken{}, &auth.RevokedAccessToken{}, &learning.Bookmark{}, &learning.StudyPreferences{},
			&learning.PracticeSession{}, &learning.PracticeAttempt{}, &learning.Notification{}, &learning.Feedback{}}
		for _, model := range models {
			if err := tx.Unscoped().Where("user_id = ?", id).Delete(model).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(user).Updates(map[string]interface{}{"name": "", "email": "", "password": "", "avatar_url": "",
			"current_license_type": "", "role": "learner", "email_verified_at": nil, "credentials_changed_at": nil}).Error; err != nil {
			return err
		}
		return tx.Delete(user).Error
	})
}

func (s *Service) withPassword(ctx context.Context, id uint, password string, operation func(*gorm.DB, *auth.User) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user auth.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, id).Error; err != nil {
			return err
		}
		if len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
			return errCredentials
		}
		return operation(tx, &user)
	})
}
