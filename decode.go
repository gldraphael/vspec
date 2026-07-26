package videolib

import (
	"fmt"
	"io"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// DecodeOptions controls YAML decoding.
type DecodeOptions struct {
	Filename string
}

// Decode reads a YAML video-spec document.
func Decode(r io.Reader, opts DecodeOptions) (*Spec, Diagnostics, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, nil, err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, Diagnostics{{
			Severity: SeverityError,
			Message:  err.Error(),
		}}, err
	}
	if len(node.Content) == 0 {
		return nil, Diagnostics{{
			Severity: SeverityError,
			Message:  "empty document",
		}}, fmt.Errorf("empty document")
	}

	root := node.Content[0]
	raw, err := yamlNodeToJSON(root)
	if err != nil {
		return nil, Diagnostics{{
			Severity: SeverityError,
			Message:  err.Error(),
		}}, err
	}

	var spec Spec
	if err := root.Decode(&spec); err != nil {
		return nil, Diagnostics{{
			Severity: SeverityError,
			Message:  err.Error(),
		}}, err
	}
	spec.raw = raw
	spec.positions = map[string]SourcePosition{}
	spec.filename = opts.Filename
	collectPositions(root, "", spec.positions)
	return &spec, nil, nil
}

func yamlNodeToJSON(node *yaml.Node) (any, error) {
	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) == 0 {
			return nil, nil
		}
		return yamlNodeToJSON(node.Content[0])
	case yaml.MappingNode:
		obj := map[string]any{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			value := node.Content[i+1]
			if key.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("mapping key at line %d must be a scalar", key.Line)
			}
			v, err := yamlNodeToJSON(value)
			if err != nil {
				return nil, err
			}
			obj[key.Value] = v
		}
		return obj, nil
	case yaml.SequenceNode:
		arr := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			v, err := yamlNodeToJSON(child)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		return arr, nil
	case yaml.ScalarNode:
		switch node.Tag {
		case "!!null":
			return nil, nil
		case "!!bool":
			v, err := strconv.ParseBool(node.Value)
			if err != nil {
				return nil, err
			}
			return v, nil
		case "!!int":
			v, err := strconv.ParseInt(node.Value, 10, 64)
			if err == nil {
				return v, nil
			}
			u, uerr := strconv.ParseUint(node.Value, 10, 64)
			if uerr != nil {
				return nil, err
			}
			return u, nil
		case "!!float":
			v, err := strconv.ParseFloat(node.Value, 64)
			if err != nil {
				return nil, err
			}
			return v, nil
		default:
			return node.Value, nil
		}
	case yaml.AliasNode:
		if node.Alias == nil {
			return nil, fmt.Errorf("nil alias at line %d", node.Line)
		}
		return yamlNodeToJSON(node.Alias)
	default:
		return nil, fmt.Errorf("unsupported YAML node kind %d at line %d", node.Kind, node.Line)
	}
}

func collectPositions(node *yaml.Node, path string, positions map[string]SourcePosition) {
	if node == nil {
		return
	}
	if path != "" {
		positions[path] = SourcePosition{Line: node.Line, Column: node.Column}
	}
	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) > 0 {
			collectPositions(node.Content[0], path, positions)
		}
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			value := node.Content[i+1]
			childPath := path + "/" + escapeJSONPointer(key.Value)
			positions[childPath] = SourcePosition{Line: value.Line, Column: value.Column}
			collectPositions(value, childPath, positions)
		}
	case yaml.SequenceNode:
		for i, child := range node.Content {
			childPath := path + "/" + strconv.Itoa(i)
			positions[childPath] = SourcePosition{Line: child.Line, Column: child.Column}
			collectPositions(child, childPath, positions)
		}
	}
}

func escapeJSONPointer(s string) string {
	out := ""
	for _, r := range s {
		switch r {
		case '~':
			out += "~0"
		case '/':
			out += "~1"
		default:
			out += string(r)
		}
	}
	return out
}

func (s *Spec) sourcePosition(path string) SourcePosition {
	if s == nil || s.positions == nil {
		return SourcePosition{}
	}
	if pos, ok := s.positions[path]; ok {
		return pos
	}
	return SourcePosition{}
}
