package models

import (
	"github.com/google/uuid"
	"time"
)

type Enrolment struct {
	CourseID   uuid.UUID `gorm:"type:text;primaryKey" json:"course_id"`
	UserID     uuid.UUID `gorm:"type:text;primaryKey" json:"user_id"`
	Membership string    `gorm:"not null;check:membership IN ('student','ta')" json:"membership"`
}
type DeadlineOverride struct {
	AssignmentID uuid.UUID `gorm:"type:text;primaryKey" json:"assignment_id"`
	StudentID    uuid.UUID `gorm:"type:text;primaryKey" json:"student_id"`
	Deadline     time.Time `gorm:"not null" json:"deadline"`
}
type GradeHistory struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	SubmissionID uuid.UUID `gorm:"type:text;not null;index" json:"submission_id"`
	ActorID      uuid.UUID `gorm:"type:text;not null" json:"actor_id"`
	RawScore     int
	AwardedScore int
	CreatedAt    time.Time
}
type FingerprintRecord struct {
	SubmissionID uuid.UUID `gorm:"type:text;primaryKey" json:"submission_id"`
	Fingerprints string    `gorm:"type:text;not null" json:"-"`
}
type SimilarityEvidence struct {
	SubmissionID uuid.UUID `gorm:"type:text;primaryKey" json:"submission_id"`
	OtherID      uuid.UUID `gorm:"type:text;primaryKey" json:"other_id"`
	Score        float64   `json:"score"`
	Matches      string    `gorm:"type:text" json:"matches"`
}
