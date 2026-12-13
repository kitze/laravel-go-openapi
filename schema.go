package openapi

import "slices"

// Schema represents a JSON Schema 2020-12 / OpenAPI 3.1 schema object.
type Schema struct {
	// Type may be a string ("string", "object") or []string (["string", "null"]).
	Type                 any                `json:"type,omitempty"`
	Format               string             `json:"format,omitempty"`
	Title                string             `json:"title,omitempty"`
	Description          string             `json:"description,omitempty"`
	Enum                 []any              `json:"enum,omitempty"`
	Default              any                `json:"default,omitempty"`
	Example              any                `json:"example,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	AdditionalProperties *Schema            `json:"additionalProperties,omitempty"`
	Ref                  string             `json:"$ref,omitempty"`
	AnyOf                []*Schema          `json:"anyOf,omitempty"`
	OneOf                []*Schema          `json:"oneOf,omitempty"`
	AllOf                []*Schema          `json:"allOf,omitempty"`
	Minimum              *float64           `json:"minimum,omitempty"`
	Maximum              *float64           `json:"maximum,omitempty"`
	MinLength            *int               `json:"minLength,omitempty"`
	MaxLength            *int               `json:"maxLength,omitempty"`
	Pattern              string             `json:"pattern,omitempty"`
}

// StringSchema builds {"type": "string"}.
func StringSchema() *Schema {
	return &Schema{Type: "string"}
}

// StringFormatSchema builds {"type": "string", "format": format} (e.g. "uuid", "email", "date-time").
func StringFormatSchema(format string) *Schema {
	return &Schema{Type: "string", Format: format}
}

// IntegerSchema builds {"type": "integer"}.
func IntegerSchema() *Schema {
	return &Schema{Type: "integer"}
}

// IntegerFormatSchema builds {"type": "integer", "format": format} (e.g. "int32", "int64").
func IntegerFormatSchema(format string) *Schema {
	return &Schema{Type: "integer", Format: format}
}

// NumberSchema builds {"type": "number"}.
func NumberSchema() *Schema {
	return &Schema{Type: "number"}
}

// BooleanSchema builds {"type": "boolean"}.
func BooleanSchema() *Schema {
	return &Schema{Type: "boolean"}
}

// NullSchema builds {"type": "null"}.
func NullSchema() *Schema {
	return &Schema{Type: "null"}
}

// ArraySchema builds {"type": "array", "items": items}.
func ArraySchema(items *Schema) *Schema {
	return &Schema{Type: "array", Items: items}
}

// RefSchema builds {"$ref": refPath} (e.g. "#/components/schemas/User").
func RefSchema(refPath string) *Schema {
	return &Schema{Ref: refPath}
}

// SchemaRef builds {"$ref": "#/components/schemas/<name>"}.
func SchemaRef(name string) *Schema {
	return RefSchema("#/components/schemas/" + name)
}

// EnumStringsSchema builds {"type": "string", "enum": [...]}.
func EnumStringsSchema(values ...string) *Schema {
	items := make([]any, len(values))
	for i, v := range values {
		items[i] = v
	}
	return &Schema{Type: "string", Enum: items}
}

// ObjectSchema builds an object schema with properties and optional required field names.
func ObjectSchema(properties map[string]*Schema, required ...string) *Schema {
	if properties == nil {
		properties = map[string]*Schema{}
	}
	s := &Schema{
		Type:       "object",
		Properties: properties,
	}
	if len(required) > 0 {
		s.Required = slices.Clone(required)
	}
	return s
}

// MapSchema builds {"type": "object", "additionalProperties": valueSchema}.
func MapSchema(valueSchema *Schema) *Schema {
	return &Schema{
		Type:                 "object",
		AdditionalProperties: valueSchema,
	}
}

// NullableSchema produces an OpenAPI 3.1 nullable schema:
//   - For simple typed schemas like {"type": "string"}, produces {"type": ["string", "null"]}.
//   - Idempotent if "null" is already present in the type array or anyOf.
//   - For $ref, enum, or combinator schemas (where modifying "type" alone would still
//     reject null), wraps in {"anyOf": [s, {"type": "null"}]}.
func NullableSchema(s *Schema) *Schema {
	if s == nil {
		return NullSchema()
	}
	cp := *s

	// Schemas with enum, $ref, or combinators cannot safely be made nullable by
	// adding "null" to "type" alone because those constraints evaluate independently.
	if len(cp.Enum) > 0 || cp.Ref != "" || len(cp.AnyOf) > 0 || len(cp.OneOf) > 0 || len(cp.AllOf) > 0 {
		if len(cp.AnyOf) > 0 && cp.Type == nil && cp.Ref == "" && len(cp.Enum) == 0 && len(cp.OneOf) == 0 && len(cp.AllOf) == 0 {
			for _, branch := range cp.AnyOf {
				if isNullOnlySchema(branch) {
					cp.AnyOf = slices.Clone(cp.AnyOf)
					return &cp
				}
			}
		}
		enumAllowsNull := len(cp.Enum) > 0 && slices.Contains(cp.Enum, any(nil))
		hasIndependentConstraint := cp.Ref != "" || len(cp.AnyOf) > 0 || len(cp.OneOf) > 0 || len(cp.AllOf) > 0
		if enumAllowsNull && !hasIndependentConstraint {
			// Enum already explicitly permits null and no other combinator/$ref rejects null;
			// still allow null in type if typed.
		} else {
			return &Schema{
				AnyOf: []*Schema{&cp, NullSchema()},
			}
		}
	}

	switch ty := cp.Type.(type) {
	case string:
		if ty != "" && ty != "null" {
			cp.Type = []string{ty, "null"}
		}
		return &cp
	case []string:
		out := slices.Clone(ty)
		if !slices.Contains(out, "null") {
			out = append(out, "null")
		}
		cp.Type = out
		return &cp
	case []any:
		out := make([]string, 0, len(ty)+1)
		hasNull := false
		for _, item := range ty {
			if str, ok := item.(string); ok {
				if str == "null" {
					hasNull = true
				}
				out = append(out, str)
			}
		}
		if !hasNull {
			out = append(out, "null")
		}
		cp.Type = out
		return &cp
	default:
		return &Schema{
			AnyOf: []*Schema{&cp, NullSchema()},
		}
	}
}

func isNullOnlySchema(s *Schema) bool {
	if s == nil {
		return false
	}
	ty, ok := s.Type.(string)
	return ok && ty == "null" && s.Ref == "" && len(s.Enum) == 0 && len(s.AnyOf) == 0 && len(s.OneOf) == 0 && len(s.AllOf) == 0
}

// WithDescription sets the schema description and returns s.
func (s *Schema) WithDescription(desc string) *Schema {
	s.Description = desc
	return s
}

// WithExample sets the schema example value and returns s.
func (s *Schema) WithExample(example any) *Schema {
	s.Example = example
	return s
}

// WithDefault sets the schema default value and returns s.
func (s *Schema) WithDefault(def any) *Schema {
	s.Default = def
	return s
}

// Nullable returns a nullable copy of s following OpenAPI 3.1 rules.
func (s *Schema) Nullable() *Schema {
	return NullableSchema(s)
}
