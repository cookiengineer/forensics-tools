
# Torrent Tools

The Torrent tools are useful when you receive an outdated `magnet:` link and the initially seeding
torrent tracker isn't online anymore. For this purpose, the `torrent-magnetify` tool allows to embed
all known default torrent trackers, so that chances increase of being able to download the (censored
or taken down) torrent.

The `torrent-dl` tool goes one step further and also downloads the torrent metadata and the files
listed inside it. It patches magnet links with the same default tracker list, fetches the `.torrent`
metadata from peers via BEP 9, writes the `.torrent` file to the current directory, and then
downloads the listed files.

`torrent-dl` is leech-only. It never advertises pieces, never unchokes peers, never serves piece
requests, and never seeds after completion. It also does not open an inbound listening socket; the
tracker port is reported only for compatibility. This is intentional and makes it usable for
forensic collection without turning the workstation into a torrent seeder.

## Dependencies

none (Pure Go implementation, works with `CGO_ENABLED=0`)

## Usage

```bash
# Output the fixed magnet link with more torrent trackers
torrent-magnetify "magnet:?xt=urn:btih:a55ac5f0580c53777cfa765d1f86e50dcac50fc0";

# Download a magnet link and its files into the current directory
torrent-dl "magnet:?xt=urn:btih:a55ac5f0580c53777cfa765d1f86e50dcac50fc0";

# Download the .torrent file from an HTTP(S) URL first, then its files
torrent-dl https://example.com/path/to/example.torrent;

# Use an existing .torrent file instead
torrent-dl ./example.torrent;
```

### Options

```text
--dir <path>             output directory (default: current directory)
--force                  replace mismatched existing files
--no-default-trackers    do not merge the embedded default tracker list
--no-web-seeds           disable HTTP web-seed downloads
--max-peers <n>          maximum concurrent peer connections (default: 50)
--timeout <duration>     network timeout (default: 30s)
--port <n>               port reported to trackers (default: 6881)
--verbose                print tracker and peer details
```

## Behavior

- Magnet links are patched with the embedded default trackers before announcing.
- HTTP(S) URLs are fetched as `.torrent` files first, saved to the output directory as
  `<torrent-name>.torrent`, and then used for the file download automatically.
- `.torrent` input files are used as-is and are not rewritten; the embedded default trackers are
  merged only at runtime.
- If a matching `.torrent` file already exists in the output directory, it is reused instead of
  fetching the metadata again.
- Existing files are verified piece by piece and the download resumes from the valid pieces.
- HTTP web seeds (`url-list` / magnet `ws`) are tried before peer downloads.
- Multi-file torrents, zero-length files, and BEP 47 padding files are supported.
- Path traversal, symlink entries, and files larger than expected are rejected by default;
  `--force` allows replacing mismatched existing files.

## Testing

```bash
cd tools/torrent;
go test ./...;
go test -race ./...;
```

The `testdata` folder contains the Blender Foundation **Tears of Steel** torrent as a real-world
parser fixture. The movie itself is not included.
