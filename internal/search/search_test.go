package search

import (
	"reflect"
	"testing"
)

func TestFilter(t *testing.T) {
	keys := []string{"/app/prod/DB/host", "/app/prod/db/user", "/app/staging/db/host"}

	tests := []struct {
		name     string
		patterns []string
		want     []string
	}{
		{"no patterns", nil, keys},
		{"empty pattern", []string{""}, keys},
		{"single", []string{"staging"}, []string{"/app/staging/db/host"}},
		{"case insensitive AND", []string{"PROD", "host"}, []string{"/app/prod/DB/host"}},
		{"no match", []string{"qa"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Filter(keys, tt.patterns); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Filter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestByPrefix(t *testing.T) {
	keys := []string{"/a/x", "/b/y"}
	if got := ByPrefix(keys, "/"); !reflect.DeepEqual(got, keys) {
		t.Errorf("ByPrefix(/) = %v", got)
	}
	if got := ByPrefix(keys, "/b/"); !reflect.DeepEqual(got, []string{"/b/y"}) {
		t.Errorf("ByPrefix(/b/) = %v", got)
	}
}

func TestFilterItems(t *testing.T) {
	items := []Item{
		{Name: "/app/prod/db/host", Value: "db.internal"},
		{Name: "/app/prod/db/url", Value: "postgres://Prod-db:5432"},
		{Name: "/app/dev/db/url", Value: "postgres://dev-db:5432"},
		{Name: "/app/prod/token", Secret: true},
	}
	tests := []struct {
		name     string
		patterns []string
		scope    Scope
		want     []string
	}{
		{"keys", []string{"prod", "db"}, Keys, []string{"/app/prod/db/host", "/app/prod/db/url"}},
		{"keys ignore values", []string{"postgres"}, Keys, nil},
		{"values", []string{"POSTGRES"}, Values, []string{"/app/prod/db/url", "/app/dev/db/url"}},
		{"values ignore names", []string{"host"}, Values, nil},
		{"values all terms", []string{"postgres", "prod"}, Values, []string{"/app/prod/db/url"}},
		{"both mixes name and value", []string{"dev", "5432"}, Both, []string{"/app/dev/db/url"}},
		{"both name only", []string{"token"}, Both, []string{"/app/prod/token"}},
		{"empty matches all", nil, Values, []string{"/app/prod/db/host", "/app/prod/db/url", "/app/dev/db/url", "/app/prod/token"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, it := range FilterItems(items, tt.patterns, tt.scope) {
				got = append(got, it.Name)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestScope(t *testing.T) {
	for _, s := range []Scope{Keys, Values, Both} {
		if got, ok := ParseScope(s.String()); !ok || got != s {
			t.Errorf("ParseScope(%q) = %v, %v", s.String(), got, ok)
		}
	}
	if _, ok := ParseScope("nope"); ok {
		t.Error("ParseScope accepted an unknown scope")
	}
	if Keys.Next() != Values || Values.Next() != Both || Both.Next() != Keys {
		t.Error("Next does not cycle keys, values, both")
	}
}
