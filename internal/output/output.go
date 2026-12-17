// Package output renders parameters in the supported output formats.
package output

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"

	"ssmsearch/internal/ssm"
)

// Format is an output format.
type Format string

const (
	Text Format = "text"
	JSON Format = "json"
	YAML Format = "yaml"
)

// ParseFormat converts "text", "json" or "yaml" to a Format.
func ParseFormat(s string) (Format, bool) {
	switch Format(s) {
	case Text, JSON, YAML:
		return Format(s), true
	}
	return Text, false
}

// Write renders params to w. Structured formats produce a flat name → value
// map, or a list of names when namesOnly is set.
func Write(w io.Writer, params []ssm.Parameter, format Format, namesOnly bool) error {
	if format == Text {
		bw := bufio.NewWriter(w)
		for _, p := range params {
			if namesOnly {
				_, _ = fmt.Fprintln(bw, p.Name)
			} else {
				_, _ = fmt.Fprintf(bw, "%s %s\n", p.Name, p.Value)
			}
		}
		return bw.Flush()
	}

	var data any
	if namesOnly {
		names := make([]string, len(params))
		for i, p := range params {
			names[i] = p.Name
		}
		data = names
	} else {
		values := make(map[string]string, len(params))
		for _, p := range params {
			values[p.Name] = p.Value
		}
		data = values
	}

	if format == YAML {
		enc := yaml.NewEncoder(w)
		enc.SetIndent(2)
		if err := enc.Encode(data); err != nil {
			return err
		}
		return enc.Close()
	}

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(data)
}
