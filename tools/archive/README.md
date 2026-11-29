# Archive Tools

Pure-Go archive packing and unpacking tools. The binaries are built with
`CGO_ENABLED=0` and do not require external programs such as `tar`, `unzip`,
`7z`, `unrar`, `xz`, or `zstd` for normal extraction and pure-Go writing.

7z and RAR writing are the exception: the binaries are still CGO-free and fully
usable without external tools, but those two output formats use an optional
external `7z`/`7zz` or `rar`/`rar5` fallback when available.

## archive-pack

```bash
archive-pack [-f|--force] [--no-external] <file-or-directory> [output]
```

Creates an archive from a directory or compresses a single regular file.

Directory archives always contain a single top-level folder named after the
source directory. Symbolic links are stored as symbolic links and are never
followed. Without an output argument, directories are written to the current
working directory as `<foldername>.tar.gz`.

Regular files use a raw compression codec. Currently `.Z` is supported for
single-file writing. Without an output argument, files are written to the
current working directory as `<filename>.Z`.

The output format is selected from the output file extension:

```bash
# creates ./evidence.tar.gz
archive-pack /cases/evidence

# creates ./evidence.zip
archive-pack /cases/evidence ./evidence.zip

# creates ./evidence.tar.zst
archive-pack /cases/evidence ./evidence.tar.zst

# creates ./evidence.tar.Z
archive-pack /cases/evidence ./evidence.tar.Z

# creates ./notes.txt.Z
archive-pack /cases/notes.txt

# creates ./evidence.7z using the external 7z binary
archive-pack /cases/evidence ./evidence.7z
```

## archive-unpack

```bash
archive-unpack [-f|--force] <archive> [output]
```

Detects the archive format and extracts it. Container archives are unpacked
into `./<archive-stem>/` in the current working directory. A single top-level
folder inside the archive is normalized so that `evidence.tar.gz` always
produces `./evidence/` rather than `./evidence/evidence/`.

Raw single-file compression formats are decompressed next to the input file.
For example, `/cases/foo.txt.gz` becomes `/cases/foo.txt`.

Symbolic links are recreated as symbolic links. Path traversal entries and
attempts to write through symbolic links are rejected.

## Supported formats

| Format | Unpack | Pack | Package |
|---|---:|:---:|---|
| `.tar` | yes | yes | stdlib `archive/tar` |
| `.tar.gz`, `.tgz` | yes | yes | stdlib `compress/gzip` |
| `.tar.bz2`, `.tbz2`, `.tbz` | yes | yes | stdlib `compress/bzip2` + `dsnet/compress` |
| `.zip` | yes | yes | stdlib `archive/zip` |
| `.gz` | yes | — | stdlib `compress/gzip` |
| `.bz2` | yes | — | stdlib `compress/bzip2` |
| `.tar.xz`, `.txz`, `.xz` | yes | yes | `ulikunitz/xz` |
| `.tar.zst`, `.tzst`, `.zst` | yes | yes | `klauspost/compress/zstd` |
| `.tar.Z` | yes | yes | local Unix compress codec |
| `.crx` | yes | — | local `crx` module |
| `.deb` | yes, ar members only | — | local `arx` package |
| `.7z` | yes | yes, external `7z`/`7zz` | `bodgit/sevenzip` + external fallback |
| `.rar` | yes | yes, external `rar`/`rar5` | `nwaples/rardecode/v2` + external fallback |
| `.Z` | yes | yes, single files | local Unix compress codec |

Pure-Go writers handle tar, zip, and the tar compression variants. Since there
are no practical pure-Go writers for 7z and RAR, `archive-pack` delegates writing
those formats to the external `7z`/`7zz` or `rar`/`rar5` binary when installed.
Use `--no-external` to forbid that fallback and keep packing strictly pure Go.

`.deb` extraction matches `ar xv`; the contained `control.tar.*` and
`data.tar.*` members can be unpacked separately with `archive-unpack`.

Password-protected ZIP, 7z, and RAR archives are not supported yet. Multi-volume
RAR/7z archives are also not handled by the current sequential extractors.

## Building

```bash
cd tools/archive

CGO_ENABLED=0 go build -o archive-pack ./cmds/archive-pack
CGO_ENABLED=0 go build -o archive-unpack ./cmds/archive-unpack
```

## Testing

```bash
cd tools/archive
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
```
