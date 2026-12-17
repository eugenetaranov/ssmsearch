package output

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"

	"ssmsearch/internal/ssm"
)

var testParams = []ssm.Parameter{
	{Name: "/app/b", Value: "line1\nline2\n"},
	{Name: "/app/a", Value: `he said "<a&b>": yes # no`},
	{Name: "/app/c", Value: ""},
}

func wantMap() map[string]string {
	m := make(map[string]string)
	for _, p := range testParams {
		m[p.Name] = p.Value
	}
	return m
}

func TestWriteText(t *testing.T) {
	var buf bytes.Buffer
	params := []ssm.Parameter{{Name: "/a", Value: "1"}, {Name: "/b", Value: "2"}}
	if err := Write(&buf, params, Text, false); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "/a 1\n/b 2\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	buf.Reset()
	if err := Write(&buf, params, Text, true); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "/a\n/b\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWriteJSONRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, testParams, JSON, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte("<a&b>")) {
		t.Errorf("HTML characters were escaped: %s", buf.String())
	}
	var got map[string]string
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, wantMap()) {
		t.Errorf("got %v, want %v", got, wantMap())
	}
}

func TestWriteYAMLRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, testParams, YAML, false); err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := yaml.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, wantMap()) {
		t.Errorf("got %v, want %v", got, wantMap())
	}
}

func TestWriteNamesOnly(t *testing.T) {
	want := []string{"/app/b", "/app/a", "/app/c"}

	var buf bytes.Buffer
	if err := Write(&buf, testParams, JSON, true); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("json: got %v, want %v", got, want)
	}

	buf.Reset()
	got = nil
	if err := Write(&buf, testParams, YAML, true); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("yaml: got %v, want %v", got, want)
	}
}
