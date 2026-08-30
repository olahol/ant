package ant

import (
	"reflect"
	"testing"
)

type schemaNested struct {
	Flag bool
}

type schemaArgs struct {
	hidden      string
	Ignored     string  `json:"-"`
	Optional    *string `json:"optional,omitempty"`
	Enabled     bool
	Count       int
	Tags        []string
	Flags       [1]bool
	Nested      schemaNested
	Values      map[string]string
	Unsupported chan string
}

func TestParamsForStruct(t *testing.T) {
	want := []ModelToolParameters{
		{Name: "optional", Type: StringType{}},
		{Name: "Enabled", Type: BooleanType{}, Required: true},
		{Name: "Count", Type: NumberType{}, Required: true},
		{Name: "Tags", Type: ArrayType{Items: StringType{}}, Required: true},
		{Name: "Flags", Type: ArrayType{Items: BooleanType{}}, Required: true},
		{Name: "Nested", Type: ObjectType{Properties: []ModelToolParameters{
			{Name: "Flag", Type: BooleanType{}, Required: true},
		}}, Required: true},
		{Name: "Values", Type: ObjectType{}, Required: true},
		{Name: "Unsupported", Required: true},
	}

	got := paramsForStruct(reflect.TypeFor[*schemaArgs]())
	if !reflect.DeepEqual(got, want) {
		t.Errorf("params = %+v, want %+v", got, want)
	}

	if got := paramsForStruct(reflect.TypeFor[string]()); got != nil {
		t.Errorf("non-struct params = %+v, want nil", got)
	}
}
