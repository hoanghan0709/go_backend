package auth

import "time"

type RevokedAccessToken struct {
	TokenHash string    `gorm:"size:64;primaryKey"`
	UserID    uint      `gorm:"index;not null"`
	ExpiresAt time.Time `gorm:"index;not null"`
}
