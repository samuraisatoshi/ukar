package fileformat

import (
	"encoding/xml"
	"fmt"
	"os"
	"sort"
	"strings"
)

type xmlNode struct {
	XMLName xml.Name
	Content string     `xml:",chardata"`
	Attrs   []xml.Attr `xml:",any,attr"`
	Children []xmlNode `xml:",any"`
}

// XMLGet retrieves the text content of the first matching element.
func XMLGet(filePath, key string) (GetResult, error) {
	nodes, err := xmlParseRoot(filePath)
	if err != nil {
		return GetResult{}, err
	}
	for _, n := range nodes {
		if n.XMLName.Local == key {
			return GetResult{FilePath: filePath, Key: key, Value: strings.TrimSpace(n.Content)}, nil
		}
	}
	return GetResult{}, fmt.Errorf("element %q not found", key)
}

// XMLSet updates or inserts a top-level element's text content using line scanning.
func XMLSet(filePath, key, value string) (SetResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil && !os.IsNotExist(err) {
		return SetResult{}, fmt.Errorf("read: %w", err)
	}
	content := string(raw)
	open := "<" + key + ">"
	close := "</" + key + ">"
	start := strings.Index(content, open)
	end := strings.Index(content, close)
	if start >= 0 && end >= 0 {
		before := content[:start+len(open)]
		after := content[end:]
		content = before + value + after
	} else {
		// append before closing root tag or at end
		rootClose := xmlFindRootClose(content)
		if rootClose >= 0 {
			content = content[:rootClose] + "  " + open + value + close + "\n" + content[rootClose:]
		} else {
			content += open + value + close + "\n"
		}
	}
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil { //nolint:gosec
		return SetResult{}, fmt.Errorf("write: %w", err)
	}
	return SetResult{FilePath: filePath, Key: key, Value: value}, nil
}

// XMLDeleteKey removes the first top-level element with the given name.
func XMLDeleteKey(filePath, key string) (DeleteResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return DeleteResult{}, fmt.Errorf("read: %w", err)
	}
	content := string(raw)
	open := "<" + key
	closeTag := "</" + key + ">"
	start := strings.Index(content, open)
	end := strings.Index(content, closeTag)
	existed := start >= 0 && end >= 0
	if existed {
		content = content[:start] + content[end+len(closeTag):]
	}
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil { //nolint:gosec
		return DeleteResult{}, fmt.Errorf("write: %w", err)
	}
	return DeleteResult{FilePath: filePath, Key: key, Deleted: existed}, nil
}

// XMLListKeys returns all direct-child element names of the root element.
func XMLListKeys(filePath string) (SchemaResult, error) {
	nodes, err := xmlParseRoot(filePath)
	if err != nil {
		return SchemaResult{}, err
	}
	seen := map[string]bool{}
	keys := make([]KeyEntry, 0)
	for _, n := range nodes {
		name := n.XMLName.Local
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		typ := "element"
		if strings.TrimSpace(n.Content) != "" && len(n.Children) == 0 {
			typ = "text"
		} else if len(n.Children) > 0 {
			typ = "object"
		}
		keys = append(keys, KeyEntry{Key: name, Type: typ})
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })
	return SchemaResult{FilePath: filePath, Keys: keys}, nil
}

// XMLSchema is an alias for XMLListKeys.
func XMLSchema(filePath string) (SchemaResult, error) {
	return XMLListKeys(filePath)
}

// XMLSearch finds elements whose name or text content matches pattern.
func XMLSearch(filePath, pattern string) (SearchResult, error) {
	nodes, err := xmlParseRoot(filePath)
	if err != nil {
		return SearchResult{}, err
	}
	var matches []SearchMatch
	for _, n := range nodes {
		name := n.XMLName.Local
		val := strings.TrimSpace(n.Content)
		if strings.Contains(name, pattern) || strings.Contains(val, pattern) {
			matches = append(matches, SearchMatch{Key: name, Value: val})
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Key < matches[j].Key })
	return SearchResult{FilePath: filePath, Pattern: pattern, Matches: matches}, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func xmlParseRoot(filePath string) ([]xmlNode, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	dec := xml.NewDecoder(strings.NewReader(string(raw)))
	var root xmlNode
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	return root.Children, nil
}

func xmlFindRootClose(content string) int {
	// find last closing tag
	idx := strings.LastIndex(content, "</")
	if idx < 0 {
		return -1
	}
	return idx
}
