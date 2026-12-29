package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tidwall/sjson"
)

var bom = []byte{0xef, 0xbb, 0xbf}

func parse(client string, raw []byte) (map[string]any, error) {
	data := bytes.TrimPrefix(raw, bom)
	doc := map[string]any{}
	if len(bytes.TrimSpace(data)) == 0 {
		return doc, nil
	}
	var err error
	if client == "codex" {
		err = toml.Unmarshal(data, &doc)
	} else if client == "dsh" {
		err = decodeYAML(data, &doc)
	} else {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil || doc == nil {
		return nil, errors.New("invalid client configuration; original preserved")
	}
	containers := map[string][]string{
		"codex": {"model_providers"}, "claude": {"env"}, "opencode": {"provider"},
		"pi": {"providers"}, "dsh": {"llm-pi-ai", "llm-pi-ai.providers"},
	}
	for _, key := range containers[client] {
		if v := get(doc, key); v != nil {
			if _, valid := v.(map[string]any); !valid {
				return nil, errors.New("unexpected client configuration structure")
			}
		}
	}
	return doc, nil
}

func get(doc map[string]any, key string) any {
	var value any = doc
	for _, k := range strings.Split(key, ".") {
		m, _ := value.(map[string]any)
		value = m[k]
	}
	return value
}

func patch(client string, raw []byte, changes map[string]any, before map[string]any) ([]byte, error) {
	data := bytes.TrimPrefix(raw, bom)
	var edited []byte
	var err error
	if client == "codex" {
		edited = editTOML(data, changes)
	} else if client == "dsh" {
		edited, err = editYAML(data, changes, before)
		if err != nil {
			return nil, err
		}
	} else {
		if len(bytes.TrimSpace(data)) == 0 {
			data = []byte("{}")
		}
		edited = data
		for _, k := range sorted(changes) {
			v := changes[k]
			if v == nil {
				edited, err = sjson.DeleteBytes(edited, k)
			} else {
				edited, err = sjson.SetBytes(edited, k, v)
			}
			if err != nil {
				return nil, err
			}
		}
		// Remove containers we created, but preserve originally empty user objects.
		doc, err := parse(client, edited)
		if err != nil {
			return nil, err
		}
		for _, parent := range emptyParents(doc, changes, before) {
			edited, err = sjson.DeleteBytes(edited, parent)
			if err != nil {
				return nil, err
			}
		}
	}
	if bytes.HasPrefix(raw, bom) {
		edited = append(bytes.Clone(bom), edited...)
	}
	updated, err := parse(client, edited)
	if err != nil {
		return nil, err
	}
	// A line resembling a managed assignment may be inside a multiline TOML
	// string. Refuse the entire edit if any unrelated value would be changed.
	original, err := parse(client, raw)
	if err != nil {
		return nil, err
	}
	for key, value := range changes {
		if !reflect.DeepEqual(get(updated, key), value) {
			return nil, errors.New("unsupported configuration layout; original preserved")
		}
	}
	if !reflect.DeepEqual(unmanaged(original, changes), unmanaged(updated, changes)) {
		return nil, errors.New("edit would change unrelated settings; original preserved")
	}
	return edited, nil
}

func unmanaged(doc map[string]any, changes map[string]any) map[string]any {
	for key := range changes {
		parts := strings.Split(key, ".")
		parent := doc
		for _, part := range parts[:len(parts)-1] {
			parent, _ = parent[part].(map[string]any)
		}
		delete(parent, parts[len(parts)-1])
	}
	emptyParents(doc, changes, nil)
	return doc
}

// Prune deepest-first so a newly empty provider block can disappear as well.
func emptyParents(doc, changes, before map[string]any) []string {
	var removed []string
	for _, key := range sorted(changes) {
		for {
			i := strings.LastIndexByte(key, '.')
			if i < 0 {
				break
			}
			key = key[:i]
			obj, ok := get(doc, key).(map[string]any)
			if !ok || len(obj) != 0 || get(before, key) != nil {
				break
			}
			parts := strings.Split(key, ".")
			parent := doc
			for _, part := range parts[:len(parts)-1] {
				parent, _ = parent[part].(map[string]any)
			}
			delete(parent, parts[len(parts)-1])
			removed = append(removed, key)
		}
	}
	return removed
}

func sorted(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var assignment = regexp.MustCompile(`^(\s*([A-Za-z_][\w-]*)\s*=\s*)(?:"(?:\\.|[^"\\])*"|'[^']*')(\s*(?:#.*)?)$`)

const provider = "model_providers.nvi"

// Only edit single-line managed strings. Never reserialize the rest of a TOML
// document: it may contain comments, arrays of tables and unrelated profiles.
func editTOML(raw []byte, changes map[string]any) []byte {
	nl := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	var out, root, section []string
	found := map[string]bool{}
	table := ""
	hasProvider := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			table = strings.TrimSpace(strings.SplitN(trim, "#", 2)[0])
			hasProvider = hasProvider || table == "["+provider+"]"
		}
		match := assignment.FindStringSubmatch(line)
		if match != nil && (table == "" || table == "["+provider+"]") {
			key := match[2]
			if table != "" {
				key = provider + "." + key
			}
			if value, ok := changes[key]; ok {
				found[key] = true
				if value == nil {
					continue
				}
				quoted, _ := json.Marshal(value)
				line = match[1] + string(quoted) + match[3]
			}
		}
		out = append(out, line)
	}
	for _, key := range sorted(changes) {
		if found[key] || changes[key] == nil {
			continue
		}
		quoted, _ := json.Marshal(changes[key])
		line := strings.TrimPrefix(key, provider+".") + " = " + string(quoted)
		if strings.HasPrefix(key, provider+".") {
			section = append(section, line)
		} else {
			root = append(root, line)
		}
	}
	if len(section) > 0 && !hasProvider {
		out = append(out, "["+provider+"]")
		out = append(out, section...)
		out = append(out, "")
	}
	if hasProvider && len(section) == 0 {
		for i, line := range out {
			if strings.TrimSpace(line) != "["+provider+"]" {
				continue
			}
			empty := true
			for _, after := range out[i+1:] {
				s := strings.TrimSpace(after)
				if strings.HasPrefix(s, "[") {
					break
				}
				if s != "" && !strings.HasPrefix(s, "#") {
					empty = false
					break
				}
			}
			if empty {
				out = append(out[:i], out[i+1:]...)
			}
			break
		}
	}
	return []byte(strings.Join(append(root, out...), nl))
}
