// Package replay applies uncompressed OCI layer tar archives to an in-memory tree.
package replay

import (
	"archive/tar"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

const (
	fileKind       = "file"
	directoryKind  = "directory"
	whiteoutPrefix = ".wh."
	opaqueMarker   = ".wh..wh..opq"
)

type Layer struct {
	Name   string
	Reader io.Reader
}

type Entry struct {
	Path  string
	Kind  string
	Layer string
	Data  []byte
}

type Event struct {
	Layer  string
	Action string
	Cause  string
}

type Result struct {
	SelectedPath string
	Entries      []Entry
	History      []Event
}

type stagedEntry struct {
	Entry
	implicit bool
}

type whiteout struct {
	path   string
	target string
	opaque bool
}

type layerDelta struct {
	entries   []stagedEntry
	whiteouts []whiteout
}

// Replay applies layers in base-to-top order and records changes to selectedPath.
func Replay(layers []Layer, selectedPath string) (Result, error) {
	query := strings.TrimPrefix(selectedPath, "/")
	if selectedPath == "/" {
		query = "."
	}
	name, err := cleanRelativePath(query)
	if err != nil {
		return Result{}, fmt.Errorf("selected path %q: %w", selectedPath, err)
	}

	result := Result{SelectedPath: name}
	tree := make(map[string]Entry)
	for index, layer := range layers {
		if layer.Reader == nil {
			return Result{}, fmt.Errorf("layer %d (%q): missing tar reader", index+1, layer.Name)
		}
		delta, err := readLayer(layer.Reader)
		if err != nil {
			return Result{}, fmt.Errorf("layer %d (%q): %w", index+1, layer.Name, err)
		}
		applyLayer(tree, delta, layer.Name, &result)
	}

	result.Entries = make([]Entry, 0, len(tree))
	for _, entry := range tree {
		result.Entries = append(result.Entries, entry)
	}
	sort.Slice(result.Entries, func(i, j int) bool {
		return result.Entries[i].Path < result.Entries[j].Path
	})
	return result, nil
}

func readLayer(source io.Reader) (layerDelta, error) {
	reader := tar.NewReader(source)
	seen := make(map[string]struct{})
	entries := make(map[string]stagedEntry)
	var delta layerDelta
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return layerDelta{}, fmt.Errorf("read tar header: %w", err)
		}
		name, err := cleanRelativePath(header.Name)
		if err != nil {
			return layerDelta{}, fmt.Errorf("tar entry %q: %w", header.Name, err)
		}
		if _, duplicate := seen[name]; duplicate {
			return layerDelta{}, fmt.Errorf("duplicate tar path %q", name)
		}
		seen[name] = struct{}{}

		if name == "." {
			if header.Typeflag != tar.TypeDir {
				return layerDelta{}, fmt.Errorf("root tar entry %q must be a directory", header.Name)
			}
			continue
		}
		base := path.Base(name)
		if strings.HasPrefix(base, whiteoutPrefix) {
			marker, err := readWhiteout(header, name, base)
			if err != nil {
				return layerDelta{}, err
			}
			delta.whiteouts = append(delta.whiteouts, marker)
			continue
		}
		entry := Entry{Path: name}
		switch header.Typeflag {
		case tar.TypeReg:
			entry.Kind = fileKind
			entry.Data, err = io.ReadAll(reader)
			if err != nil {
				return layerDelta{}, fmt.Errorf("read tar entry %q: %w", name, err)
			}
		case tar.TypeDir:
			entry.Kind = directoryKind
		default:
			return layerDelta{}, fmt.Errorf("unsupported tar entry type %q for %q", header.Typeflag, name)
		}
		entries[name] = stagedEntry{Entry: entry}
	}

	// Sorting the explicit paths makes validation errors reproducible.
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		_, ordinaryEntry := entries[name]
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if strings.HasPrefix(path.Base(parent), whiteoutPrefix) {
				return layerDelta{}, fmt.Errorf("tar path %q has reserved whiteout parent %q", name, parent)
			}
			entry, exists := entries[parent]
			if exists && entry.Kind != directoryKind {
				return layerDelta{}, fmt.Errorf("tar path %q has non-directory parent %q", name, parent)
			}
			if ordinaryEntry && !exists {
				entries[parent] = stagedEntry{Entry: Entry{Path: parent, Kind: directoryKind}, implicit: true}
			}
		}
	}
	for _, entry := range entries {
		delta.entries = append(delta.entries, entry)
	}
	sort.Slice(delta.entries, func(i, j int) bool {
		return delta.entries[i].Path < delta.entries[j].Path
	})
	sort.Slice(delta.whiteouts, func(i, j int) bool {
		return delta.whiteouts[i].path < delta.whiteouts[j].path
	})
	return delta, nil
}

func readWhiteout(header *tar.Header, name, base string) (whiteout, error) {
	if header.Typeflag != tar.TypeReg || header.Size != 0 {
		return whiteout{}, fmt.Errorf("whiteout %q must be an empty regular file", name)
	}
	parent := path.Dir(name)
	if base == opaqueMarker {
		return whiteout{path: name, target: parent, opaque: true}, nil
	}
	target := strings.TrimPrefix(base, whiteoutPrefix)
	if target == "" || target == "." || target == ".." {
		return whiteout{}, fmt.Errorf("whiteout %q has an invalid target", name)
	}
	return whiteout{path: name, target: path.Join(parent, target)}, nil
}

func cleanRelativePath(name string) (string, error) {
	if name == "" || path.IsAbs(name) || strings.ContainsAny(name, "\\\x00") {
		return "", fmt.Errorf("expected a relative POSIX path")
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("parent traversal is invalid")
		}
	}
	return path.Clean(name), nil
}

func applyLayer(tree map[string]Entry, delta layerDelta, layer string, result *Result) {
	// Whiteouts only see entries inherited from earlier layers.
	for _, marker := range delta.whiteouts {
		removeEntries(tree, marker.target, !marker.opaque, Event{
			Layer: layer, Action: "hidden", Cause: marker.path,
		}, result)
	}

	for _, staged := range delta.entries {
		entry := staged.Entry
		existing, exists := tree[entry.Path]
		if staged.implicit && exists && existing.Kind == directoryKind {
			continue
		}

		action := "added"
		if exists {
			action = "replaced"
			if existing.Kind == directoryKind && entry.Kind == fileKind {
				removeEntries(tree, entry.Path, false, Event{
					Layer: layer, Action: "removed", Cause: entry.Path,
				}, result)
			}
		}
		entry.Layer = layer
		tree[entry.Path] = entry
		result.record(entry.Path, Event{Layer: layer, Action: action})
	}
}

func removeEntries(tree map[string]Entry, root string, includeRoot bool, event Event, result *Result) {
	for name := range tree {
		isDescendant := root == "." || strings.HasPrefix(name, root+"/")
		if isDescendant || (includeRoot && name == root) {
			delete(tree, name)
			result.record(name, event)
		}
	}
}

func (result *Result) record(name string, event Event) {
	if name == result.SelectedPath {
		result.History = append(result.History, event)
	}
}
