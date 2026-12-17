package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestIsNewer(t *testing.T) {
	tests := []struct {
		current, latest string
		want            bool
	}{
		{"1.2.3", "v1.2.4", true},
		{"1.2.3", "v1.3.0", true},
		{"1.9.9", "v2.0.0", true},
		{"1.2.3", "v1.2.3", false},
		{"1.10.0", "v1.9.0", false},
		{"v1.2.3", "v1.2.3", false},
		{"1.2.4-next", "v1.2.4", false},
		{"dev", "v0.0.1", true},
		{"1.2.3", "garbage", false},
	}
	for _, tt := range tests {
		if got := IsNewer(tt.current, tt.latest); got != tt.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tt.current, tt.latest, got, tt.want)
		}
	}
}

func TestVerify(t *testing.T) {
	data := []byte("payload")
	sum := sha256.Sum256(data)
	sums := []byte("deadbeef  other.tar.gz\n" + hex.EncodeToString(sum[:]) + "  a.tar.gz\n")

	if err := verify(data, sums, "a.tar.gz"); err != nil {
		t.Errorf("valid checksum rejected: %v", err)
	}
	if err := verify([]byte("tampered"), sums, "a.tar.gz"); err == nil {
		t.Error("tampered data accepted")
	}
	if err := verify(data, sums, "missing.tar.gz"); err == nil {
		t.Error("missing checksum entry accepted")
	}
}

func TestExtractAndReplace(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{"README.md": "docs", binaryName: "new binary"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()

	bin, err := extract(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if string(bin) != "new binary" {
		t.Fatalf("extracted %q", bin)
	}

	path := filepath.Join(t.TempDir(), binaryName)
	if err := os.WriteFile(path, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := replace(path, bin); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new binary" {
		t.Errorf("binary not replaced: %q", got)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
}
