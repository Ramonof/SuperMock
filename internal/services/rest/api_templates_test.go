package rest

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestAPITemplateValidation(t *testing.T) {
	ctx := context.Background()
	good := models.APITemplate{TemplateMetadata: models.TemplateMetadata{Slug: "orders-api", Name: "Orders", Type: "REST", Tags: []string{"internal"}}, OpenAPI: "openapi: 3.0.3\ninfo: {title: Orders, version: '1'}\npaths: {}\n", Logo: &models.TemplateLogo{ContentType: "image/svg+xml", Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}, Mappings: []json.RawMessage{json.RawMessage(`{"request":{"urlPath":"/test"},"response":{"status":201}}`)}}
	if stubs, err := compileAPITemplate(ctx, &good); err != nil || len(stubs) != 1 || stubs[0].ResponseStatus != 201 {
		t.Fatal(stubs, err)
	}
	for _, mutate := range []func(*models.APITemplate){
		func(v *models.APITemplate) { v.Slug = "../x" },
		func(v *models.APITemplate) { v.Name = "bad\nline" },
		func(v *models.APITemplate) { v.Type = "gRPC" },
		func(v *models.APITemplate) { v.Type = "GraphQL" },
		func(v *models.APITemplate) { v.Type = "Unstructured" },
		func(v *models.APITemplate) { v.OpenAPI = "" },
		func(v *models.APITemplate) { v.OpenAPI = "openapi: invalid" },
		func(v *models.APITemplate) { v.Tags = []string{""} },
		func(v *models.APITemplate) { v.Description = strings.Repeat("a", 4097) },
		func(v *models.APITemplate) {
			v.Logo = &models.TemplateLogo{ContentType: "image/png", Data: []byte("<svg/>")}
		},
		func(v *models.APITemplate) {
			v.Logo = &models.TemplateLogo{ContentType: "image/svg+xml", Data: []byte("<html/>")}
		},
		func(v *models.APITemplate) { v.Mappings = append(v.Mappings, v.Mappings[0]) },
		func(v *models.APITemplate) {
			v.Mappings = []json.RawMessage{json.RawMessage(`{"request":{},"response":{"bodyFileName":"private"}}`)}
		},
		func(v *models.APITemplate) {
			v.Mappings = []json.RawMessage{json.RawMessage(`{"request":{},"response":{},"unexpected":1}`)}
		},
	} {
		v := good
		mutate(&v)
		if _, err := compileAPITemplate(ctx, &v); err == nil {
			t.Fatalf("accepted bad template: %.180v", v)
		}
	}
}

func TestAPITemplatePlan(t *testing.T) {
	item := func(slug string) models.APITemplate {
		return models.APITemplate{TemplateMetadata: models.TemplateMetadata{Type: "Unstructured", Slug: slug, Name: slug}, Mappings: []json.RawMessage{}}
	}
	var old []models.TemplateSummary
	for _, key := range []string{"a", "b", "c"} {
		_, summary, _ := item(key).Encode()
		old = append(old, summary)
	}
	snapshot := models.CatalogueSnapshot(old)
	updated := item("b")
	updated.Description = "changed"
	input := models.TemplateSync{Templates: []models.APITemplate{item("d"), updated, item("a")}}
	for _, prune := range []bool{true, false} {
		input.Prune = prune
		plan, changes, remove, err := planTemplates(context.Background(), snapshot, input)
		if err != nil || len(changes) != 2 || len(plan.Actions) != 4 || plan.Revision != snapshot.Revision {
			t.Fatal(plan, err)
		}
		third := "keep"
		if prune {
			third = "delete"
			if len(remove) != 1 || remove[0] != "c" {
				t.Fatal(remove)
			}
		} else if len(remove) != 0 {
			t.Fatal(remove)
		}
		for i, action := range []string{"unchanged", "update", third, "create"} {
			if plan.Actions[i].Action != action {
				t.Fatal(plan)
			}
		}
	}
	input.Templates = append(input.Templates, item("d"))
	if _, _, _, err := planTemplates(context.Background(), snapshot, input); err == nil {
		t.Fatal("duplicate slug accepted")
	}
}

func TestAPITemplatePreview(t *testing.T) {
	item := models.APITemplate{Logo: &models.TemplateLogo{ContentType: "image/svg+xml", Data: []byte("<svg/>")}}
	for range 10 {
		item.Mappings = append(item.Mappings, json.RawMessage(`{"request":{"url":"/items?key=private","headers":{"X-Key":{"equalTo":"private"}}},"response":{"body":"private"}}`))
	}
	_, summary, err := item.Encode()
	if err != nil {
		t.Fatal(err)
	}
	result, err := previewAPITemplate(item, summary)
	if err != nil || result.Count != 10 || len(result.Routes) != 8 || result.Logo == nil || result.Routes[0] != (templateRoute{"ANY", "/items", 200}) {
		t.Fatal(result, err)
	}
	body, _ := json.Marshal(result)
	if strings.Contains(string(body), "private") {
		t.Fatal(string(body))
	}
}
