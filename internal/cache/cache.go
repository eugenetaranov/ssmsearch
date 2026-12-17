package cache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// SecureString is the SSM type whose values are never written to disk.
const SecureString = "SecureString"

const fileVersion = 2

// Entry is a cached SSM parameter. Value is always empty for SecureString.
type Entry struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value,omitempty"`
}

type file struct {
	Version int     `json:"version"`
	Params  []Entry `json:"params"`
}

// Cache handles local caching of SSM parameters.
type Cache struct {
	dir string
}

// New creates a new Cache, creating ~/.ssmsearch/ if needed.
func New() (*Cache, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	dir := filepath.Join(home, ".ssmsearch")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create cache directory: %w", err)
	}

	return &Cache{dir: dir}, nil
}

// Path returns the path to the cache file for the given account and region.
func (c *Cache) Path(accountID, region string) string {
	return filepath.Join(c.dir, accountID+"-"+region+".json")
}

// legacyPath is the names-only cache written by older versions.
func (c *Cache) legacyPath(accountID string) string {
	return filepath.Join(c.dir, accountID+".cache")
}

// Load reads parameters from the cache file.
func (c *Cache) Load(accountID, region string) ([]Entry, error) {
	data, err := os.ReadFile(c.Path(accountID, region))
	if err != nil {
		return nil, fmt.Errorf("failed to open cache file: %w", err)
	}

	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("failed to read cache file: %w", err)
	}
	if f.Version != fileVersion {
		return nil, fmt.Errorf("unsupported cache file version %d", f.Version)
	}
	return f.Params, nil
}

// Save writes parameters to the cache file, dropping SecureString values.
func (c *Cache) Save(accountID, region string, entries []Entry) error {
	f := file{Version: fileVersion, Params: make([]Entry, len(entries))}
	for i, e := range entries {
		if e.Type == SecureString {
			e.Value = ""
		}
		f.Params[i] = e
	}

	data, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("failed to encode cache file: %w", err)
	}

	// Write to a temp file first so a failed write never leaves a truncated cache.
	path := c.Path(accountID, region)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("failed to write cache file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("failed to write cache file: %w", err)
	}

	_ = os.Remove(c.legacyPath(accountID))
	return nil
}

// Remove deletes the cache file for the given account and region.
func (c *Cache) Remove(accountID, region string) error {
	for _, path := range []string{c.Path(accountID, region), c.legacyPath(accountID)} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to remove cache file: %w", err)
		}
	}
	return nil
}

// Exists checks if a usable cache file exists for the given account and region.
func (c *Cache) Exists(accountID, region string) bool {
	_, err := c.Load(accountID, region)
	return err == nil
}

// Names returns the parameter names of entries.
func Names(entries []Entry) []string {
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names
}
