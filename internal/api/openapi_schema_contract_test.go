package api

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestOpenAPIAllOfDoesNotExtendClosedObjectSchemas(t *testing.T) {
	t.Parallel()

	root := loadOpenAPINode(t, filepath.Join(repositoryRoot(t), "docs", "openapi.yaml"))

	violations := openAPIClosedAllOfViolations(t, root)
	if len(violations) > 0 {
		t.Fatalf("OpenAPI allOf must not extend schemas closed by additionalProperties:false; flatten the schema or close it only at the final object:\n%s", strings.Join(violations, "\n"))
	}
}

func TestOpenAPIClosedAllOfGuardCoversInlinePathSchemasAndNestedRefs(t *testing.T) {
	t.Parallel()

	root := parseOpenAPINode(t, `
openapi: 3.1.0
info:
  title: guard fixture
  version: 0.0.0
paths:
  /api/example:
    get:
      responses:
        "200":
          content:
            application/json:
              schema:
                allOf:
                  - $ref: "#/components/schemas/ClosedBase"
                  - $ref: "#/components/schemas/NestedExtension"
  /api/indirect:
    get:
      responses:
        "200":
          content:
            application/json:
              schema:
                allOf:
                  - $ref: "#/components/schemas/IndirectClosedBase"
                  - type: object
                    properties:
                      indirectExtra:
                        type: string
  /api/ref-sibling:
    get:
      responses:
        "200":
          content:
            application/json:
              schema:
                allOf:
                  - $ref: "#/components/schemas/ClosedBase"
                    properties:
                      siblingExtra:
                        type: string
                  - type: object
                    properties:
                      siblingBranchExtra:
                        type: string
  /api/direct-ref-sibling:
    get:
      responses:
        "200":
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ClosedBase"
                required:
                  - directSiblingExtra
                properties:
                  directSiblingExtra:
                    type: string
components:
  schemas:
    ClosedBase:
      type: object
      additionalProperties: false
      properties:
        base:
          type: string
    NestedExtension:
      allOf:
        - type: object
          properties:
            extra:
              type: string
    IndirectClosedBase:
      allOf:
        - $ref: "#/components/schemas/ClosedBase"
`)

	violations := openAPIClosedAllOfViolations(t, root)
	if len(violations) == 0 {
		t.Fatal("closed allOf guard missed an inline path schema extended through a nested $ref")
	}
	foundPathViolation := false
	foundNestedProperty := false
	foundIndirectViolation := false
	foundIndirectProperty := false
	foundRefSiblingViolation := false
	foundRefSiblingProperty := false
	foundDirectRefSiblingViolation := false
	foundDirectRefSiblingProperty := false
	for _, violation := range violations {
		if strings.Contains(violation, "/paths//api/example") {
			foundPathViolation = true
		}
		if strings.Contains(violation, `"extra"`) {
			foundNestedProperty = true
		}
		if strings.Contains(violation, "/paths//api/indirect") {
			foundIndirectViolation = true
		}
		if strings.Contains(violation, `"indirectExtra"`) {
			foundIndirectProperty = true
		}
		if strings.Contains(violation, "/paths//api/ref-sibling") {
			foundRefSiblingViolation = true
		}
		if strings.Contains(violation, `"siblingExtra"`) || strings.Contains(violation, `"siblingBranchExtra"`) {
			foundRefSiblingProperty = true
		}
		if strings.Contains(violation, "/paths//api/direct-ref-sibling") {
			foundDirectRefSiblingViolation = true
		}
		if strings.Contains(violation, `"directSiblingExtra"`) {
			foundDirectRefSiblingProperty = true
		}
	}
	if !foundPathViolation || !foundNestedProperty || !foundIndirectViolation || !foundIndirectProperty || !foundRefSiblingViolation || !foundRefSiblingProperty || !foundDirectRefSiblingViolation || !foundDirectRefSiblingProperty {
		t.Fatalf("closed allOf guard violations did not prove inline-path, nested-property, indirect-closed-schema, $ref-sibling, and direct-$ref-sibling coverage: %s", strings.Join(violations, "\n"))
	}
}

func TestOpenAPISessionGrantPayloadsMatchPrincipalPlusSessionToken(t *testing.T) {
	t.Parallel()

	root := loadOpenAPINode(t, filepath.Join(repositoryRoot(t), "docs", "openapi.yaml"))
	schemas := openAPIComponentSchemas(t, root)
	principal := schemas["AuthPrincipalPayload"]
	if principal == nil {
		t.Fatal("OpenAPI document must define AuthPrincipalPayload")
	}

	principalProperties := yamlMappingValue(principal, "properties")
	for _, schemaName := range []string{
		"BootstrapAdminPayload",
		"RecoverySessionPayload",
		"OidcCallbackPayload",
		"RefreshSessionPayload",
		"RedeemInvitationPayload",
	} {
		schemaName := schemaName
		t.Run(schemaName, func(t *testing.T) {
			t.Parallel()

			payload := schemas[schemaName]
			if payload == nil {
				t.Fatalf("OpenAPI document must define %s", schemaName)
			}

			wantRequired := yamlStringSet(yamlMappingValue(principal, "required"))
			wantRequired["sessionToken"] = struct{}{}
			gotRequired := yamlStringSet(yamlMappingValue(payload, "required"))
			if diff := stringSetSymmetricDifference(gotRequired, wantRequired); len(diff) > 0 {
				t.Fatalf("%s required fields must equal AuthPrincipalPayload plus sessionToken; diff: %s", schemaName, strings.Join(diff, ", "))
			}

			wantProperties := openAPIObjectProperties(principal)
			wantProperties["sessionToken"] = struct{}{}
			gotProperties := openAPIObjectProperties(payload)
			if diff := stringSetSymmetricDifference(gotProperties, wantProperties); len(diff) > 0 {
				t.Fatalf("%s properties must equal AuthPrincipalPayload plus sessionToken; diff: %s", schemaName, strings.Join(diff, ", "))
			}

			payloadProperties := yamlMappingValue(payload, "properties")
			for prop := range openAPIObjectProperties(principal) {
				if got, want := yamlNodeCanonicalString(yamlMappingValue(payloadProperties, prop)), yamlNodeCanonicalString(yamlMappingValue(principalProperties, prop)); got != want {
					t.Fatalf("%s property %q must match AuthPrincipalPayload: got %s, want %s", schemaName, prop, got, want)
				}
			}
			sessionToken := yamlMappingValue(payloadProperties, "sessionToken")
			if got := yamlScalarValue(yamlMappingValue(sessionToken, "type")); got != "string" {
				t.Fatalf("%s.sessionToken type = %q, want string", schemaName, got)
			}
		})
	}
}

type openAPIObjectSchemaInfo struct {
	closed bool
	props  map[string]struct{}
}

type openAPIClosedObjectConstraint struct {
	path  string
	props map[string]struct{}
}

func openAPIClosedAllOfViolations(t *testing.T, root *yaml.Node) []string {
	t.Helper()

	schemas := openAPIComponentSchemas(t, root)

	var violations []string
	walkOpenAPISchemaNode(schemas, "#", root, &violations)
	sort.Strings(violations)
	return violations
}

func loadOpenAPINode(t *testing.T, path string) *yaml.Node {
	t.Helper()

	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return parseOpenAPINode(t, string(source))
}

func parseOpenAPINode(t *testing.T, source string) *yaml.Node {
	t.Helper()

	var root yaml.Node
	if err := yaml.Unmarshal([]byte(source), &root); err != nil {
		t.Fatalf("parse OpenAPI YAML: %v", err)
	}
	if len(root.Content) != 1 {
		t.Fatal("OpenAPI YAML must contain one document")
	}
	return root.Content[0]
}

func openAPIComponentSchemas(t *testing.T, root *yaml.Node) map[string]*yaml.Node {
	t.Helper()

	components := yamlMappingValue(root, "components")
	if components == nil {
		t.Fatal("OpenAPI document must define components")
	}
	schemasNode := yamlMappingValue(components, "schemas")
	if schemasNode == nil || schemasNode.Kind != yaml.MappingNode {
		t.Fatal("OpenAPI document must define components.schemas")
	}
	schemas := make(map[string]*yaml.Node)
	for i := 0; i+1 < len(schemasNode.Content); i += 2 {
		schemas[schemasNode.Content[i].Value] = schemasNode.Content[i+1]
	}
	return schemas
}

func walkOpenAPISchemaNode(schemas map[string]*yaml.Node, path string, node *yaml.Node, violations *[]string) {
	switch node.Kind {
	case yaml.MappingNode:
		assertOpenAPISchemaDoesNotExtendClosedObjects(schemas, path, node, violations)
		for i := 1; i < len(node.Content); i += 2 {
			walkOpenAPISchemaNode(schemas, path+"/"+node.Content[i-1].Value, node.Content[i], violations)
		}
	case yaml.SequenceNode:
		for i, item := range node.Content {
			walkOpenAPISchemaNode(schemas, fmt.Sprintf("%s/%d", path, i), item, violations)
		}
	}
}

func assertOpenAPISchemaDoesNotExtendClosedObjects(schemas map[string]*yaml.Node, path string, node *yaml.Node, violations *[]string) {
	allOf := yamlMappingValue(node, "allOf")
	if allOf != nil && allOf.Kind != yaml.SequenceNode {
		*violations = append(*violations, fmt.Sprintf("%s line %d: allOf must be a sequence", path, allOf.Line))
		return
	}

	allProps := openAPIEffectiveObjectProperties(schemas, node, nil)
	closedConstraints := openAPIClosedObjectConstraints(schemas, node, path, nil)
	for _, constraint := range closedConstraints {
		for prop := range allProps {
			if _, ok := constraint.props[prop]; ok {
				continue
			}
			*violations = append(*violations, fmt.Sprintf("%s: closed object schema does not allow property %q declared by the composed schema", constraint.path, prop))
		}
	}
}

func openAPIEffectiveObjectProperties(schemas map[string]*yaml.Node, node *yaml.Node, seen map[string]bool) map[string]struct{} {
	props := make(map[string]struct{})
	resolved, _, ref := resolveOpenAPISchemaRef(schemas, node)
	if ref != "" && !seen[ref] {
		for prop := range openAPIEffectiveObjectProperties(schemas, resolved, withOpenAPISeenRef(seen, ref)) {
			props[prop] = struct{}{}
		}
	}

	for prop := range openAPIObjectPropertyAndRequiredNames(node) {
		props[prop] = struct{}{}
	}
	allOf := yamlMappingValue(node, "allOf")
	if allOf == nil || allOf.Kind != yaml.SequenceNode {
		return props
	}
	for _, branch := range allOf.Content {
		for prop := range openAPIEffectiveObjectProperties(schemas, branch, seen) {
			props[prop] = struct{}{}
		}
	}
	return props
}

func openAPIClosedObjectConstraints(schemas map[string]*yaml.Node, node *yaml.Node, path string, seen map[string]bool) []openAPIClosedObjectConstraint {
	resolved, label, ref := resolveOpenAPISchemaRef(schemas, node)
	var constraints []openAPIClosedObjectConstraint
	if ref != "" && !seen[ref] {
		constraints = append(
			constraints,
			openAPIClosedObjectConstraints(schemas, resolved, path+" "+label, withOpenAPISeenRef(seen, ref))...,
		)
	}

	if info := openAPIDirectObjectSchemaInfoFor(node); info.closed {
		constraints = append(constraints, openAPIClosedObjectConstraint{
			path:  fmt.Sprintf("%s line %d", path, node.Line),
			props: info.props,
		})
	}
	allOf := yamlMappingValue(node, "allOf")
	if allOf == nil || allOf.Kind != yaml.SequenceNode {
		return constraints
	}
	for i, branch := range allOf.Content {
		constraints = append(
			constraints,
			openAPIClosedObjectConstraints(schemas, branch, fmt.Sprintf("%s/allOf/%d", path, i), seen)...,
		)
	}
	return constraints
}

func withOpenAPISeenRef(seen map[string]bool, ref string) map[string]bool {
	next := make(map[string]bool, len(seen)+1)
	for key, value := range seen {
		next[key] = value
	}
	next[ref] = true
	return next
}

func resolveOpenAPISchemaRef(schemas map[string]*yaml.Node, node *yaml.Node) (*yaml.Node, string, string) {
	ref := yamlScalarValue(yamlMappingValue(node, "$ref"))
	const prefix = "#/components/schemas/"
	if ref == "" {
		return node, fmt.Sprintf("(line %d)", node.Line), ""
	}
	if !strings.HasPrefix(ref, prefix) {
		return node, fmt.Sprintf("(%s line %d)", ref, node.Line), ""
	}
	name := strings.TrimPrefix(ref, prefix)
	if schema := schemas[name]; schema != nil {
		return schema, "(" + ref + ")", ref
	}
	return node, fmt.Sprintf("(%s line %d unresolved)", ref, node.Line), ""
}

func openAPIDirectObjectSchemaInfoFor(node *yaml.Node) openAPIObjectSchemaInfo {
	return openAPIObjectSchemaInfo{
		closed: openAPIAdditionalPropertiesFalse(node) && openAPIIsObjectLikeSchema(node),
		props:  openAPIObjectProperties(node),
	}
}

func openAPIIsObjectLikeSchema(node *yaml.Node) bool {
	return yamlScalarValue(yamlMappingValue(node, "type")) == "object" ||
		yamlMappingValue(node, "properties") != nil ||
		yamlMappingValue(node, "additionalProperties") != nil
}

func openAPIAdditionalPropertiesFalse(node *yaml.Node) bool {
	additionalProperties := yamlMappingValue(node, "additionalProperties")
	return additionalProperties != nil &&
		additionalProperties.Kind == yaml.ScalarNode &&
		additionalProperties.Value == "false"
}

func openAPIObjectProperties(node *yaml.Node) map[string]struct{} {
	props := make(map[string]struct{})
	properties := yamlMappingValue(node, "properties")
	if properties == nil || properties.Kind != yaml.MappingNode {
		return props
	}
	for i := 0; i+1 < len(properties.Content); i += 2 {
		props[properties.Content[i].Value] = struct{}{}
	}
	return props
}

func openAPIObjectPropertyAndRequiredNames(node *yaml.Node) map[string]struct{} {
	props := openAPIObjectProperties(node)
	for required := range yamlStringSet(yamlMappingValue(node, "required")) {
		props[required] = struct{}{}
	}
	return props
}

func yamlMappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func yamlScalarValue(node *yaml.Node) string {
	if node == nil || node.Kind != yaml.ScalarNode {
		return ""
	}
	return node.Value
}

func yamlStringSet(node *yaml.Node) map[string]struct{} {
	set := make(map[string]struct{})
	if node == nil || node.Kind != yaml.SequenceNode {
		return set
	}
	for _, item := range node.Content {
		if item.Kind == yaml.ScalarNode {
			set[item.Value] = struct{}{}
		}
	}
	return set
}

func stringSetSymmetricDifference(got, want map[string]struct{}) []string {
	var diff []string
	for value := range got {
		if _, ok := want[value]; !ok {
			diff = append(diff, "+"+value)
		}
	}
	for value := range want {
		if _, ok := got[value]; !ok {
			diff = append(diff, "-"+value)
		}
	}
	sort.Strings(diff)
	return diff
}

func yamlNodeCanonicalString(node *yaml.Node) string {
	if node == nil {
		return "<nil>"
	}
	switch node.Kind {
	case yaml.MappingNode:
		parts := make([]string, 0, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			parts = append(parts, node.Content[i].Value+":"+yamlNodeCanonicalString(node.Content[i+1]))
		}
		sort.Strings(parts)
		return "{" + strings.Join(parts, ",") + "}"
	case yaml.SequenceNode:
		parts := make([]string, 0, len(node.Content))
		for _, item := range node.Content {
			parts = append(parts, yamlNodeCanonicalString(item))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case yaml.ScalarNode:
		return node.Value
	default:
		return fmt.Sprintf("<kind:%d>", node.Kind)
	}
}

// TestOpenAPIServerInfoSchemasStayOpen keeps the discovery document readable
// across API versions. Every client version reads /api/server-info, and the
// versioning policy lets a server add response fields without bumping
// apiVersion, so these schemas must not be closed by additionalProperties:false.
func TestOpenAPIServerInfoSchemasStayOpen(t *testing.T) {
	t.Parallel()

	schemas := openAPIComponentSchemas(t, loadOpenAPINode(t, filepath.Join(repositoryRoot(t), "docs", "openapi.yaml")))
	for _, name := range []string{"ServerInfoResponse", "ServerInfoPayload", "ServerInfoAuth"} {
		schema, ok := schemas[name]
		if !ok {
			t.Errorf("components.schemas.%s is missing", name)
			continue
		}
		if openAPIAdditionalPropertiesFalse(schema) {
			t.Errorf("components.schemas.%s sets additionalProperties: false; the discovery document must accept fields a newer server adds", name)
		}
	}
}
