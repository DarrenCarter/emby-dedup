# emby-dedup

Finds and removes duplicate recordings from an Emby media server. Supports both **Movie** and **TV Episode** libraries.

## How it works

- **Movies**: Groups duplicates by TMDB provider ID
- **TV Episodes**: Groups duplicates using a three-tier priority:
  1. **TVDB provider ID** (most reliable)
  2. **SeriesId + season number + episode number** (fallback)
  3. **Series name + episode name** (for specials without numbering)

In each duplicate group, the copy with the **longest runtime** (most complete recording) is kept. The rest are deleted via the Emby API, which also removes the files from disk.

## Project structure

```
emby-dedup/
├── main.go          # All application logic (fetch, detect, delete)
├── main_test.go     # Unit tests for dedup logic
├── go.mod           # Go module definition
└── README.md
```

## Usage

```bash
go build -o emby-dedup .
```

### Dry run (default) - list duplicates without deleting

```bash
# Movies
./emby-dedup -apikey YOUR_API_KEY

# TV Episodes
./emby-dedup -apikey YOUR_API_KEY -type tv

# Filter to a specific series
./emby-dedup -apikey YOUR_API_KEY -type tv -series "Alan Carr"
```

### Delete duplicates

```bash
./emby-dedup -apikey YOUR_API_KEY -type tv -username emby -password PASS -dry-run=false
```

### All flags

| Flag | Default | Description |
|------|---------|-------------|
| `-server` | `http://10.0.0.151:8096` | Emby server URL |
| `-apikey` | *(required)* | Emby API key for reading the library |
| `-type` | `movie` | Library type: `movie` or `tv` |
| `-series` | | Filter TV episodes by series name (substring match) |
| `-min-runtime` | `0` | Minimum runtime in minutes to consider a valid copy |
| `-username` | | Emby username (required for deletion) |
| `-password` | | Emby password (required for deletion) |
| `-dry-run` | `true` | List duplicates without deleting |

## Example output

```
[1] Alan Carr's Epic Gameshow - S02E10 - Play Your Cards Right
  KEEP:   EmbyID=63143      67.0min  /volume1/Recordings/TV/.../Play Your Cards Right (copy 4).ts
  DELETE: EmbyID=63127      67.0min  /volume1/Recordings/TV/.../Play Your Cards Right (copy 2).ts
  DELETE: EmbyID=63118      61.9min  /volume1/Recordings/TV/.../Play Your Cards Right.ts
  DELETE: EmbyID=63119      59.9min  /volume1/Recordings/TV/.../Play Your Cards Right (copy 1).ts
  DELETE: EmbyID=63128      59.9min  /volume1/Recordings/TV/.../Play Your Cards Right (copy 3).ts
```

## Running tests

```bash
go test -v ./...
```
