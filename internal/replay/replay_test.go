package replay

import (
	"archive/tar"
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestOpaqueWhiteoutOrder(t *testing.T) {
	const marker = "app/cache/.wh..wh..opq"
	const selected = "app/cache/index.txt"

	wantEntries := map[string]Entry{
		"app":                        {Path: "app", Kind: "directory", Layer: "base"},
		"app/cache":                  {Path: "app/cache", Kind: "directory", Layer: "base"},
		"app/cache-backup":           {Path: "app/cache-backup", Kind: "directory", Layer: "base"},
		"app/cache-backup/keep.txt":  {Path: "app/cache-backup/keep.txt", Kind: "file", Layer: "base", Data: []byte("keep")},
		selected:                     {Path: selected, Kind: "file", Layer: "opaque", Data: []byte("fresh index")},
		"app/cache/nested":           {Path: "app/cache/nested", Kind: "directory", Layer: "opaque"},
		"app/cache/nested/fresh.txt": {Path: "app/cache/nested/fresh.txt", Kind: "file", Layer: "opaque", Data: []byte("new child")},
	}
	histories := map[string][]Event{
		selected: {
			{Layer: "base", Action: "added"},
			{Layer: "opaque", Action: "hidden", Cause: marker},
			{Layer: "opaque", Action: "added"},
		},
		"app/cache/nested/stale.txt": {
			{Layer: "base", Action: "added"},
			{Layer: "opaque", Action: "hidden", Cause: marker},
		},
		"app/cache/intermediate.txt": {
			{Layer: "update", Action: "added"},
			{Layer: "opaque", Action: "hidden", Cause: marker},
		},
		"app/legacy.txt": {
			{Layer: "base", Action: "added"},
			{Layer: "update", Action: "hidden", Cause: "app/.wh.legacy.txt"},
		},
	}

	newEntries := []tarEntry{
		{name: selected, data: "fresh index"},
		{name: "app/cache/nested/", kind: tar.TypeDir},
		{name: "app/cache/nested/fresh.txt", data: "new child"},
	}
	orders := []struct {
		name    string
		entries []tarEntry
	}{
		{name: "marker first", entries: append([]tarEntry{{name: marker}}, newEntries...)},
		{name: "marker last", entries: append(newEntries, tarEntry{name: marker})},
	}

	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			for _, query := range []string{selected, "app/cache/nested/stale.txt", "app/cache/intermediate.txt", "app/legacy.txt"} {
				t.Run(query, func(t *testing.T) {
					layers := []Layer{
						makeLayer(t, "base",
							tarEntry{name: "./", kind: tar.TypeDir},
							tarEntry{name: "app/", kind: tar.TypeDir},
							tarEntry{name: "app/cache/", kind: tar.TypeDir},
							tarEntry{name: "app/cache-backup/", kind: tar.TypeDir},
							tarEntry{name: "app/cache-backup/keep.txt", data: "keep"},
							tarEntry{name: "app/cache/nested/", kind: tar.TypeDir},
							tarEntry{name: "app/cache/nested/stale.txt", data: "stale"},
							tarEntry{name: selected, data: "old index"},
							tarEntry{name: "app/legacy.txt", data: "legacy"},
						),
						makeLayer(t, "update",
							tarEntry{name: "app/.wh.legacy.txt"},
							tarEntry{name: "app/cache/intermediate.txt", data: "intermediate"},
						),
						makeLayer(t, "opaque", order.entries...),
					}

					result, err := Replay(layers, "/"+query)
					if err != nil {
						t.Fatal(err)
					}
					if result.SelectedPath != query {
						t.Errorf("selected path = %q, want %q", result.SelectedPath, query)
					}
					assertEntries(t, result.Entries, wantEntries)
					assertHistory(t, result.History, histories[query])
				})
			}
		})
	}
}

func TestSinglePathWhiteoutCanRecreateDirectory(t *testing.T) {
	layers := []Layer{
		makeLayer(t, "base",
			tarEntry{name: "data/deep/old.txt", data: "old"},
			tarEntry{name: "database/keep.txt", data: "keep"},
		),
		makeLayer(t, "update",
			tarEntry{name: "data/fresh.txt", data: "fresh"},
			tarEntry{name: ".wh.data"},
		),
	}
	result, err := Replay(layers, "data/deep/old.txt")
	if err != nil {
		t.Fatal(err)
	}
	assertEntries(t, result.Entries, map[string]Entry{
		"data":              {Path: "data", Kind: "directory", Layer: "update"},
		"data/fresh.txt":    {Path: "data/fresh.txt", Kind: "file", Layer: "update", Data: []byte("fresh")},
		"database":          {Path: "database", Kind: "directory", Layer: "base"},
		"database/keep.txt": {Path: "database/keep.txt", Kind: "file", Layer: "base", Data: []byte("keep")},
	})
	assertHistory(t, result.History, []Event{
		{Layer: "base", Action: "added"},
		{Layer: "update", Action: "hidden", Cause: ".wh.data"},
	})
}

func TestRootOpaqueWhiteout(t *testing.T) {
	layers := []Layer{
		makeLayer(t, "base", tarEntry{name: "old/nested/file.txt", data: "old"}),
		makeLayer(t, "update", tarEntry{name: "./new.txt", data: "new"}, tarEntry{name: "./.wh..wh..opq"}),
	}
	result, err := Replay(layers, "old/nested/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	assertEntries(t, result.Entries, map[string]Entry{
		"new.txt": {Path: "new.txt", Kind: "file", Layer: "update", Data: []byte("new")},
	})
	assertHistory(t, result.History, []Event{
		{Layer: "base", Action: "added"},
		{Layer: "update", Action: "hidden", Cause: ".wh..wh..opq"},
	})
}

func TestDirectoryUpdatesAndReplacements(t *testing.T) {
	layers := []Layer{
		makeLayer(t, "base", tarEntry{name: "data/old.txt", data: "old"}),
		makeLayer(t, "directory update", tarEntry{name: "data/", kind: tar.TypeDir}),
		makeLayer(t, "file replacement", tarEntry{name: "data", data: "replacement"}),
		makeLayer(t, "directory replacement", tarEntry{name: "data/new.txt", data: "new"}, tarEntry{name: "data/", kind: tar.TypeDir}),
	}
	result, err := Replay(layers, "data/old.txt")
	if err != nil {
		t.Fatal(err)
	}
	assertEntries(t, result.Entries, map[string]Entry{
		"data":         {Path: "data", Kind: "directory", Layer: "directory replacement"},
		"data/new.txt": {Path: "data/new.txt", Kind: "file", Layer: "directory replacement", Data: []byte("new")},
	})
	assertHistory(t, result.History, []Event{
		{Layer: "base", Action: "added"},
		{Layer: "file replacement", Action: "removed", Cause: "data"},
	})
}

func TestInvalidLayerEntries(t *testing.T) {
	tests := []struct {
		name    string
		badPath string
		entries []tarEntry
	}{
		{name: "absolute path", badPath: "/absolute", entries: []tarEntry{{name: "/absolute"}}},
		{name: "parent traversal", badPath: "../outside", entries: []tarEntry{{name: "../outside"}}},
		{name: "backslash", badPath: `app\file.txt`, entries: []tarEntry{{name: `app\file.txt`}}},
		{name: "bare whiteout", badPath: ".wh.", entries: []tarEntry{{name: ".wh."}}},
		{name: "nonempty whiteout", badPath: ".wh.file.txt", entries: []tarEntry{{name: ".wh.file.txt", data: "data"}}},
		{name: "duplicate normalized name", badPath: "app/item", entries: []tarEntry{{name: "app/item"}, {name: "./app/item"}}},
		{name: "file with descendants", badPath: "parent", entries: []tarEntry{{name: "parent/child"}, {name: "parent"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const layerName = "invalid.tar"
			_, err := Replay([]Layer{makeLayer(t, layerName, tt.entries...)}, "query")
			if err == nil || !strings.Contains(err.Error(), layerName) {
				t.Fatalf("expected an error naming %q, got %v", layerName, err)
			}
			if !strings.Contains(err.Error(), tt.badPath) && !strings.Contains(err.Error(), strings.ReplaceAll(tt.badPath, `\`, `\\`)) {
				t.Errorf("expected error to identify %q, got %v", tt.badPath, err)
			}
		})
	}
}

type tarEntry struct {
	name string
	data string
	kind byte
}

func makeLayer(t *testing.T, name string, entries ...tarEntry) Layer {
	t.Helper()
	var data bytes.Buffer
	writer := tar.NewWriter(&data)
	for _, entry := range entries {
		kind := entry.kind
		mode := int64(0o644)
		if kind == 0 {
			kind = tar.TypeReg
		}
		if kind == tar.TypeDir {
			mode = 0o755
		}
		header := &tar.Header{Name: entry.name, Typeflag: kind, Mode: mode, Size: int64(len(entry.data))}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatalf("write %q header: %v", entry.name, err)
		}
		if _, err := writer.Write([]byte(entry.data)); err != nil {
			t.Fatalf("write %q contents: %v", entry.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("finish %q: %v", name, err)
	}
	return Layer{Name: name, Reader: bytes.NewReader(data.Bytes())}
}

func assertEntries(t *testing.T, entries []Entry, want map[string]Entry) {
	t.Helper()
	got := make(map[string]Entry)
	for _, entry := range entries {
		if _, exists := got[entry.Path]; exists {
			t.Errorf("duplicate result entry %q", entry.Path)
		}
		got[entry.Path] = entry
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entries = %#v, want %#v", got, want)
	}
}

func assertHistory(t *testing.T, got, want []Event) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("history = %#v, want %#v", got, want)
	}
}
