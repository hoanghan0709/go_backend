package repository

import (
	auth "github.com/han/go-ecommerce/internal/auth/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LockActiveUser serializes new account-owned writes with account anonymization.
func LockActiveUser(tx *gorm.DB, user uint) error {
	var row auth.User
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&row, user).Error
}
