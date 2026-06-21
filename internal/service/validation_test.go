package service

import "testing"

func TestTaskValidationHelpers(t *testing.T) {
	if !validTaskStatus("todo") || !validTaskStatus("done") || validTaskStatus("later") {
		t.Fatalf("status validation failed")
	}
	if !validTaskPriority("medium") || validTaskPriority("urgent") {
		t.Fatalf("priority validation failed")
	}
}
