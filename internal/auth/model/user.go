package auth

import (
	"gorm.io/gorm"
	"time"
)

type User struct {
	gorm.Model
	// ID       uint `gorm:"primaryKey"`
	CurrentLicenseType   string `gorm:"size:10" json:"current_license_type"`
	Name                 string
	AvatarURL            string `gorm:"size:2048"`
	EmailVerifiedAt      *time.Time
	CredentialsChangedAt *time.Time
	Email                string
	Password             string         `json:"-"`
	Role                 string         `gorm:"not null;default:learner" json:"role"`
	RefreshTokens        []RefreshToken `gorm:"foreignKey:UserID"`
}

// //User là database.//DTO là API
// //Database ID CreatedAt UpdatedAt Password =====> Flutter đâu cần gửi CreatedAt. Nên phải tách.
