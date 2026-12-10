package apidoc

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/swaggest/jsonschema-go"
	"github.com/swaggest/openapi-go"

	"github.com/example/siakad-backend/pkg/validator"
)

type SchemaNamer interface {
	SchemaName() string
}

var schemaNamerType = reflect.TypeOf((*SchemaNamer)(nil)).Elem()

func defName(t reflect.Type, def string) string {
	if t.Implements(schemaNamerType) {
		return reflect.Zero(t).Interface().(SchemaNamer).SchemaName()
	}
	name := t.Name()
	if i := strings.Index(name, "["); i >= 0 && strings.HasPrefix(name, "Page[") {
		if t.Kind() == reflect.Struct {
			if f, ok := t.FieldByName("Items"); ok && f.Type.Kind() == reflect.Slice {
				return strings.TrimSuffix(defName(f.Type.Elem(), ""), "Summary") + "Page"
			}
		}
	}
	if name == "" {
		return def
	}
	return name
}

var jsonName = regexp.MustCompile(`^[^,]*`)

func applyFieldRules(p jsonschema.InterceptPropParams) error {
	if !p.Processed || p.PropertySchema == nil || p.ParentSchema == nil {
		return nil
	}
	name := jsonName.FindString(p.Field.Tag.Get("json"))
	if name == "" || name == "-" {
		return nil
	}
	isResponse, isBody := false, true
	if oc, ok := openapi.OperationCtx(p.Context); ok {
		isResponse = oc.IsProcessingResponse()
		isBody = isResponse || oc.ProcessingIn() == openapi.InBody
	}
	s := p.PropertySchema
	ft := p.Field.Type
	isPtr := ft.Kind() == reflect.Pointer
	kind := ft.Kind()
	if isPtr {
		kind = ft.Elem().Kind()
	}
	validateTag := p.Field.Tag.Get("validate")
	required := applyValidate(s, kind, validateTag)

	if !isBody {
		return nil
	}
	jsonTag := p.Field.Tag.Get("json")
	if isResponse {
		required = !strings.Contains(jsonTag, "omitempty")
	} else if !isPtr && !strings.Contains(validateTag, "omitempty") && !strings.Contains(jsonTag, "omitempty") {
		required = true
	}
	requiredPtr := !isResponse && isPtr && strings.Contains(validateTag, "required")
	omitted := isResponse && strings.Contains(jsonTag, "omitempty")
	if ft.Kind() == reflect.Slice || requiredPtr || omitted {
		dropNull(s)
	}
	if isPtr && !requiredPtr && !omitted && s.Ref != nil {
		ref := *s.Ref
		s.Ref = nil
		s.AllOf = []jsonschema.SchemaOrBool{{TypeObject: &jsonschema.Schema{Ref: &ref}}}
		s.Type = (&jsonschema.Type{}).WithSimpleTypes(jsonschema.Null)
	}
	if (name == "id" || strings.HasSuffix(name, "Id")) && kind == reflect.String && s.Format == nil && s.Ref == nil {
		s.WithFormat("uuid")
	}
	if required {
		p.ParentSchema.Required = append(p.ParentSchema.Required, name)
	}
	return nil
}

func applyValidate(s *jsonschema.Schema, kind reflect.Kind, tag string) (required bool) {
	if tag == "" {
		return false
	}
	for _, rule := range strings.Split(tag, ",") {
		key, val, _ := strings.Cut(rule, "=")
		n, _ := strconv.ParseFloat(val, 64)
		switch key {
		case "dive":
			return required
		case "required":
			required = true
		case "max", "min":
			setBound(s, kind, key == "max", n)
		case "gte":
			s.WithMinimum(n)
		case "lte":
			s.WithMaximum(n)
		case "email", "uuid":
			s.WithFormat(key)
		case "datetime":
			if val == "2006-01-02" {
				s.WithFormat("date")
			}
		case "oneof":
			if s.Enum == nil && s.Ref == nil {
				for _, v := range strings.Fields(val) {
					s.Enum = append(s.Enum, v)
				}
			}
		default:
			if pattern := validator.Pattern(key); pattern != "" {
				s.WithPattern(pattern)
			}
		}
	}
	return required
}

func setBound(s *jsonschema.Schema, kind reflect.Kind, isMax bool, n float64) {
	v := int64(n)
	switch {
	case kind == reflect.String && isMax:
		s.WithMaxLength(v)
	case kind == reflect.String:
		s.WithMinLength(v)
	case kind == reflect.Slice && isMax:
		s.WithMaxItems(v)
	case kind == reflect.Slice:
		s.WithMinItems(v)
	case isMax:
		s.WithMaximum(n)
	default:
		s.WithMinimum(n)
	}
}

func dropNull(s *jsonschema.Schema) {
	if s.Type == nil || len(s.Type.SliceOfSimpleTypeValues) == 0 {
		return
	}
	var keep []jsonschema.SimpleType
	for _, t := range s.Type.SliceOfSimpleTypeValues {
		if t != jsonschema.Null {
			keep = append(keep, t)
		}
	}
	if len(keep) == 1 {
		s.Type = (&jsonschema.Type{}).WithSimpleTypes(keep[0])
	} else {
		s.Type.SliceOfSimpleTypeValues = keep
	}
}

func enumNotNull(p jsonschema.InterceptSchemaParams) (bool, error) {
	if !p.Processed || !p.Value.IsValid() || p.Schema == nil || len(p.Schema.Enum) == 0 {
		return false, nil
	}
	t := p.Value.Type()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Name() != "" && t.Implements(reflect.TypeOf((*jsonschema.Enum)(nil)).Elem()) {
		dropNull(p.Schema)
	}
	return false, nil
}
