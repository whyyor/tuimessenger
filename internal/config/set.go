package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"

	"gopkg.in/yaml.v3"
)

// SetBool changes one setting in config.yaml (e.g. section "slack", key "include_channels") and keeps everything
// else as it was, comments included. A missing file, section or key is created.
func SetBool(path, section, key string, value bool) error {
	return setScalar(path, section, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)})
}

// SetInt is SetBool for a number.
func SetInt(path, section, key string, value int) error {
	return setScalar(path, section, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(value)})
}

// SetString is SetBool for text.
func SetString(path, section, key, value string) error {
	return setScalar(path, section, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
}

// SetStrings is SetBool for a list, written on one line ([a, b]); section "" puts it at the top level.
func SetStrings(path, section, key string, values []string) error {
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, v := range values {
		list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	return setScalar(path, section, key, list)
}

func setScalar(path, section, key string, val *yaml.Node) error {
	return editFile(path, func(root *yaml.Node) error {
		sec := root
		if section != "" {
			var err error
			if sec, err = mapping(sec, section); err != nil {
				return err
			}
		}
		setKey(sec, key, val)
		return nil
	})
}

// SetStringsAt sets the list at a nested key (e.g. profiles, work, networks), creating the sections on the way;
// written on one line ([a, b]). Everything else in the file stays as it was, comments included.
func SetStringsAt(path string, keys []string, values []string) error {
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, v := range values {
		list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	return editFile(path, func(root *yaml.Node) error {
		sec, err := mappingAt(root, keys[:len(keys)-1])
		if err != nil {
			return err
		}
		setKey(sec, keys[len(keys)-1], list)
		return nil
	})
}

// SetBoolAt sets the bool at a nested key (e.g. profiles, work, mute_others), creating the sections on the way.
func SetBoolAt(path string, keys []string, value bool) error {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)}
	return editFile(path, func(root *yaml.Node) error {
		sec, err := mappingAt(root, keys[:len(keys)-1])
		if err != nil {
			return err
		}
		setKey(sec, keys[len(keys)-1], node)
		return nil
	})
}

// RenameKey renames the last of keys in its section, keeping its value, place and comments. A missing key is no error.
func RenameKey(path string, keys []string, newName string) error {
	return editFile(path, func(root *yaml.Node) error {
		sec, err := mappingAt(root, keys[:len(keys)-1])
		if err != nil {
			return err
		}
		if i := keyIndex(sec, keys[len(keys)-1]); i >= 0 {
			sec.Content[i].Value = newName
		}
		return nil
	})
}

// DeleteKey removes the last of keys and its value; a section left empty is removed too. A missing key is no error.
func DeleteKey(path string, keys []string) error {
	return editFile(path, func(root *yaml.Node) error {
		parents := []*yaml.Node{root}
		for _, key := range keys[:len(keys)-1] {
			i := keyIndex(parents[len(parents)-1], key)
			if i < 0 || parents[len(parents)-1].Content[i+1].Kind != yaml.MappingNode {
				return nil
			}
			parents = append(parents, parents[len(parents)-1].Content[i+1])
		}
		for depth := len(keys) - 1; depth >= 0; depth-- {
			sec := parents[depth]
			if i := keyIndex(sec, keys[depth]); i >= 0 {
				sec.Content = append(sec.Content[:i], sec.Content[i+2:]...)
			}
			if depth == 0 || len(sec.Content) > 0 {
				break
			}
		}
		return nil
	})
}

// editFile reads a YAML file as nodes (a missing or empty one as an empty mapping), lets edit change them and
// writes the result atomically. yaml.Node keeps the file's structure and comments, unlike decoding into a struct.
func editFile(path string, edit func(root *yaml.Node) error) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var doc yaml.Node
	if len(bytes.TrimSpace(data)) > 0 {
		if err = yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("failed to read %s: %w", path, err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return errors.New("config.yaml isn't a list of settings")
	}
	if err = edit(doc.Content[0]); err != nil {
		return err
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err = enc.Encode(&doc); err != nil {
		return err
	} else if err = enc.Close(); err != nil {
		return err
	}
	// Write a new file and rename it over the old one, so a crash can't leave a half-written config.
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// setKey sets key in a mapping, keeping the old value's comments, or adds it at the end.
func setKey(sec *yaml.Node, key string, val *yaml.Node) {
	if i := keyIndex(sec, key); i >= 0 {
		val.HeadComment, val.LineComment = sec.Content[i+1].HeadComment, sec.Content[i+1].LineComment
		sec.Content[i+1] = val
	} else {
		sec.Content = append(sec.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, val)
	}
}

// mappingAt walks (and creates) nested sections, e.g. profiles → work.
func mappingAt(root *yaml.Node, keys []string) (*yaml.Node, error) {
	sec := root
	for _, key := range keys {
		var err error
		if sec, err = mapping(sec, key); err != nil {
			return nil, err
		}
	}
	return sec, nil
}

// mapping returns the map under key in parent, creating it (or filling an empty "key:") if needed.
func mapping(parent *yaml.Node, key string) (*yaml.Node, error) {
	if parent.Kind != yaml.MappingNode {
		return nil, errors.New("config.yaml isn't a list of settings")
	}
	i := keyIndex(parent, key)
	if i < 0 {
		node := &yaml.Node{Kind: yaml.MappingNode}
		parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, node)
		return node, nil
	}
	node := parent.Content[i+1]
	if node.Kind == yaml.ScalarNode && (node.Tag == "!!null" || node.Value == "") {
		node.Kind, node.Tag, node.Value = yaml.MappingNode, "", ""
	}
	if node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%q in config.yaml isn't a section", key)
	}
	return node, nil
}

// keyIndex finds key in a mapping node, whose Content alternates keys and values.
func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}
