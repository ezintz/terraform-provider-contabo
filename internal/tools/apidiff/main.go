// Command apidiff compares two copies of Contabo's API description and lists,
// as Markdown, the operations that were added, removed or changed. It exits
// with status 1 when there is a difference, so that a workflow can act on it.
//
//	go run ./internal/tools/apidiff api/contabo-v1.yaml /tmp/published.yaml
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: apidiff <stored description> <published description>")
		os.Exit(2)
	}
	stored, err := operations(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	published, err := operations(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	var added, removed, changed []string
	for name, digest := range published {
		switch was, known := stored[name]; {
		case !known:
			added = append(added, name)
		case was != digest:
			changed = append(changed, name)
		}
	}
	for name := range stored {
		if _, still := published[name]; !still {
			removed = append(removed, name)
		}
	}
	if len(added)+len(removed)+len(changed) == 0 {
		fmt.Println("The published description has the same operations as the stored one.")
		return
	}

	fmt.Println("The description at https://api.contabo.com/api-v1.yaml differs from `api/contabo-v1.yaml`, which the client was generated from.")
	fmt.Println()
	fmt.Println("Run `make update-api`, then give every added operation a resource or data source and adjust the objects that call a changed one. `make test` names the operations nothing calls yet.")
	for _, section := range []struct {
		title string
		names []string
	}{{"Added", added}, {"Removed", removed}, {"Changed", changed}} {
		if len(section.names) == 0 {
			continue
		}
		sort.Strings(section.names)
		fmt.Printf("\n## %s\n\n", section.title)
		for _, name := range section.names {
			fmt.Printf("- `%s`\n", name)
		}
	}
	os.Exit(1)
}

// operations maps "METHOD /path" to a digest of everything the description
// says about that operation. References to shared schemas are followed, so
// that a change to a schema shows up at every operation that uses it.
func operations(file string) (map[string][32]byte, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	paths, _ := doc["paths"].(map[string]any)
	if len(paths) == 0 {
		return nil, fmt.Errorf("%s: no paths; this is not an API description", file)
	}

	found := map[string][32]byte{}
	for path, item := range paths {
		methods, _ := item.(map[string]any)
		for method, operation := range methods {
			switch method {
			case "get", "post", "put", "patch", "delete":
			default:
				continue
			}
			// Marshalling sorts the keys, so the digest does not depend on
			// the order Contabo happens to write them in.
			resolved, err := json.Marshal(resolve(doc, operation, nil))
			if err != nil {
				return nil, fmt.Errorf("%s: %s %s: %w", file, method, path, err)
			}
			found[strings.ToUpper(method)+" "+path] = sha256.Sum256(resolved)
		}
	}
	return found, nil
}

// resolve replaces every {"$ref": "#/a/b"} below node with what it points to.
// A reference that is already being resolved further up is left as it is,
// because a schema may contain itself.
func resolve(doc map[string]any, node any, open []string) any {
	switch node := node.(type) {
	case map[string]any:
		if ref, ok := node["$ref"].(string); ok && strings.HasPrefix(ref, "#/") {
			for _, already := range open {
				if already == ref {
					return node
				}
			}
			var target any = doc
			for _, key := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
				within, _ := target.(map[string]any)
				target = within[key]
			}
			return resolve(doc, target, append(open, ref))
		}
		resolved := make(map[string]any, len(node))
		for key, value := range node {
			resolved[key] = resolve(doc, value, open)
		}
		return resolved
	case []any:
		resolved := make([]any, len(node))
		for i, value := range node {
			resolved[i] = resolve(doc, value, open)
		}
		return resolved
	}
	return node
}
