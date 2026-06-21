package cache

import "testing"

func TestTaskKeyAndItoa(t *testing.T) {
	var assignee *uint64
	if got := taskKey(1, "todo", assignee, 1, 20); got != "tasks:1:todo:nil:1:20" {
		t.Fatalf("unexpected key: %s", got)
	}
	id := uint64(7)
	if got := taskKey(1, "done", &id, 2, 50); got != "tasks:1:done:7:2:50" {
		t.Fatalf("unexpected key: %s", got)
	}
	if got := Itoa(42); got != "42" {
		t.Fatalf("unexpected itoa: %s", got)
	}
}
