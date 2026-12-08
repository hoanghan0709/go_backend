package learning

import (
	question "github.com/han/go-ecommerce/internal/question/model"
	examTest "github.com/han/go-ecommerce/internal/test/model"
)

type LicenseAvailability struct {
	LicenseType        string `json:"license_type"`
	PublishedQuestions int64  `json:"published_questions"`
	PublishedTests     int64  `json:"published_tests"`
	PublishedTemplates int64  `json:"published_templates"`
}

func (s *Service) Availability(license string) (LicenseAvailability, error) {
	result := LicenseAvailability{LicenseType: license}
	if !ValidLicense(license) {
		return result, Invalid("invalid license_type")
	}
	for _, target := range []struct {
		model interface{}
		count *int64
	}{
		{&question.Question{}, &result.PublishedQuestions}, {&examTest.Test{}, &result.PublishedTests}, {&ExamTemplate{}, &result.PublishedTemplates},
	} {
		if err := s.DB.Model(target.model).Where("license_type = ? AND published = ?", license, true).Count(target.count).Error; err != nil {
			return result, err
		}
	}
	return result, nil
}
