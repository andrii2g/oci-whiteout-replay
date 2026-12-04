//go:build ignore

// Run from this directory with go run generate.go.
package main

import (
	"archive/tar"
	"bytes"
	"fmt"
	"log"
	"os"
)

type entry struct {
	name string
	body string
}

func main() {
	fixtures := []struct {
		name    string
		entries []entry
	}{
		{"layer01-base.tar", []entry{
			{"app/cache/index.txt", "base index\n"},
			{"app/cache/nested/stale.txt", "stale\n"},
			{"app/cache-backup/keep.txt", "keep\n"},
			{"app/legacy.txt", "legacy\n"},
		}},
		{"layer02-update.tar", []entry{
			{"app/.wh.legacy.txt", ""},
			{"app/cache/intermediate.txt", "intermediate\n"},
		}},
		{"layer03-opaque.tar", []entry{
			{"app/cache/index.txt", "current index\n"},
			{"app/cache/nested/fresh.txt", "fresh\n"},
			// Put the marker last to exercise order-independent replay.
			{"app/cache/.wh..wh..opq", ""},
		}},
	}
	for _, fixture := range fixtures {
		if err := writeFixture(fixture.name, fixture.entries); err != nil {
			log.Fatal(err)
		}
	}
}

func writeFixture(name string, entries []entry) error {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for _, entry := range entries {
		header := &tar.Header{
			Name:     entry.name,
			Mode:     0o644,
			Size:     int64(len(entry.body)),
			Typeflag: tar.TypeReg,
			Format:   tar.FormatUSTAR,
		}
		if err := writer.WriteHeader(header); err != nil {
			return fmt.Errorf("%s: write header for %s: %w", name, entry.name, err)
		}
		if _, err := writer.Write([]byte(entry.body)); err != nil {
			return fmt.Errorf("%s: write body for %s: %w", name, entry.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("%s: finish tar: %w", name, err)
	}
	return os.WriteFile(name, archive.Bytes(), 0o644)
}
