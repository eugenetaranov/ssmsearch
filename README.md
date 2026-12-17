# ssmsearch

Fast CLI for AWS SSM Parameter Store with fuzzy search and local caching.

## Installation

```bash
# Quick install
curl -fsSL https://raw.githubusercontent.com/eugenetaranov/ssmsearch/main/install.sh | bash

# Homebrew
brew install eugenetaranov/tap/ssmsearch

# From source
go install github.com/eugenetaranov/ssmsearch/cmd/ssmsearch@latest
```

## Usage

```bash
# Search parameters: prints "name value" for every match (all terms must match)
ssmsearch prod database host
ssmsearch prod database | grep -i password

# Search in values, or in names and values
ssmsearch -in values postgres://
ssmsearch -in both prod db

# Dump all parameters with values
ssmsearch -a
ssmsearch -a -p /app/ -o yaml
ssmsearch -a -o json | jq .

# Structured output also works for search results and -l
ssmsearch prod database -o json
ssmsearch -l -o json

# Interactive search (TUI): live filter, value preview, enter prints the value
ssmsearch -i
ssmsearch -i -in values       # start searching values; tab cycles keys/values/both
ssmsearch -i prod db          # start with a filter
ssmsearch -i -p /app/         # only keys under /app/
value=$(ssmsearch -i prod db) # UI draws on stderr, chosen value goes to stdout

# List all parameter names
ssmsearch -l

# List parameters under a path
ssmsearch -l -p /app/

# Search and list names only (no values)
ssmsearch -s prod -l

# Tree view
ssmsearch -t
ssmsearch -t -s prod

# Copy parameter to new path(s)
ssmsearch -cp /app/prod/db-host /app/staging/db-host

# Write/update parameter
ssmsearch -w /app/config/key "value"
echo "value" | ssmsearch -w /app/config/key

# Refresh cache
ssmsearch -r
ssmsearch -s -r term   # refresh and search

# Show version / update to the latest release
ssmsearch version      # version + whether a newer release exists (-v: version only)
ssmsearch version up   # self-update (same as -update)
ssmsearch -s version   # search for the literal term "version"
```

`-o json` and `-o yaml` produce a flat map of parameter name to value:

```json
{
  "/app/prod/db/host": "db.internal",
  "/app/prod/db/port": "5432"
}
```

## Flags

| Flag | Description |
|------|-------------|
| `-i` | Interactive search UI |
| `-in` | Search in `keys` (default), `values` or `both` |
| `-a` | Dump all parameters with values |
| `-o` | Output format: `text` (default), `json` or `yaml` |
| `-s` | Search mode - terms as positional args |
| `-l` | List parameter names only (no values) |
| `-t` | Display as tree |
| `-r` | Refresh cache |
| `-p` | Path prefix (default: `/`) |
| `-cp` | Copy parameter: `-cp src dest1 [dest2 ...]` |
| `-w` | Write parameter: `-w /path [value]` |
| `-y` | Skip confirmation prompts |
| `-d` | Decrypt SecureString values (default: true) |
| `-region` | AWS region |
| `-profile` | AWS profile |
| `-v` | Show version |
| `-update` | Update to the latest release (Homebrew installs: use `brew upgrade`) |

## Features

- **Interactive TUI** - Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea): type to filter, ↑/↓ to move, tab switches between searching keys, values or both, enter prints the value, ctrl+y copies it, ctrl+r refreshes the cache
- **Search** - Match parameters by case-insensitive substring in names, values or both (`-in`)
- **Dump** - Export everything, or a path, as text, JSON or YAML
- **Local caching** - Fast repeated searches without API calls
- **Tree view** - Hierarchical display of parameter paths
- **Copy/write** - Manage parameters with confirmation prompts
- **Multi-term AND** - All search terms must match
- **No secrets on disk** - Names and `String`/`StringList` values are cached in `~/.ssmsearch/<account_id>-<region>.json` (mode 0600); `SecureString` values are never cached and are fetched from AWS on every run
- **Fresh output** - `-a`, key search and the TUI preview always read values live; only value search (`-in values|both`) matches against cached `String` values, so run `-r` if they may have changed

## License

MIT
