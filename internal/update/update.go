// Package update checks GitHub for newer releases and replaces the running
// binary with the latest one.
package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	repo       = "eugenetaranov/ssmsearch"
	binaryName = "ssmsearch"
	brewHint   = "brew upgrade eugenetaranov/tap/ssmsearch"

	maxDownload = 200 << 20
)

var httpClient = &http.Client{Timeout: 2 * time.Minute}

// Latest returns the tag of the latest published release, e.g. "v1.2.3".
func Latest(ctx context.Context) (string, error) {
	body, err := get(ctx, "https://api.github.com/repos/"+repo+"/releases/latest")
	if err != nil {
		return "", fmt.Errorf("failed to check latest release: %w", err)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return "", fmt.Errorf("failed to check latest release: %w", err)
	}
	if rel.TagName == "" {
		return "", errors.New("no releases found")
	}
	return rel.TagName, nil
}

// IsNewer reports whether release tag latest is newer than current. A current
// version that is not a release version (e.g. "dev") is always older.
func IsNewer(current, latest string) bool {
	l, ok := parseVersion(latest)
	if !ok {
		return false
	}
	c, ok := parseVersion(current)
	if !ok {
		return true
	}
	for i := range c {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// Apply downloads release tag for this platform, verifies its checksum and
// replaces the running executable. It returns the path that was updated.
func Apply(ctx context.Context, tag string, progress func(string)) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("cannot locate executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if strings.Contains(exe, "/Cellar/") || strings.Contains(exe, "/homebrew/") {
		return "", fmt.Errorf("%s is managed by Homebrew, run: %s", exe, brewHint)
	}

	archive := fmt.Sprintf("%s_%s_%s_%s.tar.gz", binaryName, strings.TrimPrefix(tag, "v"), runtime.GOOS, runtime.GOARCH)
	base := "https://github.com/" + repo + "/releases/download/" + tag + "/"

	progress("Downloading " + archive + "...")
	data, err := get(ctx, base+archive)
	if err != nil {
		return "", fmt.Errorf("failed to download %s: %w", archive, err)
	}

	progress("Verifying checksum...")
	sums, err := get(ctx, base+"checksums.txt")
	if err != nil {
		return "", fmt.Errorf("failed to download checksums: %w", err)
	}
	if err := verify(data, sums, archive); err != nil {
		return "", err
	}

	bin, err := extract(data)
	if err != nil {
		return "", err
	}

	progress("Installing...")
	if err := replace(exe, bin); err != nil {
		return "", err
	}
	return exe, nil
}

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", binaryName)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxDownload))
}

// verify checks data against the sha256 listed for name in a goreleaser
// checksums file ("<hex>  <name>" per line).
func verify(data, sums []byte, name string) error {
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])

	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && fields[1] == name {
			if !strings.EqualFold(fields[0], got) {
				return fmt.Errorf("checksum mismatch for %s", name)
			}
			return nil
		}
	}
	return fmt.Errorf("no checksum found for %s", name)
}

// extract returns the binary from a release tar.gz archive.
func extract(data []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to read archive: %w", err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s not found in archive", binaryName)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == binaryName {
			return io.ReadAll(io.LimitReader(tr, maxDownload))
		}
	}
}

// replace atomically swaps the file at path for bin.
func replace(path string, bin []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+binaryName+"-*")
	if err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("no permission to write to %s, re-run with sudo", filepath.Dir(path))
		}
		return fmt.Errorf("failed to write new binary: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	if _, err := tmp.Write(bin); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("failed to write new binary: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to write new binary: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0755); err != nil {
		return fmt.Errorf("failed to write new binary: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("failed to replace %s: %w", path, err)
	}
	return nil
}
