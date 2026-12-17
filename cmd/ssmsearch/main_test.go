package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ssmsearch/internal/search"
	"ssmsearch/internal/ssm"
)

// fakeClient serves a fixed set of parameters and counts list calls.
type fakeClient struct {
	params []ssm.Parameter
	lists  int
}

func (f *fakeClient) ListParameters(_ context.Context, opts ssm.ListOptions) ([]ssm.Parameter, error) {
	f.lists++
	var out []ssm.Parameter
	for _, p := range f.params {
		if !strings.HasPrefix(p.Name, opts.Path) {
			continue
		}
		if p.Type == "SecureString" && !opts.Decrypt {
			p.Value = "AQICAH-ciphertext"
		}
		out = append(out, p)
	}
	return out, nil
}

func (f *fakeClient) GetAccountID(context.Context) (string, error) { return "123456789012", nil }

func (f *fakeClient) Region() string { return "eu-west-1" }

func (f *fakeClient) GetParameters(_ context.Context, names []string, decrypt bool) ([]ssm.Parameter, error) {
	var out []ssm.Parameter
	for _, n := range names {
		for _, p := range f.params {
			if p.Name != n {
				continue
			}
			if p.Type == "SecureString" && !decrypt {
				p.Value = "AQICAH-ciphertext"
			}
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeClient) PutParameter(context.Context, string, string, string, bool) error { return nil }

func TestSearchValues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	client := &fakeClient{params: []ssm.Parameter{
		{Name: "/app/db/url", Value: "postgres://db:5432", Type: "String"},
		{Name: "/app/db/pass", Value: "hunter2-secret", Type: "SecureString"},
		{Name: "/other/url", Value: "postgres://other", Type: "String"},
	}}

	names := func(params []ssm.Parameter) []string {
		var out []string
		for _, p := range params {
			out = append(out, p.Name)
		}
		return out
	}

	got, err := searchValues(ctx, client, []string{"postgres"}, "/app/", search.Values, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/app/db/url"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("string value search: got %v, want %v", names(got), want)
	}

	got, err = searchValues(ctx, client, []string{"hunter2"}, "/", search.Values, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "/app/db/pass" || got[0].Value != "hunter2-secret" {
		t.Errorf("secret value search: got %+v", got)
	}

	// Without decryption secrets are not searchable, by plaintext or ciphertext.
	for _, term := range []string{"hunter2", "AQICAH"} {
		got, err = searchValues(ctx, client, []string{term}, "/", search.Values, false, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Errorf("-d=false matched %q: %+v", term, got)
		}
	}

	got, err = searchValues(ctx, client, []string{"pass", "hunter2"}, "/", search.Both, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/app/db/pass"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("both search: got %v, want %v", names(got), want)
	}

	if client.lists != 1 {
		t.Errorf("parameters listed %d times, want 1 (cache not used)", client.lists)
	}

	// The cache holds String values but never secrets, and is private.
	path := filepath.Join(home, ".ssmsearch", "123456789012-eu-west-1.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "postgres://db:5432") {
		t.Error("String value missing from cache")
	}
	if strings.Contains(string(data), "hunter2") || strings.Contains(string(data), "AQICAH") {
		t.Errorf("SecureString value written to cache: %s", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
		t.Errorf("cache mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestReorderArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "flags already first",
			args: []string{"ssmsearch", "-s", "-p", "/payzoff", "dev", "payzoff"},
			want: []string{"ssmsearch", "-s", "-p", "/payzoff", "dev", "payzoff"},
		},
		{
			name: "flags after positional",
			args: []string{"ssmsearch", "-s", "dev", "payzoff", "-p", "/payzoff"},
			want: []string{"ssmsearch", "-s", "-p", "/payzoff", "dev", "payzoff"},
		},
		{
			name: "mixed flags and positional",
			args: []string{"ssmsearch", "-s", "dev", "-r", "payzoff", "-p", "/payzoff"},
			want: []string{"ssmsearch", "-s", "-r", "-p", "/payzoff", "dev", "payzoff"},
		},
		{
			name: "region flag with value",
			args: []string{"ssmsearch", "-s", "term", "-region", "us-west-2"},
			want: []string{"ssmsearch", "-s", "-region", "us-west-2", "term"},
		},
		{
			name: "profile flag with value",
			args: []string{"ssmsearch", "-s", "term", "-profile", "prod"},
			want: []string{"ssmsearch", "-s", "-profile", "prod", "term"},
		},
		{
			name: "boolean flags only",
			args: []string{"ssmsearch", "-l", "-r"},
			want: []string{"ssmsearch", "-l", "-r"},
		},
		{
			name: "no flags",
			args: []string{"ssmsearch", "term1", "term2"},
			want: []string{"ssmsearch", "term1", "term2"},
		},
		{
			name: "program name only",
			args: []string{"ssmsearch"},
			want: []string{"ssmsearch"},
		},
		{
			name: "value flag at end without value",
			args: []string{"ssmsearch", "-s", "term", "-p"},
			want: []string{"ssmsearch", "-s", "-p", "term"},
		},
		{
			name: "multiple value-taking flags",
			args: []string{"ssmsearch", "-s", "term", "-p", "/app", "-region", "us-east-1", "-profile", "dev"},
			want: []string{"ssmsearch", "-s", "-p", "/app", "-region", "us-east-1", "-profile", "dev", "term"},
		},
		{
			name: "flag value starting with dash",
			args: []string{"ssmsearch", "-l", "-p", "-staging"},
			want: []string{"ssmsearch", "-l", "-p", "-staging"},
		},
		{
			name: "output format and search scope flags",
			args: []string{"ssmsearch", "term", "-o", "json", "-in", "values"},
			want: []string{"ssmsearch", "-o", "json", "-in", "values", "term"},
		},
		{
			name: "positional that looks like flag value",
			args: []string{"ssmsearch", "-s", "us-west-2", "-region", "eu-west-1"},
			want: []string{"ssmsearch", "-s", "-region", "eu-west-1", "us-west-2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := reorderArgs(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("reorderArgs() = %v, want %v", got, tt.want)
			}
		})
	}
}
