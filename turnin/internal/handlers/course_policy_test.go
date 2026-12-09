package handlers

import (
	"testing"
	"time"
)

func TestLatePenalty(t *testing.T) {
	d := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if got := penalty(90, 100, 10, d.Add(25*time.Hour), d); got != 70 {
		t.Fatal(got)
	}
	if got := penalty(10, 100, 50, d.Add(time.Hour), d); got != 0 {
		t.Fatal(got)
	}
	if got := penalty(90, 100, 10, d, d); got != 90 {
		t.Fatal(got)
	}
}
