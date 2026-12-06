package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateUTF8PreservesCharacterBoundaries(t *testing.T) {
	input := "hello 世界!"
	truncated, clipped := TruncateUTF8(input, 8)
	if !clipped {
		t.Fatalf("expected clipped=true")
	}
	if !utf8.ValidString(truncated) {
		t.Fatalf("expected valid UTF-8, got %q", truncated)
	}
	if truncated != "hello " {
		t.Fatalf("expected %q, got %q", "hello ", truncated)
	}

	untouched, clipped := TruncateUTF8(input, 100)
	if clipped || untouched != input {
		t.Fatalf("expected untouched string, got clipped=%v text=%q", clipped, untouched)
	}
}

func TestNormalizeWorkspaceHandlesFileURIAndCleanPaths(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"file:///home/user/my%20repo/", "/home/user/my repo"},
		{"/home/user/repo/../other", "/home/user/other"},
		{"   ", ""},
	}
	for _, tc := range cases {
		if got := NormalizeWorkspace(tc.in); got != tc.want {
			t.Errorf("NormalizeWorkspace(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeTimestampConvertsToUTC(t *testing.T) {
	got := NormalizeTimestamp("2026-12-04T21:00:05.5+02:00")
	want := "2026-12-04T19:00:05.5Z"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestParseTimeFilterDateBoundaries(t *testing.T) {
	start, err := ParseTimeFilter("2026-12-06", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if start != "2026-12-06T00:00:00Z" {
		t.Fatalf("start = %q", start)
	}
	end, err := ParseTimeFilter("2026-12-06", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(end, "2026-12-06T23:59:59.999999999Z") {
		t.Fatalf("end = %q", end)
	}
	if _, err := ParseTimeFilter("not-a-date", false); err == nil {
		t.Fatalf("expected error for invalid date")
	}
}

func TestCompactSnippetTextCollapsesAndEllipsizes(t *testing.T) {
	got := CompactSnippetText("first\n\tsecond   third fourth", 16)
	if got != "first second..." {
		t.Fatalf("got %q", got)
	}
}

func TestNormalizeWorkspaceFilterResolvesDirectoriesAndPreservesNames(t *testing.T) {
	home := "/home/alice"
	work := "/home/alice/Development/project"
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"/home/alice/Development/aiharn/", "/home/alice/Development/aiharn"},
		{"~/Development/aiharn/", "/home/alice/Development/aiharn"},
		{"~", "/home/alice"},
		{".", "/home/alice/Development/project"},
		{"..", "/home/alice/Development"},
		{"./sub/dir/", "/home/alice/Development/project/sub/dir"},
		{"sub/dir", "/home/alice/Development/project/sub/dir"},
		{"file:///home/alice/my%20repo/", "/home/alice/my repo"},
		{"aiharn", "aiharn"},
	}
	for _, tc := range cases {
		got, err := NormalizeWorkspaceFilter(tc.in, home, work)
		if err != nil {
			t.Fatalf("NormalizeWorkspaceFilter(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("NormalizeWorkspaceFilter(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
