package grpcschema

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestExamplesUseWireJSONAndTerminateRecursiveFields(t *testing.T) {
	const source = `syntax="proto3";package items;
	import "google/protobuf/timestamp.proto";
	import "google/protobuf/any.proto";
	enum State { UNKNOWN=0; READY=1; }
	message Item {
	  int64 order_id=1; repeated bytes blobs=2; map<bool,State> flags=3;
	  oneof choice {string label=4; int32 number=5;}
	  Item parent=6; google.protobuf.Timestamp created=7; google.protobuf.Any extra=8;
	}
	service Inventory {rpc Get(Item) returns(Item);}`
	s, err := Load(context.Background(), models.GrpcProto{ProtoFile: source}, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s.Example(s.Methods["/items.Inventory/Get"].Input())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"orderId": "1", "blobs": []any{"AQ=="}, "flags": map[string]any{"true": "READY"}, "label": "example", "created": "2000-01-01T00:00:00Z", "extra": map[string]any{}}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %s, err %v", data, err)
	}
}

func TestRequiredRecursiveMessageHasNoFiniteExample(t *testing.T) {
	const source = `syntax="proto2"; message Loop {required Loop next=1;} service API {rpc Get(Loop) returns(Loop);}`
	s, err := Load(context.Background(), models.GrpcProto{ProtoFile: source}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Example(s.Methods["/API/Get"].Input()); err == nil {
		t.Fatal("required recursive field was lost")
	}
}
