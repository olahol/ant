package ant

import (
	"reflect"
	"strings"
)

func paramsForStruct(t reflect.Type) []ModelToolParameters {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return nil
	}

	var params []ModelToolParameters

	for field := range t.Fields() {
		if !field.IsExported() {
			continue
		}

		name, omitempty := jsonFieldName(field)
		if name == "-" {
			continue
		}

		params = append(params, ModelToolParameters{
			Name:        name,
			Description: field.Tag.Get("desc"),
			Type:        parameterTypeFor(field.Type),
			Required:    !omitempty,
		})
	}

	return params
}

func jsonFieldName(field reflect.StructField) (name string, omitempty bool) {
	tag := field.Tag.Get("json")
	parts := strings.Split(tag, ",")
	name = field.Name
	if parts[0] != "" {
		name = parts[0]
	}
	for _, opt := range parts[1:] {
		if opt == "omitempty" {
			omitempty = true
		}
	}
	return name, omitempty
}

func parameterTypeFor(t reflect.Type) ParameterType {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	switch t.Kind() {
	case reflect.String:
		return StringType{}
	case reflect.Bool:
		return BooleanType{}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return NumberType{}
	case reflect.Slice, reflect.Array:
		return ArrayType{Items: parameterTypeFor(t.Elem())}
	case reflect.Struct:
		return ObjectType{Properties: paramsForStruct(t)}
	case reflect.Map:
		return ObjectType{}
	default:
		return nil
	}
}
