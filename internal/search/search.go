package search

import "strings"

// Filter returns the keys that contain every pattern as a case-insensitive
// substring (AND logic). Empty patterns match everything.
func Filter(keys []string, patterns []string) []string {
	lowered := make([]string, 0, len(patterns))
	for _, p := range patterns {
		if p != "" {
			lowered = append(lowered, strings.ToLower(p))
		}
	}

	var result []string
	for _, key := range keys {
		if Match(key, lowered) {
			result = append(result, key)
		}
	}
	return result
}

// Match reports whether key contains every (already lowercased) pattern.
func Match(key string, lowered []string) bool {
	name := strings.ToLower(key)
	for _, p := range lowered {
		if !strings.Contains(name, p) {
			return false
		}
	}
	return true
}

// Scope selects which part of a parameter the patterns are matched against.
type Scope int

const (
	Keys Scope = iota
	Values
	Both
)

// ParseScope converts "keys", "values" or "both" to a Scope.
func ParseScope(s string) (Scope, bool) {
	switch s {
	case "keys":
		return Keys, true
	case "values":
		return Values, true
	case "both":
		return Both, true
	}
	return Keys, false
}

func (s Scope) String() string {
	switch s {
	case Values:
		return "values"
	case Both:
		return "both"
	}
	return "keys"
}

// Next returns the scope after s, cycling keys → values → both.
func (s Scope) Next() Scope {
	return (s + 1) % 3
}

// Item is a parameter name with its value, as far as the value is known.
type Item struct {
	Name   string
	Value  string
	Secret bool // SecureString: Value is empty until loaded
}

// FilterItems returns the items matching every pattern as a case-insensitive
// substring (AND logic). In Both scope each pattern may match either the name
// or the value. Empty patterns match everything.
func FilterItems(items []Item, patterns []string, scope Scope) []Item {
	lowered := make([]string, 0, len(patterns))
	for _, p := range patterns {
		if p != "" {
			lowered = append(lowered, strings.ToLower(p))
		}
	}

	var result []Item
	for _, it := range items {
		if matchItem(it, lowered, scope) {
			result = append(result, it)
		}
	}
	return result
}

func matchItem(it Item, lowered []string, scope Scope) bool {
	if len(lowered) == 0 {
		return true
	}
	switch scope {
	case Values:
		return Match(it.Value, lowered)
	case Both:
		name, value := strings.ToLower(it.Name), strings.ToLower(it.Value)
		for _, p := range lowered {
			if !strings.Contains(name, p) && !strings.Contains(value, p) {
				return false
			}
		}
		return true
	}
	return Match(it.Name, lowered)
}

// ByPrefix returns the keys starting with prefix. A prefix of "/" matches all.
func ByPrefix(keys []string, prefix string) []string {
	if prefix == "" || prefix == "/" {
		return keys
	}
	var result []string
	for _, k := range keys {
		if strings.HasPrefix(k, prefix) {
			result = append(result, k)
		}
	}
	return result
}
