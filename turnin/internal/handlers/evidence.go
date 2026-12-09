package handlers

import (
	"encoding/json"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"turnin/internal/apierr"
	"turnin/internal/middleware"
	"turnin/internal/models"
)

func (h *SubmissionHandler) Evidence(c *fiber.Ctx) error {
	uid, err := middleware.ClaimsFrom(c).UserID()
	if err != nil {
		return apierr.Unauthorized("invalid_token", "Invalid subject")
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return apierr.BadRequest("invalid_id", "Invalid submission")
	}
	var sub models.Submission
	if err = h.db.Preload("Assignment").First(&sub, "id = ?", id).Error; err != nil || sub.Assignment == nil {
		return apierr.NotFound("submission_not_found", "Submission not found")
	}
	allowed, err := staff(h.db, sub.Assignment.CourseID, uid)
	if err != nil {
		return err
	}
	if !allowed {
		return apierr.NotFound("submission_not_found", "Submission not found")
	}
	var rows []models.SimilarityEvidence
	if err = h.db.Where("submission_id = ?", id).Order("score DESC").Limit(10).Find(&rows).Error; err != nil {
		return err
	}
	left, err := os.ReadFile(filepath.Join(h.uploadDir, filepath.Base(sub.FileURL)))
	if err != nil {
		return apierr.NotFound("file_missing", "Stored file missing")
	}
	if len(left) > 1<<20 {
		return apierr.BadRequest("unsupported_evidence", "Source too large for evidence viewer")
	}
	type result struct {
		OtherID     uuid.UUID
		Score       float64
		Left, Right string
		Matches     json.RawMessage
	}
	out := []result{}
	for _, r := range rows {
		var other models.Submission
		if err = h.db.Preload("Assignment").First(&other, "id = ?", r.OtherID).Error; err != nil || other.Assignment == nil || other.Assignment.CourseID != sub.Assignment.CourseID {
			continue
		}
		right, err := os.ReadFile(filepath.Join(h.uploadDir, filepath.Base(other.FileURL)))
		if err != nil || len(right) > 1<<20 {
			continue
		}
		out = append(out, result{r.OtherID, r.Score, string(left), string(right), json.RawMessage(r.Matches)})
	}
	return c.JSON(fiber.Map{"data": out})
}
