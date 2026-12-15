package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"text/template"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/settings"
)

// kindNames maps each Kind constant to its TypeScript discriminator. The
// TypeScript Kind union below MUST stay in lockstep with this table; the
// generator emits both the union and the per-entry "kind" field, so a
// drift here would surface immediately as a compile error in Phase 7
// consumers (SettingField, useSettingsSearch).
var kindNames = map[settings.Kind]string{
	settings.KindString:     "string",
	settings.KindBool:       "bool",
	settings.KindInt:        "int",
	settings.KindURL:        "url",
	settings.KindPath:       "path",
	settings.KindEnum:       "enum",
	settings.KindJSON:       "json",
	settings.KindDependency: "dependency",
	settings.KindRatio:      "ratio",
}

// kindTSOrder is the canonical order the Kind union literal is emitted
// in. Stable across runs so a Kind addition produces a predictable
// diff; new entries should be appended (never inserted).
var kindTSOrder = []string{
	"string",
	"bool",
	"int",
	"url",
	"path",
	"enum",
	"json",
	"dependency",
	"ratio",
}

// sensitivityNames maps each Sensitivity constant to its TypeScript
// camelCase discriminator. The runtime mirror uses the camelCase form
// because the rest of the frontend's enum-as-string types do.
var sensitivityNames = map[settings.Sensitivity]string{
	settings.SensPublic:       "public",
	settings.SensRedactInList: "redactInList",
	settings.SensSecret:       "secret",
}

// sensitivityTSOrder mirrors kindTSOrder: a stable, well-defined
// ordering so the generated union literal is byte-deterministic.
var sensitivityTSOrder = []string{
	"public",
	"redactInList",
	"secret",
}

// wizardSteps enumerates the values of config.WizardStep. Hardcoded
// here (rather than imported from internal/config) so this generator
// stays a leaf binary that doesn't pull the whole config package's
// transitive deps. A contract test in this package
// (TestWizardStepUnionMatchesConfig) asserts the two lists are
// byte-identical, so a step rename or addition fails fast at
// `go test ./cmd/generate-settings-registry/...`.
//
// The empty string "" is included as the first entry: a Setting that
// is NOT in the wizard reports WizardStep="" via the registry and the
// TS union must accept that.
var wizardSteps = []string{
	"",
	"welcome",
	"data_directory",
	"calibre",
	"import",
	"external_apis",
	"llm",
	"theme",
	"complete",
}

// tsSetting is the struct fed into the per-entry template. Splitting it
// out (rather than passing settings.Setting directly) gives us a place
// to pre-serialize the awkward fields — the `Default any` interface
// becomes a TS literal here, and Options become JSON-ready strings —
// so the template stays declarative and doesn't have to learn Go's
// type system.
type tsSetting struct {
	Key         string
	Kind        string
	Group       string
	Label       string
	Description string
	// DefaultLiteral is the TypeScript expression to splice in for the
	// `default` field. It is "null" when the upstream Setting has
	// Default==nil, otherwise the JSON-quoted canonical string form
	// produced by settings.FormatDefault. We always serialize as a
	// string (or null) regardless of Kind: the on-disk app_config table
	// stores everything as text, so a typed-by-Kind union here would
	// just push the parse boundary one frame deeper into the consumer
	// without buying anything.
	DefaultLiteral string
	Required       bool
	WizardStep     string
	// Options is the JSON-encoded TS array literal for KindEnum
	// entries; "[]" for everything else. Pre-serialized so the
	// template doesn't run a nested ranged template just to format an
	// empty case.
	Options     string
	Surfaced    bool
	Resetable   bool
	Sensitivity string
}

// templateData is the top-level context handed to the file template.
type templateData struct {
	KindUnion        string
	SensitivityUnion string
	WizardStepUnion  string
	Settings         []tsSetting
	Groups           []groupBlock
}

// groupBlock describes one entry in REGISTRY_BY_GROUP. Settings is the
// ordered slice of keys in the group (order: by Key, ascending). Stored
// as keys (not full settings) because the template emits a
// `REGISTRY_BY_KEY[<key>]` reference for each entry, keeping the file
// DRY.
type groupBlock struct {
	Group string
	Keys  []string
}

// Generate produces the byte-deterministic TypeScript module text for
// the supplied registry snapshot. Returns the rendered bytes (with a
// trailing newline) and any templating error.
//
// The input slice is copied and sorted by Key before rendering, so the
// caller does not need to pre-sort. Sensitive defaults — for entries
// with Sensitivity == SensSecret and a non-nil Default — are emitted
// the same way as any other default. The registry's own contract tests
// guarantee no SensSecret entry has a non-nil real-world default
// today; if that ever changes, the operator concern of "secrets
// leaked into a static asset" will have to be reckoned with at the
// registration site, not here.
func Generate(in []settings.Setting) ([]byte, error) {
	// Filter TestOnly entries before sorting: they are contract-test
	// fakes (dep.noop.* in particular) that MUST NOT surface to the
	// frontend. The Go side keeps them around so deps.Registry's
	// EnabledKey/ModeKey invariants stay satisfiable; the TS mirror
	// would expose them to operators via the Settings UI search and
	// reset flows. Drop them at the source.
	sorted := make([]settings.Setting, 0, len(in))
	for _, s := range in {
		if s.TestOnly {
			continue
		}
		sorted = append(sorted, s)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Key < sorted[j].Key })

	tsSettings := make([]tsSetting, 0, len(sorted))
	for _, s := range sorted {
		entry, err := toTSSetting(s)
		if err != nil {
			return nil, fmt.Errorf("setting %q: %w", s.Key, err)
		}
		tsSettings = append(tsSettings, entry)
	}

	groups := groupBlocks(sorted)

	data := templateData{
		KindUnion:        renderUnion(kindTSOrder),
		SensitivityUnion: renderUnion(sensitivityTSOrder),
		WizardStepUnion:  renderUnion(wizardSteps),
		Settings:         tsSettings,
		Groups:           groups,
	}

	var buf bytes.Buffer
	if err := fileTemplate.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("executing template: %w", err)
	}
	out := buf.Bytes()

	// Defense-in-depth against a future template edit that introduces
	// CRLF: text/template emits whatever it sees in the template
	// source, and editors on some platforms silently rewrite line
	// endings. Strip any \r so the byte-equality lint never trips on a
	// dev's editor settings.
	out = bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n"))
	out = bytes.ReplaceAll(out, []byte("\r"), []byte("\n"))

	// Ensure exactly one trailing newline. text/template will produce
	// one when the template ends with `\n`, but trimming-and-appending
	// is robust to template edits that accidentally drop or duplicate
	// it.
	out = bytes.TrimRight(out, "\n")
	out = append(out, '\n')

	return out, nil
}

// toTSSetting projects a single registry entry into the template-friendly
// tsSetting form. Returns an error when the entry's Default cannot be
// formatted (which the registry's validateRegistration should already
// have rejected at init() time, but this keeps the generator honest if
// it is ever invoked against a hand-built fixture that bypassed
// Register).
func toTSSetting(s settings.Setting) (tsSetting, error) {
	kindName, ok := kindNames[s.Kind]
	if !ok {
		return tsSetting{}, fmt.Errorf("unrecognized Kind %d (no TS mapping); add an entry to kindNames and the TS Kind union", int(s.Kind))
	}
	sensName, ok := sensitivityNames[s.Sensitivity]
	if !ok {
		return tsSetting{}, fmt.Errorf("unrecognized Sensitivity %d (no TS mapping); add an entry to sensitivityNames and the TS Sensitivity union", int(s.Sensitivity))
	}
	// Mirror validateRegistration's "KindEnum requires non-empty
	// Options" rule (nit #5). The registry already enforces it at
	// Register time, but a hand-built fixture that bypasses Register
	// (the same path toTSSetting tolerates for Default formatting)
	// should still get a loud failure rather than emit
	// `options: Object.freeze([])` for a KindEnum entry — which would
	// silently break the Settings UI <select>.
	if s.Kind == settings.KindEnum && len(s.Options) == 0 {
		return tsSetting{}, fmt.Errorf("enum setting %q has empty Options; enum settings require at least one EnumOption", s.Key)
	}

	defaultLit, err := defaultLiteral(s)
	if err != nil {
		return tsSetting{}, err
	}

	optionsLit, err := optionsLiteral(s.Options)
	if err != nil {
		return tsSetting{}, err
	}

	return tsSetting{
		Key:            s.Key,
		Kind:           kindName,
		Group:          s.Group,
		Label:          s.Label,
		Description:    s.Description,
		DefaultLiteral: defaultLit,
		Required:       s.Required,
		WizardStep:     s.WizardStep,
		Options:        optionsLit,
		Surfaced:       s.Surfaced,
		Resetable:      s.Resetable,
		Sensitivity:    sensName,
	}, nil
}

// defaultLiteral returns the TS literal for the `default` field. We
// always emit a JSON string (or null), regardless of Kind:
//
//   - The on-disk app_config table is text; the registry's "canonical
//     default" round-trips through settings.FormatDefault, which
//     produces a string for every Kind it supports.
//   - The Settings UI compares stored values (strings) to defaults
//     (strings) for "modified vs default" badges. Emitting a typed
//     union here would force the consumer to coerce on every read.
//
// Phase 7 consumers: the `default` field is a STRING form (or null),
// not a typed JS value. `value === "true"` for KindBool, `Number(value)`
// for KindInt, etc. — the JSON layer underneath stores text, and TS
// must parse the same way the Go layer wrote it.
//
// KindDependency Defaults: validateRegistration rejects a non-nil
// Default for a KindDependency entry at Register time, so this branch
// is belt-and-suspenders for hand-built fixtures that bypass Register.
// (The dep manager owns the live value; surfacing a hint default in
// TS would lie about its origin, which is why the rejection moved
// from "silently emit null" to "panic at Register" in Phase 5.)
func defaultLiteral(s settings.Setting) (string, error) {
	if s.Default == nil {
		return "null", nil
	}
	if s.Kind == settings.KindDependency {
		// Defense-in-depth for fixtures that bypassed Register's
		// validation. A live registration with a non-nil
		// KindDependency Default panics at Register time.
		return "null", nil
	}
	formatted, ok, err := settings.FormatDefault(s)
	if err != nil {
		// ErrKindNotResetable should be unreachable after the
		// KindDependency short-circuit above; treat it the same way
		// (emit null) so a future Kind that opts into that error path
		// degrades gracefully instead of breaking generation.
		if errors.Is(err, settings.ErrKindNotResetable) {
			return "null", nil
		}
		return "", fmt.Errorf("formatting Default: %w", err)
	}
	if !ok {
		return "null", nil
	}
	return jsonString(formatted), nil
}

// optionsLiteral returns the TS array-literal source for s.Options.
// Empty / nil options render as "[]" so KindBool / KindString entries
// don't need a conditional in the template. The output is a single-
// line JSON array of {value,label} objects; multi-line formatting in
// generated code wastes line count without aiding readability of an
// auto-generated file.
func optionsLiteral(opts []settings.EnumOption) (string, error) {
	if len(opts) == 0 {
		return "[]", nil
	}
	type tsOption struct {
		Value string `json:"value"`
		Label string `json:"label"`
	}
	out := make([]tsOption, 0, len(opts))
	for _, o := range opts {
		out = append(out, tsOption{Value: o.Value, Label: o.Label})
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("marshaling Options: %w", err)
	}
	return string(raw), nil
}

// jsonString returns the JSON-encoded form of s ready to splice into
// TS source as a string literal. We use json.Marshal so escaping (\\,
// \", \n, \uXXXX for control chars) matches what TS / JSON expect; a
// hand-rolled %q would produce Go-quoted output that diverges from
// TS string literals on subtle inputs (\\u in \uNNNN form, for
// instance, differs slightly between Go's %q and JSON).
//
// json.Marshal on a string only fails on invalid UTF-8 input. The
// registry's strings come from Go source literals (settings.Setting
// fields populated at init() time), and Go source is required to be
// valid UTF-8 by spec, so this is unreachable in practice. We panic
// rather than silently substituting `""` (per nit #4): a silent
// substitution would be caught by the byte-equality lint, but a
// crash is more honest about "this should never happen for valid
// UTF-8" — and gives a stack trace at the offending call site
// instead of forcing a bisect to find the corruption.
func jsonString(s string) string {
	raw, err := json.Marshal(s)
	if err != nil {
		panic(fmt.Errorf("generate-settings-registry: jsonString(%q): %w (input is not valid UTF-8; this is unreachable for Go-source-literal strings)", s, err))
	}
	return string(raw)
}

// groupBlocks returns the per-group sections for REGISTRY_BY_GROUP.
// Groups are sorted alphabetically; within each group, settings are in
// Key order (the input is already sorted by Key, so we rely on that).
// An empty Group string is preserved verbatim as "" — the registry's
// own validation does not require Group be set, and emitting null here
// would force the consumer to handle two cases.
func groupBlocks(sorted []settings.Setting) []groupBlock {
	byGroup := map[string][]string{}
	for _, s := range sorted {
		byGroup[s.Group] = append(byGroup[s.Group], s.Key)
	}
	groups := make([]string, 0, len(byGroup))
	for g := range byGroup {
		groups = append(groups, g)
	}
	sort.Strings(groups)

	out := make([]groupBlock, 0, len(groups))
	for _, g := range groups {
		out = append(out, groupBlock{Group: g, Keys: byGroup[g]})
	}
	return out
}

// renderUnion produces a TS union literal of double-quoted strings:
//
//	renderUnion([]string{"a","b"}) => `"a" | "b"`
//
// Entries are emitted in the supplied order — the caller is expected
// to pass a stable list. The empty string "" is rendered as `""`,
// which is a legal TS string literal.
func renderUnion(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = jsonString(v)
	}
	return strings.Join(parts, " | ")
}

// fileTemplate is the body template for the generated TS module. It is
// parsed once (rather than per-Generate call) so a syntax error in the
// template surfaces at package init() rather than lurking until the
// first generation in a fresh process. Funcs are registered before Parse
// so the template can invoke {{quote ...}} for JSON-safe string literal
// emission.
//
// Template indentation is 2 spaces — matches the rest of web/src/lib/.
//
// The template intentionally uses no `{{- -}}` whitespace trimming for
// the top-level header: the comment block is fixed-width and trimming
// would let an editor reflow accidentally produce different output on
// different platforms. Inner blocks (per-setting, per-group) DO use
// trimming, where the saved-newline noise actively hurts readability.
var fileTemplate = template.Must(template.New("settings-registry.ts").Funcs(template.FuncMap{
	"quote": jsonString,
}).Parse(fileTemplateSource))

// fileTemplateSource is the body of the generated TS module, with
// Go-template directives splicing in the per-snapshot data. See
// fileTemplate for parse details.
const fileTemplateSource = `// AUTO-GENERATED — do not edit by hand.
// Generated by: cmd/generate-settings-registry
// Source: settings.All() snapshot from internal/settings
// Regenerate via: make generate-settings-registry
// Linted by: scripts/lint-settings-registry-mirror.sh
//
// Design notes for Phase 7 consumers:
//
//   1. ` + "`default`" + ` is ` + "`string | null`" + `, NOT a typed JS value. The
//      on-disk app_config table is text; the Go layer writes
//      settings.FormatDefault output (` + "`\"true\"`" + `, ` + "`\"42\"`" + `, JSON-
//      stringified for KindJSON). Consumers MUST parse on read:
//
//        - KindBool:    ` + "`value === \"true\"`" + `
//        - KindInt:     ` + "`Number(value)`" + ` (or ` + "`Number.parseInt`" + `)
//        - KindEnum:    ` + "`value`" + ` is the option's stored ` + "`value`" + `
//        - KindJSON:    ` + "`JSON.parse(value)`" + `
//        - KindString / KindURL / KindPath: pass-through string
//
//      Why ` + "`string | null`" + ` and not ` + "`string | undefined`" + `? The JSON
//      transport layer between Go and TS uses null as the "no value"
//      sentinel (` + "`undefined`" + ` doesn't survive JSON.stringify), and
//      the equality check in the modified-vs-default badge compares
//      against null, not against a missing-field check.
//
//   2. ` + "`wizardStep`" + ` is ` + "`\"\"`" + ` for settings NOT in the wizard. Use
//      ` + "`inWizard(s)`" + ` (exported below) instead of comparing to ` + "`\"\"`" + `
//      directly so consumers don't accidentally treat "not present"
//      and "explicitly empty" as the same case at a future date.
//
//   3. KindDependency entries always carry ` + "`default: null`" + ` regardless
//      of what the Go registration declared. The dependency manager
//      (deps.Manager.SettingKeys, Phase 3) owns the live value; the
//      Go-side registry rejects a non-nil Default at Register time
//      (validateRegistration in internal/settings/validate.go).

export type Sensitivity = {{.SensitivityUnion}};
export type Kind = {{.KindUnion}};
export type WizardStep = {{.WizardStepUnion}};

export interface EnumOption {
  readonly value: string;
  readonly label: string;
}

export interface Setting {
  readonly key: string;
  readonly kind: Kind;
  readonly group: string;
  readonly label: string;
  readonly description: string;
  // null when the registry declares no default; otherwise the canonical
  // string form (settings.FormatDefault output). The on-disk
  // app_config table is text, so the runtime layer compares stored
  // values to this field as strings. See the file-level design notes
  // for the per-Kind parsing rules.
  readonly default: string | null;
  readonly required: boolean;
  readonly wizardStep: WizardStep;
  readonly options: ReadonlyArray<EnumOption>;
  readonly surfaced: boolean;
  readonly resetable: boolean;
  readonly sensitivity: Sensitivity;
}

// inWizard reports whether s is rendered in the setup wizard. Settings
// not in the wizard report wizardStep === "" (the empty-string sentinel,
// which is a legal WizardStep). Use this helper rather than comparing
// to "" directly so consumers don't conflate "no wizard step" with
// "explicitly empty" at a future date.
export const inWizard = (s: Setting): boolean => s.wizardStep !== "";

// Registry entries are sorted by key for stable diffs.
export const REGISTRY: ReadonlyArray<Setting> = Object.freeze([
{{- range .Settings}}
  Object.freeze({
    key: {{quote .Key}},
    kind: {{quote .Kind}},
    group: {{quote .Group}},
    label: {{quote .Label}},
    description: {{quote .Description}},
    default: {{.DefaultLiteral}},
    required: {{.Required}},
    wizardStep: {{quote .WizardStep}},
    options: Object.freeze({{.Options}}),
    surfaced: {{.Surfaced}},
    resetable: {{.Resetable}},
    sensitivity: {{quote .Sensitivity}},
  }),
{{- end}}
]);

// Fast lookup map. Frozen.
export const REGISTRY_BY_KEY: Readonly<Record<string, Setting>> = Object.freeze(
  Object.fromEntries(REGISTRY.map((s) => [s.key, s])),
);

// Per-group helper for the Settings UI. Group order is alphabetical;
// settings within a group are in key order (matches REGISTRY).
export const REGISTRY_BY_GROUP: ReadonlyArray<{
  readonly group: string;
  readonly settings: ReadonlyArray<Setting>;
}> = Object.freeze([
{{- range .Groups}}
  Object.freeze({
    group: {{quote .Group}},
    settings: Object.freeze([
{{- range .Keys}}
      REGISTRY_BY_KEY[{{quote .}}],
{{- end}}
    ]),
  }),
{{- end}}
]);
`
