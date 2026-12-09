package handlers

import (
	"encoding/csv"
	"errors"
	"fmt"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strconv"
	"time"
	"turnin/internal/apierr"
	"turnin/internal/middleware"
	"turnin/internal/models"
)

func member(db *gorm.DB, course, uid uuid.UUID, role string) (bool, error) {
	var n int64
	err := db.Model(&models.Enrolment{}).Where("course_id = ? AND user_id = ? AND membership = ?", course, uid, role).Count(&n).Error
	return n > 0, err
}
func staff(db *gorm.DB, course, uid uuid.UUID) (bool, error) {
	var n int64
	if err := db.Model(&models.Course{}).Where("id = ? AND professor_id = ?", course, uid).Count(&n).Error; err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	return member(db, course, uid, "ta")
}
func staffCourses(db *gorm.DB, uid uuid.UUID) *gorm.DB {
	return db.Model(&models.Course{}).Select("id").Where("professor_id = ? OR id IN (?)", uid, db.Model(&models.Enrolment{}).Select("course_id").Where("user_id = ? AND membership = ?", uid, "ta"))
}
func effectiveDeadline(db *gorm.DB, a models.Assignment, uid uuid.UUID) (time.Time, error) {
	var o models.DeadlineOverride
	err := db.Where("assignment_id = ? AND student_id = ?", a.ID, uid).First(&o).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return a.Deadline, nil
	}
	return o.Deadline, err
}
func penalty(raw, max, rate int, submitted, due time.Time) int {
	if rate < 0 || !submitted.After(due) {
		return raw
	}
	days := math.Ceil(submitted.Sub(due).Hours() / 24)
	deduction := math.Ceil(float64(max) * float64(rate) * days / 100)
	return int(math.Max(0, float64(raw)-deduction))
}

type PolicyHandler struct{ db *gorm.DB }

func NewPolicyHandler(db *gorm.DB) *PolicyHandler { return &PolicyHandler{db} }
func (h *PolicyHandler) owner(c *fiber.Ctx, course uuid.UUID) (uuid.UUID, error) {
	uid, err := middleware.ClaimsFrom(c).UserID()
	if err != nil {
		return uuid.Nil, apierr.Unauthorized("invalid_token", "Invalid subject")
	}
	var n int64
	if err = h.db.WithContext(c.UserContext()).Model(&models.Course{}).Where("id = ? AND professor_id = ?", course, uid).Count(&n).Error; err != nil {
		return uid, err
	}
	if n == 0 {
		return uid, apierr.Forbidden("not_course_owner", "Only the course owner can modify policy")
	}
	return uid, nil
}
func (h *PolicyHandler) Enrol(c *fiber.Ctx) error {
	course, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return apierr.BadRequest("invalid_id", "Invalid course")
	}
	if _, err = h.owner(c, course); err != nil {
		return err
	}
	var req struct {
		UserID     uuid.UUID `json:"user_id"`
		Membership string    `json:"membership"`
	}
	if err = c.BodyParser(&req); err != nil {
		return apierr.BadRequest("invalid_body", "Invalid enrolment")
	}
	var u models.User
	if err = h.db.First(&u, "id = ?", req.UserID).Error; err != nil {
		return apierr.NotFound("user_not_found", "Unknown user")
	}
	if (req.Membership == "student" && u.Role != models.RoleStudent) || (req.Membership == "ta" && u.Role != models.RoleProfessor) || (req.Membership != "student" && req.Membership != "ta") {
		return apierr.BadRequest("invalid_membership", "Student membership requires a student account; TA requires a teaching account")
	}
	e := models.Enrolment{CourseID: course, UserID: req.UserID, Membership: req.Membership}
	if err = h.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "course_id"}, {Name: "user_id"}}, DoUpdates: clause.AssignmentColumns([]string{"membership"})}).Create(&e).Error; err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": e})
}
func (h *PolicyHandler) Override(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return apierr.BadRequest("invalid_id", "Invalid assignment")
	}
	var a models.Assignment
	if err = h.db.First(&a, "id = ?", id).Error; err != nil {
		return apierr.NotFound("assignment_not_found", "Unknown assignment")
	}
	if _, err = h.owner(c, a.CourseID); err != nil {
		return err
	}
	var r struct {
		StudentID uuid.UUID `json:"student_id"`
		Deadline  time.Time `json:"deadline"`
	}
	if err = c.BodyParser(&r); err != nil || r.Deadline.Before(a.Deadline) {
		return apierr.BadRequest("invalid_deadline", "Extension cannot precede the assignment deadline")
	}
	ok, err := member(h.db, a.CourseID, r.StudentID, "student")
	if err != nil {
		return err
	}
	if !ok {
		return apierr.Forbidden("not_enrolled", "Student is not enrolled")
	}
	o := models.DeadlineOverride{AssignmentID: id, StudentID: r.StudentID, Deadline: r.Deadline.UTC()}
	if err = h.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "assignment_id"}, {Name: "student_id"}}, DoUpdates: clause.AssignmentColumns([]string{"deadline"})}).Create(&o).Error; err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": o})
}
func (h *PolicyHandler) Export(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return apierr.BadRequest("invalid_id", "Invalid assignment")
	}
	var a models.Assignment
	if err = h.db.First(&a, "id = ?", id).Error; err != nil {
		return apierr.NotFound("assignment_not_found", "Unknown assignment")
	}
	if _, err = h.owner(c, a.CourseID); err != nil {
		return err
	}
	var subs []models.Submission
	if err = h.db.Where("assignment_id = ?", id).Order("student_id").Find(&subs).Error; err != nil {
		return err
	}
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=grades-%s.csv", id))
	w := csv.NewWriter(c.Response().BodyWriter())
	if err = w.Write([]string{"student_id", "score", "max_score", "submitted_at"}); err != nil {
		return err
	}
	for _, s := range subs {
		v := ""
		if s.Score != nil {
			v = strconv.Itoa(*s.Score)
		}
		if err = w.Write([]string{s.StudentID.String(), v, strconv.Itoa(a.MaxScore), s.SubmittedAt.UTC().Format(time.RFC3339)}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
