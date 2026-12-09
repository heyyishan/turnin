package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"turnin/internal/apierr"
	"turnin/internal/auth"
	"turnin/internal/config"
	"turnin/internal/database"
	"turnin/internal/models"
	"turnin/internal/routes"
	"turnin/internal/worker"
)

func TestProfessorGradingLifecycle(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	student := models.User{Name: "Student", Email: "student@example.test", PasswordHash: "unused", Role: models.RoleStudent}
	owner := models.User{Name: "Owner", Email: "owner@example.test", PasswordHash: "unused", Role: models.RoleProfessor}
	outsider := models.User{Name: "Outsider", Email: "outsider@example.test", PasswordHash: "unused", Role: models.RoleProfessor}
	for _, u := range []*models.User{&student, &owner, &outsider} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	course := models.Course{Title: "Test course", ProfessorID: owner.ID}
	if err := db.Create(&course).Error; err != nil {
		t.Fatal(err)
	}
	asg := models.Assignment{CourseID: course.ID, Title: "Test assignment", Deadline: time.Now().Add(time.Hour).UTC(), MaxScore: 100, LatePenaltyPerDay: -1}
	if err := db.Create(&asg).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Enrolment{CourseID: course.ID, UserID: student.ID, Membership: "student"}).Error; err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{UploadDir: dir, MaxUploadBytes: 10 << 20, AllowedOrigins: "http://localhost:3000"}
	authSvc := auth.NewService("test-secret-not-for-production", time.Hour)
	scanner := worker.NewScanner(db, 100*time.Millisecond, dir)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := scanner.Wait(ctx); err != nil {
			t.Error(err)
		}
	})
	app := fiber.New(fiber.Config{ErrorHandler: apierr.Handler})
	routes.Register(app, routes.Deps{Config: cfg, DB: db, Auth: authSvc, Scanner: scanner})

	token := func(u *models.User) string {
		t.Helper()
		tok, err := authSvc.Issue(u)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	request := func(method, path, tok, contentType string, body io.Reader, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Authorization", "Bearer "+tok)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.StatusCode, want, raw)
		}
		return raw
	}

	st, ot, xt := token(&student), token(&owner), token(&outsider)
	var payload bytes.Buffer
	mp := multipart.NewWriter(&payload)
	part, err := mp.CreateFormFile("file", "rbtree.cpp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "int main() { int x = 2; return x + 1; }\n"); err != nil {
		t.Fatal(err)
	}
	if err := mp.Close(); err != nil {
		t.Fatal(err)
	}

	var created struct {
		Data models.Submission `json:"data"`
	}
	raw := request(http.MethodPost, "/api/assignments/"+asg.ID.String()+"/submissions", st, mp.FormDataContentType(), &payload, http.StatusCreated)
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.ID == uuid.Nil {
		t.Fatal("submission ID missing")
	}

	path := "/api/submissions/" + created.Data.ID.String() + "/grade"
	grade := func(tok, body string, want int) {
		t.Helper()
		request(http.MethodPatch, path, tok, "application/json", bytes.NewBufferString(body), want)
	}
	grade(st, `{"score":100}`, http.StatusForbidden)
	grade(xt, `{"score":90}`, http.StatusForbidden)
	grade(ot, `{"score":105}`, http.StatusUnprocessableEntity)
	grade(ot, `{"score":92}`, http.StatusOK)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := scanner.Wait(ctx); err != nil {
		t.Fatal(err)
	}

	var result struct {
		Data []struct {
			ID         uuid.UUID          `json:"id"`
			Submission *models.Submission `json:"submission"`
		} `json:"data"`
	}
	raw = request(http.MethodGet, "/api/assignments", st, "", nil, http.StatusOK)
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	for _, a := range result.Data {
		if a.ID == asg.ID {
			s := a.Submission
			if s == nil || s.Status != models.StatusGraded || s.Score == nil || *s.Score != 92 {
				t.Fatalf("student view mismatch: %+v", s)
			}
			return
		}
	}
	t.Fatal("assignment not found in student view")
}
