package grpcschema

import (
	"encoding/json"
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Example returns the same protobuf JSON representation the mock uses for matching.
func (s *Schema) Example(desc protoreflect.MessageDescriptor) (json.RawMessage, error) {
	b := exampleBuilder{remaining: 512, active: make(map[protoreflect.FullName]bool)}
	value, err := b.message(desc)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	msg := dynamicpb.NewMessage(desc)
	if err := (protojson.UnmarshalOptions{Resolver: s.Types}).Unmarshal(data, msg); err != nil {
		return nil, err
	}
	return (protojson.MarshalOptions{Resolver: s.Types}).Marshal(msg)
}

type exampleBuilder struct {
	remaining int
	active    map[protoreflect.FullName]bool
}

var wellKnownExamples = map[protoreflect.FullName]any{
	"google.protobuf.Timestamp":   "2000-01-01T00:00:00Z",
	"google.protobuf.Duration":    "1s",
	"google.protobuf.FieldMask":   "name",
	"google.protobuf.Any":         map[string]any{},
	"google.protobuf.Struct":      map[string]any{"name": "example"},
	"google.protobuf.ListValue":   []any{"example"},
	"google.protobuf.Value":       "example",
	"google.protobuf.StringValue": "example",
	"google.protobuf.BytesValue":  "AQ==",
	"google.protobuf.BoolValue":   true,
	"google.protobuf.DoubleValue": 1.5,
	"google.protobuf.FloatValue":  1.5,
	"google.protobuf.Int32Value":  1,
	"google.protobuf.UInt32Value": 1,
	"google.protobuf.Int64Value":  "1",
	"google.protobuf.UInt64Value": "1",
}

func (b *exampleBuilder) message(desc protoreflect.MessageDescriptor) (any, error) {
	name := desc.FullName()
	if value, ok := wellKnownExamples[name]; ok {
		return value, nil
	}
	if b.active[name] || len(b.active) >= 32 {
		return nil, fmt.Errorf("cannot expand recursive or deeply nested message %s", name)
	}
	b.active[name] = true
	defer delete(b.active, name)
	object := map[string]any{}
	selected := map[protoreflect.Name]bool{}
	for i := 0; i < desc.Fields().Len(); i++ {
		f := desc.Fields().Get(i)
		oneof := f.ContainingOneof()
		if oneof != nil && selected[oneof.Name()] {
			continue
		}
		if b.remaining == 0 {
			if f.Cardinality() == protoreflect.Required {
				return nil, fmt.Errorf("required field %s exceeds example size limit", f.FullName())
			}
			continue
		}
		b.remaining--
		element := f
		if f.IsMap() {
			element = f.MapValue()
		}
		value, err := b.value(element)
		if err != nil {
			if f.Cardinality() == protoreflect.Required {
				return nil, err
			}
			continue
		}
		switch {
		case f.IsList():
			value = []any{value}
		case f.IsMap():
			key := "1"
			switch f.MapKey().Kind() {
			case protoreflect.BoolKind:
				key = "true"
			case protoreflect.StringKind:
				key = "key"
			}
			value = map[string]any{key: value}
		}
		object[f.JSONName()] = value
		if oneof != nil {
			selected[oneof.Name()] = true
		}
	}
	return object, nil
}

func (b *exampleBuilder) value(f protoreflect.FieldDescriptor) (any, error) {
	switch f.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return b.message(f.Message())
	case protoreflect.BoolKind:
		return true, nil
	case protoreflect.StringKind:
		return "example", nil
	case protoreflect.BytesKind:
		return "AQ==", nil
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return 1.5, nil
	case protoreflect.EnumKind:
		if f.Enum().FullName() == "google.protobuf.NullValue" {
			return nil, nil
		}
		values := f.Enum().Values()
		for i := 0; i < values.Len(); i++ {
			if values.Get(i).Number() != 0 {
				return string(values.Get(i).Name()), nil
			}
		}
		return string(values.Get(0).Name()), nil
	default:
		return 1, nil
	}
}
