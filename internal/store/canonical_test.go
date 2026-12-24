package store

import (
	"testing"
	"time"
)

func TestCanonicalTimePreservesWallClockAndSharesLocation(t *testing.T) {
	first, err := time.Parse(time.RFC3339, "2026-12-24T09:46:28+08:00")
	if err != nil {
		t.Fatal(err)
	}
	second, err := time.Parse(time.RFC3339, "2026-12-24T10:46:28+08:00")
	if err != nil {
		t.Fatal(err)
	}
	a := canonicalTime(first)
	b := canonicalTime(second)
	if a.Format(time.RFC3339) != "2026-12-24T09:46:28+08:00" {
		t.Fatalf("canonicalTime changed wall clock: %s", a.Format(time.RFC3339))
	}
	if !a.Equal(first) || !b.Equal(second) {
		t.Fatal("canonicalTime changed instant")
	}
	if a.Location() != b.Location() {
		t.Fatal("canonicalTime did not share offset location")
	}
}
