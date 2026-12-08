package database

import (
	auth "github.com/han/go-ecommerce/internal/auth/model"
	"github.com/han/go-ecommerce/internal/learning"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type featureMigration struct {
	Version string `gorm:"primaryKey"`
}

// The legacy core schema still uses AutoMigrate on startup. Feature migrations
// are additive and recorded separately for both PostgreSQL and SQLite.
func migrateLearnerFeatures(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&featureMigration{}); err != nil {
		return err
	}
	migrations := []struct {
		version string
		models  []interface{}
	}{
		{
			version: "20261206_learner_features",
			models: []interface{}{&auth.EmailChallenge{}, &learning.Bookmark{}, &learning.CommonMistake{},
				&learning.StudyPreferences{}, &learning.Notification{}, &learning.Feedback{}, &learning.StudyLesson{}, &learning.PracticeSession{}},
		},
		{
			version: "20261206_revoked_access_tokens",
			models:  []interface{}{&auth.RevokedAccessToken{}},
		},
		{
			version: "20261208_archive_import_receipts",
			models:  []interface{}{&learning.ArchiveImportReceipt{}},
		},
	}
	for _, migration := range migrations {
		var applied int64
		if err := tx.Model(&featureMigration{}).Where("version = ?", migration.version).Count(&applied).Error; err != nil {
			return err
		}
		if applied > 0 {
			continue
		}
		if err := tx.AutoMigrate(migration.models...); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&featureMigration{Version: migration.version}).Error; err != nil {
			return err
		}
	}
	return nil
}
