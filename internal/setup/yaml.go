package setup

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

var errYAML = errors.New("invalid or unsupported DSH settings; original preserved")

func decodeYAML(raw []byte, out any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(out); err != nil {
		// A comments-only settings file is an empty document, not corruption.
		if err == io.EOF {
			return yaml.Unmarshal(append(bytes.Clone(raw), '\n', '{', '}'), out)
		}
		return errYAML
	}
	// Avoid silently discarding trailing documents during re-encoding.
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		return errYAML
	}
	return nil
}

// Work on the YAML syntax tree to keep sibling providers, comments and scalar
// styles. Formatting changes are reversed byte for byte on a clean uninstall.
func editYAML(data []byte, changes, before map[string]any) ([]byte, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	var document yaml.Node
	if err := decodeYAML(data, &document); err != nil {
		return nil, err
	}
	for _, key := range sorted(changes) {
		if err := updateNode(document.Content[0], key, changes[key], before); err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&document); err != nil {
		return nil, errYAML
	}
	if err := enc.Close(); err != nil {
		return nil, errYAML
	}
	result := out.Bytes()
	if bytes.Contains(data, []byte("\r\n")) {
		result = bytes.ReplaceAll(result, []byte("\n"), []byte("\r\n"))
	}
	return result, nil
}

func updateNode(parent *yaml.Node, path string, value any, original map[string]any) error {
	if parent.Kind != yaml.MappingNode {
		return errYAML
	}
	key, tail, nested := strings.Cut(path, ".")
	i := 0
	for i < len(parent.Content) && parent.Content[i].Value != key {
		i += 2
	}
	if i == len(parent.Content) {
		if value == nil {
			return nil
		}
		parent.Style = 0
		parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
	}
	child := parent.Content[i+1]
	if nested {
		prior, _ := original[key].(map[string]any)
		if err := updateNode(child, tail, value, prior); err != nil {
			return err
		}
		if len(child.Content) > 0 || prior != nil {
			return nil
		}
	} else if value != nil {
		if err := child.Encode(value); err != nil {
			return errYAML
		}
		return nil
	}
	parent.Content = append(parent.Content[:i], parent.Content[i+2:]...)
	return nil
}
