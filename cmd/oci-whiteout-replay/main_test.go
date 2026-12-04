package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestBundledReplay(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--path", "/app/cache/index.txt"}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}

	const want = `Final tree
/
  app/
    cache/
      index.txt
      nested/
        fresh.txt
    cache-backup/
      keep.txt

History for /app/cache/index.txt
  layer01-base.tar  added
  layer03-opaque.tar  hidden by /app/cache/.wh..wh..opq
  layer03-opaque.tar  added
  Final state: present (file from layer03-opaque.tar)
`
	if got := stdout.String(); got != want {
		t.Errorf("report mismatch\ngot:\n%swant:\n%s", got, want)
	}
}

func TestBundledReplayReportsAbsentPaths(t *testing.T) {
	tests := []struct {
		path  string
		cause string
	}{
		{"app/legacy.txt", "layer02-update.tar  hidden by /app/.wh.legacy.txt"},
		{"app/cache/nested/stale.txt", "layer03-opaque.tar  hidden by /app/cache/.wh..wh..opq"},
		{"app/cache/intermediate.txt", "layer03-opaque.tar  hidden by /app/cache/.wh..wh..opq"},
		{"app/missing.txt", "No changes recorded."},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run([]string{"--path", test.path}, &stdout, &stderr); code != 0 {
				t.Fatalf("exit %d, stderr %q", code, stderr.String())
			}
			if got := stdout.String(); !strings.Contains(got, test.cause) || !strings.HasSuffix(got, "  Final state: absent\n") {
				t.Errorf("unexpected history:\n%s", got)
			}
		})
	}
}

func TestUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"missing path", nil, 2},
		{"extra argument", []string{"--path", "/", "extra"}, 2},
		{"help", []string{"--help"}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code ||
				stdout.Len() != 0 || !strings.Contains(stderr.String(), "Usage:") {
				t.Errorf("exit status or usage mismatch, got exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
			}
		})
	}
}
