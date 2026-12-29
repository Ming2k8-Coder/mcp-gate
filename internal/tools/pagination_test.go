package tools

import "testing"

func TestPaginateLines(t *testing.T) {
	lines := []string{
		"123456789", // 10 bytes with '\n'
		"123456789", // 10
		"123456789", // 10
		"123456789", // 10
		"123456789", // 10
	}
	pages := PaginateLines(lines, 10, 22)
	if len(pages) != 3 {
		t.Fatalf("expected 3 pages, got %d: %+v", len(pages), pages)
	}
	if pages[0].StartLine != 10 || pages[0].EndLine != 11 || !pages[0].HasMore || pages[0].NextStart != 12 {
		t.Fatalf("unexpected page[0]: %+v", pages[0])
	}
	if pages[1].StartLine != 12 || pages[1].EndLine != 13 || !pages[1].HasMore || pages[1].NextStart != 14 {
		t.Fatalf("unexpected page[1]: %+v", pages[1])
	}
	if pages[2].StartLine != 14 || pages[2].EndLine != 14 || pages[2].HasMore || pages[2].NextStart != 0 {
		t.Fatalf("unexpected page[2]: %+v", pages[2])
	}
}
