package auth

import "time"

type EmailChallenge struct {
	UserID    uint   `gorm:"primaryKey;autoIncrement:false"`
	Purpose   string `gorm:"primaryKey;size:16"`
	TokenHash string `gorm:"size:64;uniqueIndex;not null"`
	ExpiresAt time.Time
	SentAt    time.Time
	UsedAt    *time.Time
}
