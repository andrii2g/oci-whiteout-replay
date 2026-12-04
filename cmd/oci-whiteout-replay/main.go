package main

import (
	"bytes"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/andrii2g/oci-whiteout-replay/internal/replay"
)

//go:embed layers/*.tar
var bundledLayers embed.FS

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("oci-whiteout-replay", flag.ContinueOnError)
	flags.SetOutput(stderr)
	selectedPath := flags.String("path", "", "image path whose history to print")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: oci-whiteout-replay --path IMAGE_PATH")
		fmt.Fprintln(stderr, "Replay three bundled OCI layers from base to top.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *selectedPath == "" || flags.NArg() != 0 {
		flags.Usage()
		return 2
	}

	layerNames := []string{"layer01-base.tar", "layer02-update.tar", "layer03-opaque.tar"}
	layers := make([]replay.Layer, 0, len(layerNames))
	for _, name := range layerNames {
		data, err := bundledLayers.ReadFile("layers/" + name)
		if err != nil {
			fmt.Fprintf(stderr, "read bundled layer %s: %v\n", name, err)
			return 1
		}
		layers = append(layers, replay.Layer{Name: name, Reader: bytes.NewReader(data)})
	}

	result, err := replay.Replay(layers, *selectedPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if _, err := io.WriteString(stdout, formatReport(result)); err != nil {
		fmt.Fprintf(stderr, "write report: %v\n", err)
		return 1
	}
	return 0
}

func formatReport(result replay.Result) string {
	var report strings.Builder
	fmt.Fprintln(&report, "Final tree")
	fmt.Fprintln(&report, "/")

	children := make(map[string][]replay.Entry)
	finalState := "absent"
	if result.SelectedPath == "." {
		finalState = "present (root directory)"
	}
	for _, entry := range result.Entries {
		parent := path.Dir(entry.Path)
		children[parent] = append(children[parent], entry)
		if entry.Path == result.SelectedPath {
			finalState = fmt.Sprintf("present (%s from %s)", entry.Kind, entry.Layer)
		}
	}
	writeChildren(&report, children, ".", "  ")

	name := "/" + result.SelectedPath
	if result.SelectedPath == "." {
		name = "/"
	}
	fmt.Fprintf(&report, "\nHistory for %s\n", name)
	if len(result.History) == 0 {
		fmt.Fprintln(&report, "  No changes recorded.")
	}
	for _, event := range result.History {
		fmt.Fprintf(&report, "  %s  %s", event.Layer, event.Action)
		switch event.Action {
		case "hidden":
			fmt.Fprintf(&report, " by /%s", event.Cause)
		case "removed":
			fmt.Fprintf(&report, " by replacement of /%s", event.Cause)
		}
		fmt.Fprintln(&report)
	}
	fmt.Fprintf(&report, "  Final state: %s\n", finalState)
	return report.String()
}

func writeChildren(report *strings.Builder, children map[string][]replay.Entry, parent, indent string) {
	for _, entry := range children[parent] {
		name := path.Base(entry.Path)
		if entry.Kind == "directory" {
			fmt.Fprintf(report, "%s%s/\n", indent, name)
			writeChildren(report, children, entry.Path, indent+"  ")
		} else {
			fmt.Fprintf(report, "%s%s\n", indent, name)
		}
	}
}
