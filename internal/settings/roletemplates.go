package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxRoleTemplates     = 64
	MaxRoleTemplateBytes = 512 << 10
	MaxRoleTemplateNorms = 64 << 10
	MaxRoleTemplateText  = 8 << 10
	MaxRoleExamples      = 8
	MaxRoleExampleBytes  = 8 << 10
	MaxRoleSchemaBytes   = 16 << 10
)

var roleTemplateIDPattern = regexp.MustCompile(`^role_[a-z][a-z0-9]*(?:_[a-z][a-z0-9]*)+_v[1-9][0-9]*$`)

// RoleTemplate is an installable role definition. It is separate from an
// AgentRole (a seat): a template says what a viewpoint does, never which
// local Agent runs it.
type RoleTemplate struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Identity      string        `json:"identity,omitempty"`
	Version       int           `json:"version"`
	Status        string        `json:"status,omitempty"`
	Phase         string        `json:"phase"`
	Capabilities  []string      `json:"capabilities,omitempty"`
	Modes         []string      `json:"modes,omitempty"`
	Stance        string        `json:"stance,omitempty"`
	StanceChoices []string      `json:"stanceChoices,omitempty"`
	ParallelSafe  bool          `json:"parallelSafe,omitempty"`
	MultiSeat     bool          `json:"multiSeat,omitempty"`
	ClosesTurn    bool          `json:"closesTurn,omitempty"`
	Norms         string        `json:"norms"`
	Limits        []string      `json:"limits,omitempty"`
	Expects       []string      `json:"expects,omitempty"`
	Requires      []string      `json:"requires,omitempty"`
	Forbidden     []string      `json:"forbidden,omitempty"`
	MaxInput      int           `json:"maxInput,omitempty"`
	Output        []string      `json:"output,omitempty"`
	OutputFormat  string        `json:"outputFormat,omitempty"`
	OutputSchema  string        `json:"outputSchema,omitempty"`
	Examples      []RoleExample `json:"examples,omitempty"`
	CanaryPercent int           `json:"canaryPercent,omitempty"`
}

// RoleExample keeps an input and the output the template expects for it.
// Older template files stored one free-form string per example; the custom
// decoder below keeps those files readable.
type RoleExample struct {
	Input  string `json:"input"`
	Output string `json:"output"`
}

func (example *RoleExample) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		example.Input, example.Output = splitLegacyRoleExample(text)
		return nil
	}
	type plainRoleExample RoleExample
	var value plainRoleExample
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	example.Input = strings.TrimSpace(value.Input)
	example.Output = strings.TrimSpace(value.Output)
	return nil
}

// splitLegacyRoleExample keeps an old free-form sample usable. It splits on
// explicit Input/Output labels, and a sample with no labels stays an input
// and output pair only when a blank line separates the two halves.
func splitLegacyRoleExample(text string) (string, string) {
	text = strings.TrimSpace(text)
	lower := strings.ToLower(text)
	if index := strings.Index(lower, "output:"); index > 0 {
		input := strings.TrimSpace(text[:index])
		input = strings.TrimSpace(strings.TrimPrefix(input, "Input:"))
		input = strings.TrimSpace(strings.TrimPrefix(input, "input:"))
		output := strings.TrimSpace(text[index+len("output:"):])
		if input != "" && output != "" {
			return input, output
		}
	}
	if parts := strings.SplitN(text, "\n\n", 2); len(parts) == 2 {
		input, output := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if input != "" && output != "" {
			return input, output
		}
	}
	return text, text
}

// NextRoleTemplateVersion returns a template edited from previous under a new
// version. The ID and every contract field move together, and the previous
// definition remains in the map for plans that captured it.
func NextRoleTemplateVersion(previous RoleTemplate, edited RoleTemplate) RoleTemplate {
	version := max(previous.Version, edited.Version) + 1
	edited.ID = roleTemplateFamily(previous.ID) + fmt.Sprintf("_v%d", version)
	edited.Version = version
	if edited.Status == "" {
		edited.Status = "draft"
	}
	return edited
}

func roleTemplateFamily(id string) string {
	if index := strings.LastIndex(id, "_v"); index > 0 {
		return id[:index]
	}
	return strings.TrimSuffix(id, fmt.Sprintf("_v%d", 1))
}

// IsInstalledRoleID reports whether a seat key belongs to an installed role
// template rather than one of the built-in Agent role presets. Installed IDs
// are stable role_*_vN keys, so a seat can bind a template without inventing a
// hidden preset for it.
func IsInstalledRoleID(id string) bool {
	return strings.HasPrefix(id, "role_") && strings.Contains(id, "_v")
}

// ValidateRoleDisplayName keeps the display name readable and stable:
// non-empty domain, function and viewpoint segments, without control text.
// Legacy ASCII names are still accepted for imported templates so an old
// English export does not become unreadable; templates created here use the
// documented middle-dot form.
func ValidateRoleDisplayName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) {
		return errors.New("role template needs a display name")
	}
	if strings.Contains(name, "·") {
		parts := strings.Split(name, "·")
		if len(parts) != 3 {
			return errors.New("role display name needs domain · function · viewpoint")
		}
		for _, part := range parts {
			if strings.TrimSpace(part) == "" || strings.ContainsFunc(part, unicode.IsControl) {
				return errors.New("role display name needs three nonempty segments")
			}
		}
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("role display name must not contain control characters")
	}
	return nil
}

// Clone copies a role template without sharing its slices, so an editor can
// change a draft without mutating the saved definition.
func (template RoleTemplate) Clone() RoleTemplate {
	template.Capabilities = slices.Clone(template.Capabilities)
	template.Modes = slices.Clone(template.Modes)
	template.StanceChoices = slices.Clone(template.StanceChoices)
	template.Limits = slices.Clone(template.Limits)
	template.Expects = slices.Clone(template.Expects)
	template.Requires = slices.Clone(template.Requires)
	template.Forbidden = slices.Clone(template.Forbidden)
	template.Output = slices.Clone(template.Output)
	template.Examples = slices.Clone(template.Examples)
	return template
}

func (template RoleTemplate) Validate() error {
	if len(template.ID) < 8 || len(template.ID) > 160 || !roleTemplateIDPattern.MatchString(template.ID) ||
		!strings.HasSuffix(template.ID, fmt.Sprintf("_v%d", template.Version)) {
		return errors.New("role template needs a role_*_vN ID")
	}
	if template.Version < 1 || template.Version > 1_000_000 {
		return errors.New("role template version must be positive")
	}
	if strings.TrimSpace(template.Name) == "" || len(template.Name) > 256 || !utf8.ValidString(template.Name) {
		return errors.New("role template needs a name")
	}
	if err := ValidateRoleDisplayName(template.Name); err != nil {
		return err
	}
	if len(template.Identity) > MaxRoleTemplateText || !utf8.ValidString(template.Identity) {
		return fmt.Errorf("role template identity is limited to %d bytes", MaxRoleTemplateText)
	}
	switch template.Status {
	case "", "draft", "active", "deprecated", "archived":
	default:
		return fmt.Errorf("unknown role template status %q", template.Status)
	}
	switch template.Phase {
	case "draft", "analyze", "review", "gate", "close":
	default:
		return fmt.Errorf("unknown role template phase %q", template.Phase)
	}
	if strings.TrimSpace(template.Norms) == "" || len(template.Norms) > MaxRoleTemplateNorms || !utf8.ValidString(template.Norms) {
		return errors.New("role template needs norms")
	}
	if template.MaxInput < 0 || template.MaxInput > 256<<10 {
		return errors.New("role template maxInput must be between 0 and 256 KiB")
	}
	if template.ClosesTurn && template.Phase != "close" {
		return errors.New("only a close role may close a turn")
	}
	if strings.TrimSpace(template.Stance) == "" && slices.Contains(template.Modes, "debate") {
		return errors.New("a debate role needs a stance")
	}
	if template.Stance != "" && !slices.Contains(template.StanceChoices, template.Stance) {
		if len(template.StanceChoices) != 0 {
			return fmt.Errorf("role template default stance %q is not one of its stance choices", template.Stance)
		}
	}
	if slices.Contains(template.Modes, "debate") && len(slices.Compact(slices.Clone(template.StanceChoices))) < 2 {
		if len(template.StanceChoices) != 0 {
			return errors.New("a debate role needs at least two stance choices")
		}
	}
	tags := 1 + len(template.Capabilities) + len(template.Modes)
	if template.Stance != "" {
		tags++
	}
	if tags > 6 {
		return fmt.Errorf("role template has %d tags; the limit is 6", tags)
	}
	if template.CanaryPercent < 0 || template.CanaryPercent > 100 {
		return errors.New("role template canary must be between 0 and 100 percent")
	}
	for _, item := range template.Expects {
		switch item {
		case "goal", "constraints", "evidence", "proposal", "decision", "conflicts", "upstream":
		default:
			return fmt.Errorf("unknown role template input %q", item)
		}
	}
	for _, item := range template.Requires {
		switch item {
		case "goal", "constraints", "evidence", "proposal", "decision", "conflicts", "upstream":
		default:
			return fmt.Errorf("unknown required role input %q", item)
		}
	}
	for _, item := range template.Limits {
		if strings.TrimSpace(item) == "" || len(item) > 512 || !utf8.ValidString(item) {
			return errors.New("role template limits must be nonempty text")
		}
	}
	for _, item := range template.Forbidden {
		if strings.TrimSpace(item) == "" || len(item) > 512 || !utf8.ValidString(item) {
			return errors.New("role template forbidden entries must be nonempty text")
		}
	}
	if len(template.Forbidden) == 0 {
		return errors.New("role template needs at least one forbidden rule")
	}
	for _, item := range template.Output {
		if strings.TrimSpace(item) == "" || len(item) > 64 || !utf8.ValidString(item) {
			return errors.New("role template output fields must be short nonempty names")
		}
	}
	switch template.OutputFormat {
	case "", "json":
	default:
		return fmt.Errorf("unknown role template output format %q", template.OutputFormat)
	}
	if template.OutputFormat == "json" && len(template.Output) == 0 {
		return errors.New("a json output format needs at least one output field")
	}
	if template.OutputSchema != "" {
		if template.OutputFormat != "json" {
			return errors.New("a role template output schema needs the json format")
		}
		if len(template.OutputSchema) > MaxRoleSchemaBytes || !utf8.ValidString(template.OutputSchema) {
			return fmt.Errorf("role template output schema is limited to %d bytes", MaxRoleSchemaBytes)
		}
		if _, err := ParseRoleOutputSchema(template.OutputSchema); err != nil {
			return fmt.Errorf("role template output schema is not a JSON object: %w", err)
		}
	}
	if len(template.Examples) > MaxRoleExamples {
		return fmt.Errorf("role template keeps at most %d examples", MaxRoleExamples)
	}
	for _, example := range template.Examples {
		if strings.TrimSpace(example.Input) == "" || strings.TrimSpace(example.Output) == "" {
			return errors.New("each role example needs input and output")
		}
		if len(example.Input) > MaxRoleExampleBytes || len(example.Output) > MaxRoleExampleBytes ||
			!utf8.ValidString(example.Input) || !utf8.ValidString(example.Output) {
			return fmt.Errorf("role example input and output are limited to %d bytes", MaxRoleExampleBytes)
		}
	}
	for _, capability := range template.Capabilities {
		switch capability {
		case "diverge", "research", "critique", "verify", "synthesize", "moderate", "implement":
		default:
			return fmt.Errorf("unknown role template capability %q", capability)
		}
	}
	for _, mode := range template.Modes {
		switch mode {
		case "serial", "parallel", "debate":
		default:
			return fmt.Errorf("unknown role template mode %q", mode)
		}
	}
	switch template.Stance {
	case "", "neutral", "conservative", "contrarian", "guardrail":
	default:
		return fmt.Errorf("unknown role template stance %q", template.Stance)
	}
	for _, stance := range template.StanceChoices {
		switch stance {
		case "neutral", "conservative", "contrarian", "guardrail":
		default:
			return fmt.Errorf("unknown role template stance choice %q", stance)
		}
	}
	return nil
}

// CurrentRoleTemplates returns one template per family: the newest version
// that is still selectable. Older versions stay in RoleTemplates for plans
// that captured their snapshots, but a new meeting must not show both v1 and
// v2 as separate roles.
func (p Prefs) CurrentRoleTemplates() []RoleTemplate {
	byFamily := p.roleTemplateFamilies()
	families := slices.Sorted(maps.Keys(byFamily))
	out := make([]RoleTemplate, 0, len(families))
	for _, family := range families {
		out = append(out, byFamily[family])
	}
	return out
}

// RoleTemplateHistory returns every historical version, keyed by exact ID, so
// a plan saved against v1 can still resolve its captured template after v2 has
// been installed. CurrentRoleTemplates is the new-task view.
func (p Prefs) RoleTemplateHistory() []RoleTemplate {
	ids := slices.Sorted(maps.Keys(p.RoleTemplates))
	out := make([]RoleTemplate, 0, len(ids))
	for _, id := range ids {
		out = append(out, p.RoleTemplates[id])
	}
	return out
}

// RoleTemplateHistoryFor returns a family's versions, newest first. The
// settings view uses it to offer an old definition as a new version without
// mutating the records that already ran.
func (p Prefs) RoleTemplateHistoryFor(id string) []RoleTemplate {
	family := roleTemplateFamily(id)
	var history []RoleTemplate
	for _, template := range p.RoleTemplates {
		if roleTemplateFamily(template.ID) == family {
			history = append(history, template)
		}
	}
	slices.SortFunc(history, func(left, right RoleTemplate) int {
		return right.Version - left.Version
	})
	return history
}

func (p Prefs) roleTemplateFamilies() map[string]RoleTemplate {
	byFamily := map[string]RoleTemplate{}
	for _, template := range p.RoleTemplates {
		family := roleTemplateFamily(template.ID)
		current, exists := byFamily[family]
		if !exists || template.Version > current.Version {
			byFamily[family] = template
		}
	}
	return byFamily
}

// CurrentRoleVersion returns the current template for a role family, or the
// exact template when the ID is not a versioned role.
func (p Prefs) CurrentRoleVersion(id string) (RoleTemplate, bool) {
	family := roleTemplateFamily(id)
	var current RoleTemplate
	found := false
	for _, template := range p.RoleTemplates {
		if roleTemplateFamily(template.ID) != family {
			continue
		}
		if !found || template.Version > current.Version {
			current, found = template, true
		}
	}
	if !found {
		if template, ok := p.RoleTemplates[id]; ok {
			return template, true
		}
	}
	return current, found
}

// RoleTemplateVersion extracts the trailing _vN from a stable role ID.
func RoleTemplateVersion(id string) int {
	index := strings.LastIndex(id, "_v")
	if index < 0 {
		return 0
	}
	version, _ := strconv.Atoi(id[index+2:])
	return version
}

// ParseRoleOutputSchema reads the template's field contract. It accepts the
// shorthand used by the design document, where the schema maps each declared
// field to either a JSON Schema object or a compact type expression:
//
//	{"findings": {"type": "array", "items": {...}}, "open_questions": ["string"]}
//
// The compact expression is normalized into a regular JSON Schema object so
// runtime validation has one representation to read.
func ParseRoleOutputSchema(raw string) (map[string]any, error) {
	var fields map[string]any
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &fields); err != nil {
			return nil, err
		}
	} else {
		converted, err := convertDesignSchema(trimmed)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(converted), &fields); err != nil {
			return nil, err
		}
	}
	if fields == nil {
		return nil, errors.New("role template output schema must be a JSON object")
	}
	properties := make(map[string]any, len(fields))
	required := make([]string, 0, len(fields))
	for name, field := range fields {
		if strings.TrimSpace(name) == "" {
			return nil, errors.New("role template output schema has an empty field name")
		}
		normalized, err := normalizeOutputFieldSchema(field)
		if err != nil {
			return nil, fmt.Errorf("output field %q: %w", name, err)
		}
		properties[name] = normalized
		required = append(required, name)
	}
	slices.Sort(required)
	return map[string]any{
		"type":       "object",
		"properties": properties,
		"required":   required,
	}, nil
}

// convertDesignSchema turns the compact design syntax into JSON. The input
// is deliberately not a YAML parser: it only accepts the documented shape of
// field names mapped to a type or to a bracketed property list.
func convertDesignSchema(raw string) (string, error) {
	var out strings.Builder
	out.WriteByte('{')
	firstField := true
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	for index := 0; index < len(lines); index++ {
		line := strings.TrimSpace(lines[index])
		if line == "" || line == "{" || line == "}" {
			continue
		}
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(strings.Trim(name, `"'`))
		rest = strings.TrimSpace(strings.TrimSuffix(rest, ","))
		if name == "" {
			return "", errors.New("empty design schema field")
		}
		if !firstField {
			out.WriteByte(',')
		}
		firstField = false
		encodedName, _ := json.Marshal(name)
		out.Write(encodedName)
		out.WriteByte(':')
		switch {
		case strings.HasPrefix(rest, "["):
			value, err := designSchemaArray(rest)
			if err != nil {
				return "", err
			}
			out.WriteString(value)
		case rest == "":
			// A field with a nested block on the following lines, such as
			// findings:
			//   claim: string
			//   evidence: string
			var block []string
			for index+1 < len(lines) && (strings.HasPrefix(strings.TrimSpace(lines[index+1]), " ") ||
				strings.HasPrefix(strings.TrimSpace(lines[index+1]), "-")) {
				index++
				block = append(block, strings.TrimSpace(lines[index]))
			}
			if len(block) == 0 {
				return "", fmt.Errorf("design schema field %q is empty", name)
			}
			if len(block) == 1 && strings.HasPrefix(strings.TrimSpace(block[0]), "-") {
				item := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(block[0]), "-"))
				value, err := designSchemaArray("[" + item + "]")
				if err != nil {
					return "", err
				}
				out.WriteString(value)
				continue
			}
			value, err := convertDesignSchema(strings.Join(block, "\n"))
			if err != nil {
				return "", err
			}
			out.WriteString(value)
		default:
			encoded, _ := json.Marshal(rest)
			out.Write(encoded)
		}
	}
	out.WriteByte('}')
	return out.String(), nil
}

func designSchemaArray(text string) (string, error) {
	if !strings.HasSuffix(strings.TrimSpace(text), "]") {
		return "", errors.New("design schema array is not closed")
	}
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(text), "["), "]"))
	if inner == "" {
		return "[]", nil
	}
	// [{ claim, evidence }] is the documented object shorthand.
	if strings.HasPrefix(inner, "{") && strings.HasSuffix(inner, "}") {
		inner = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(inner, "{"), "}"))
		var parts []string
		for _, part := range strings.Split(inner, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			name, _, ok := strings.Cut(part, ":")
			if ok {
				part = strings.TrimSpace(name)
			}
			encoded, _ := json.Marshal(part)
			parts = append(parts, string(encoded)+":\"string\"")
		}
		return "[{" + strings.Join(parts, ",") + "}]", nil
	}
	encoded, _ := json.Marshal(inner)
	return "[" + string(encoded) + "]", nil
}

func normalizeOutputFieldSchema(value any) (any, error) {
	switch field := value.(type) {
	case string:
		return map[string]any{"type": field}, nil
	case []any:
		if len(field) != 1 {
			return nil, errors.New("array shorthand needs exactly one item type")
		}
		items, err := normalizeOutputFieldSchema(field[0])
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": "array", "items": items}, nil
	case map[string]any:
		if len(field) == 0 {
			return nil, errors.New("field schema must not be empty")
		}
		if _, ok := field["type"]; !ok {
			// A map of child names is the documented object shorthand:
			// findings: [{ claim, evidence, severity, confidence }]
			properties := make(map[string]any, len(field))
			required := make([]string, 0, len(field))
			for name, child := range field {
				normalized, err := normalizeOutputFieldSchema(child)
				if err != nil {
					return nil, fmt.Errorf("field %q: %w", name, err)
				}
				properties[name] = normalized
				required = append(required, name)
			}
			slices.Sort(required)
			return map[string]any{"type": "object", "properties": properties, "required": required}, nil
		}
		if items, ok := field["items"]; ok {
			normalized, err := normalizeOutputFieldSchema(items)
			if err != nil {
				return nil, fmt.Errorf("items: %w", err)
			}
			field = maps.Clone(field)
			field["items"] = normalized
		}
		if properties, ok := field["properties"].(map[string]any); ok {
			next := make(map[string]any, len(properties))
			for name, child := range properties {
				normalized, err := normalizeOutputFieldSchema(child)
				if err != nil {
					return nil, fmt.Errorf("property %q: %w", name, err)
				}
				next[name] = normalized
			}
			field = maps.Clone(field)
			field["properties"] = next
		}
		return field, nil
	default:
		return nil, errors.New("field schema must be a type name, an array shorthand, or an object")
	}
}

// CanTransitionRoleStatus reports whether a template may move between two
// lifecycle states. Draft is reviewable, active is schedulable, deprecated
// stops new work, and archived is terminal.
func CanTransitionRoleStatus(from, to string) bool {
	if from == "" {
		from = "draft"
	}
	if to == "" {
		return false
	}
	switch from {
	case "draft":
		return to == "draft" || to == "active"
	case "active":
		return to == "active" || to == "deprecated" || to == "archived"
	case "deprecated":
		return to == "deprecated" || to == "archived" || to == "active"
	case "archived":
		return to == "archived"
	default:
		return false
	}
}

// ExportRoleTemplates writes only role definitions, never Agent registrations
// or seat overrides.
func (p Prefs) ExportRoleTemplates() ([]byte, error) {
	templates := maps.Clone(p.RoleTemplates)
	if templates == nil {
		templates = map[string]RoleTemplate{}
	}
	for id, template := range templates {
		if err := template.Validate(); err != nil {
			return nil, fmt.Errorf("role template %q: %w", id, err)
		}
	}
	raw, err := json.MarshalIndent(struct {
		Version   int                     `json:"version"`
		Templates map[string]RoleTemplate `json:"templates"`
	}{1, templates}, "", "  ")
	if err == nil && len(raw)+1 > MaxRoleTemplateBytes {
		return nil, errors.New("role templates are too large")
	}
	return append(raw, '\n'), err
}

// ImportRoleTemplates validates the whole file before replacing the stored
// template map. Re-importing the same template is harmless; a conflicting
// version is rejected instead of silently rewriting history.
func (p *Prefs) ImportRoleTemplates(raw []byte) error {
	if len(raw) > MaxRoleTemplateBytes {
		return errors.New("role templates are too large")
	}
	if !utf8.Valid(raw) {
		return errors.New("role templates must be UTF-8 JSON")
	}
	var bundle struct {
		Version   int                     `json:"version"`
		Templates map[string]RoleTemplate `json:"templates"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bundle); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("role templates must contain one JSON object")
	}
	if bundle.Version != 1 || bundle.Templates == nil {
		return errors.New("unsupported or empty role template bundle")
	}
	if len(bundle.Templates) > MaxRoleTemplates {
		return fmt.Errorf("at most %d role templates may be installed", MaxRoleTemplates)
	}
	merged := maps.Clone(p.RoleTemplates)
	if merged == nil {
		merged = map[string]RoleTemplate{}
	}
	for id, template := range bundle.Templates {
		if id != template.ID {
			return fmt.Errorf("role template key %q does not match its ID", id)
		}
		if err := template.Validate(); err != nil {
			return fmt.Errorf("role template %q: %w", id, err)
		}
		if current, exists := merged[id]; exists {
			if current.Version != template.Version {
				return fmt.Errorf("role template %q already has version %d", id, current.Version)
			}
			if reflect.DeepEqual(current, template) {
				continue
			}
		}
		if current, exists := merged[id]; exists && !CanTransitionRoleStatus(current.Status, template.Status) {
			return fmt.Errorf("role template %q cannot move from %s to %s", id, current.Status, template.Status)
		}
		merged[id] = template
	}
	p.RoleTemplates = merged
	return nil
}

// RoleTemplateDefinitions returns installed templates in a stable ID order.
func (p Prefs) RoleTemplateDefinitions() []RoleTemplate {
	ids := slices.Sorted(maps.Keys(p.RoleTemplates))
	out := make([]RoleTemplate, 0, len(ids))
	for _, id := range ids {
		out = append(out, p.RoleTemplates[id])
	}
	return out
}

func decodeRoleTemplates(raw []byte) (map[string]RoleTemplate, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("role templates must be UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var templates map[string]RoleTemplate
	if err := decoder.Decode(&templates); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("role templates must contain one JSON object")
	}
	if len(templates) > MaxRoleTemplates {
		return nil, fmt.Errorf("at most %d role templates may be installed", MaxRoleTemplates)
	}
	for id, template := range templates {
		if id != template.ID {
			return nil, fmt.Errorf("role template key %q does not match its ID", id)
		}
		if err := template.Validate(); err != nil {
			return nil, fmt.Errorf("role template %q: %w", id, err)
		}
	}
	return templates, nil
}
