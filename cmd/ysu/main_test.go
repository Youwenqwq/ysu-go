package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Youwenqwq/ysu-go/jwxt"
)

func TestStripRawFields(t *testing.T) {
	grades := []jwxt.Grade{
		{
			CourseName: "编译原理",
			Score:      "95",
			Raw:        map[string]any{"ZCJ": 95},
		},
	}
	stripped := stripRawFields(grades).([]any)
	item := stripped[0].(map[string]any)
	if _, exists := item["raw"]; exists {
		t.Fatalf("expected raw field to be stripped")
	}
	if item["course_name"] != "编译原理" {
		t.Fatalf("expected course_name preserved, got %v", item["course_name"])
	}
}

func TestFormatHuman(t *testing.T) {
	var buf bytes.Buffer
	formatHuman(&buf, []jwxt.Grade{
		{
			Term:         "2025-2026-1",
			CourseName:   "编译原理",
			Credits:      3.5,
			Score:        "95",
			GradePoint:   4.3,
			CourseNature: "必修",
			IsPass:       true,
		},
	})
	out := buf.String()
	if !strings.Contains(out, "编译原理") || !strings.Contains(out, "3.5") || strings.Contains(out, "{") {
		t.Fatalf("unexpected human output:\n%s", out)
	}
}

func TestVersionString(t *testing.T) {
	origVersion, origCommit, origDate := version, commit, date
	t.Cleanup(func() {
		version, commit, date = origVersion, origCommit, origDate
	})

	version, commit, date = "dev", "", ""
	if got := versionString(); got != "dev" {
		t.Fatalf("expected dev, got %q", got)
	}

	version, commit, date = "0.1.0", "", ""
	if got := versionString(); got != "v0.1.0" {
		t.Fatalf("expected v0.1.0, got %q", got)
	}

	version, commit, date = "v0.2.0", "abc1234", "2026-12-09T12:00:00Z"
	if got := versionString(); got != "v0.2.0 (abc1234, 2026-12-09T12:00:00Z)" {
		t.Fatalf("unexpected version with metadata: %q", got)
	}
}
