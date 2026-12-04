# OCI Whiteout Replay

This Go CLI replays three bundled, uncompressed OCI tar layers from base to
top. It prints the final filesystem tree and explains what each layer did to a
selected path.

## Run on Linux with Docker

With Docker installed on Linux, run these commands from the repository root.
The image build runs the Go tests and compiles the CLI.

```sh
docker build --tag oci-whiteout-replay .
docker run --rm oci-whiteout-replay --path /app/cache/index.txt
```

```text
Final tree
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
```

Query `/app/legacy.txt` for a single-path whiteout or
`/app/cache/nested/stale.txt` for an inherited descendant hidden by the
opaque marker. Both paths finish absent. Paths are case-sensitive, with or
without a leading slash.

## How replay works

Each layer is parsed and validated before applying its changes. A
`.wh.<name>` marker hides the named inherited path and any descendants.
`.wh..wh..opq` hides all inherited descendants of its directory. The
replayer applies both kinds of markers before adding entries from the current
layer, so the opaque marker at the end of layer 3 leaves that layer's
`index.txt` and `fresh.txt` visible. The tests generate both marker-first
and marker-last archives and compare the final entries and histories with
the same expected results. [OCI Image Layer Specification](https://github.com/opencontainers/image-spec/blob/main/layer.md#whiteouts)

The MVP models directory structure and regular file contents in memory.
The three fixtures are embedded in the executable. To regenerate them with
Go, run `go run generate.go` in `cmd/oci-whiteout-replay/layers`.
