package learning

import (
	"encoding/json"
	"time"

	"github.com/han/go-ecommerce/internal/common/enums"
	exam "github.com/han/go-ecommerce/internal/exam/model"
)

type StudyDay struct {
	Date    string `json:"date"`
	Answers int    `json:"answers"`
}

type StudyActivity struct {
	Days         []StudyDay `json:"days"`
	Streak       int        `json:"streak"`
	DailyGoal    int        `json:"daily_goal"`
	TodayAnswers int        `json:"today_answers"`
	Timezone     string     `json:"timezone"`
}

// Activity counts submitted answers, including repeats, in Vietnam calendar days.
func (s *Service) Activity(user uint, license string) (StudyActivity, error) {
	out := StudyActivity{Timezone: "Asia/Ho_Chi_Minh", Days: make([]StudyDay, 0, 7)}
	zone := time.FixedZone(out.Timezone, 7*60*60)
	const date = "2006-01-02"
	now := time.Now().In(zone)
	count := map[string]int{}
	add := func(at time.Time, n int) { count[at.In(zone).Format(date)] += n }
	practice := s.DB.Model(&PracticeAttempt{}).Where("user_id = ?", user)
	if license != "" {
		practice = practice.Where("license_type = ?", license)
	}
	var times []time.Time
	if err := practice.Pluck("created_at", &times).Error; err != nil {
		return out, err
	}
	for _, at := range times {
		add(at, 1)
	}

	var sessions []exam.ExamSession
	if err := s.DB.Select("id", "finished_at", "snapshot").Where("user_id = ? AND status IN ? AND finished_at IS NOT NULL",
		user, []enums.ExamStatus{enums.ExamCompleted, enums.ExamTimeout}).Find(&sessions).Error; err != nil {
		return out, err
	}
	type tally struct {
		ExamSessionID uint
		Total         int
	}
	var tallies []tally
	completed := s.DB.Model(&exam.ExamSession{}).Select("id").Where("user_id = ? AND status IN ?",
		user, []enums.ExamStatus{enums.ExamCompleted, enums.ExamTimeout})
	if err := s.DB.Model(&exam.UserAnswer{}).Select("exam_session_id, COUNT(*) AS total").
		Where("exam_session_id IN (?)", completed).Group("exam_session_id").Scan(&tallies).Error; err != nil {
		return out, err
	}
	totals := map[uint]int{}
	for _, row := range tallies {
		totals[row.ExamSessionID] = row.Total
	}
	for _, session := range sessions {
		if license != "" {
			var snap exam.Snapshot
			if err := json.Unmarshal([]byte(session.Snapshot), &snap); err != nil {
				return out, err
			}
			if snap.LicenseType != license {
				continue
			}
		}
		add(*session.FinishedAt, totals[session.ID])
	}
	prefs, err := s.Preferences(user)
	if err != nil {
		return out, err
	}
	out.DailyGoal = prefs.DailyGoal
	out.TodayAnswers = count[now.Format(date)]
	for i := 6; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format(date)
		out.Days = append(out.Days, StudyDay{Date: day, Answers: count[day]})
	}
	start := now
	if out.TodayAnswers == 0 {
		start = start.AddDate(0, 0, -1)
	}
	for day := start; count[day.Format(date)] > 0; day = day.AddDate(0, 0, -1) {
		out.Streak++
	}
	return out, nil
}
