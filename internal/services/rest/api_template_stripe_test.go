package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type stripeClient struct {
	t   *testing.T
	api http.Handler
}

func newStripeClient(t *testing.T) stripeClient {
	t.Helper()
	item, err := lookupAPITemplate(context.Background(), nil, "builtin.stripe")
	if err != nil {
		t.Fatal(err)
	}
	return stripeClient{t, libraryPlayback(t, item)}
}

func (c stripeClient) call(method, path, form string, status int) map[string]any {
	c.t.Helper()
	req := httptest.NewRequest(method, "/v1/"+path, strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	c.api.ServeHTTP(w, req)
	var body map[string]any
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &body) != nil || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		c.t.Fatalf("%s %s: expected JSON %d, got %d %.420s", method, path, status, w.Code, w.Body.String())
	}
	if status == 404 && body["error"].(map[string]any)["code"] != "resource_missing" {
		c.t.Fatal(body)
	}
	return body
}

func TestBuiltinStripeCustomers(t *testing.T) {
	c := newStripeClient(t)
	list := func() []any {
		t.Helper()
		got := c.call("GET", "customers?limit=1", "", 200)
		if got["object"] != "list" || got["has_more"] != false {
			t.Fatal(got)
		}
		return got["data"].([]any)
	}
	if len(list()) != 0 {
		t.Fatal("expected empty project")
	}
	for _, method := range []string{"GET", "POST", "DELETE"} {
		c.call(method, "customers/cus_unknown", "", 404)
	}
	name := "Иван & \"Анна\" <demo> {{now}}"
	first := c.call("POST", "customers", "name="+url.QueryEscape(name)+"&metadata%5Border_id%5D=order%2B1&email=j%40example.invalid&id=bad&livemode=true", 200)
	id := first["id"].(string)
	if !strings.HasPrefix(id, "cus_") || first["name"] != name || first["livemode"] != false || first["metadata"].(map[string]any)["order_id"] != "order+1" {
		t.Fatal(first)
	}
	path := "customers/" + id
	newStripeClient(t).call("GET", path, "", 404)
	second := c.call("POST", "customers", "", 200)
	if second["id"] == id || second["email"] != nil {
		t.Fatal(second)
	}
	updated := c.call("POST", path, "phone=123&metadata[plan]=trial&id=wrong", 200)
	if updated["phone"] != "123" || updated["name"] != name || updated["id"] != id || updated["email"] != "j@example.invalid" {
		t.Fatal(updated)
	}
	customer := c.call("GET", path, "", 200)
	meta := customer["metadata"].(map[string]any)
	if meta["order_id"] != "order+1" || meta["plan"] != "trial" {
		t.Fatal(meta)
	}
	if rows := list(); len(rows) != 2 || rows[0].(map[string]any)["id"] != second["id"] || rows[1].(map[string]any)["phone"] != "123" {
		t.Fatal(rows)
	}
	for _, method := range []string{"DELETE", "GET"} {
		deleted := c.call(method, path, "", 200)
		if deleted["id"] != id || deleted["deleted"] != true || len(deleted) != 3 {
			t.Fatal(deleted)
		}
	}
	c.call("POST", path, "name=revived", 404)
	c.call("DELETE", path, "", 404)
	if rows := list(); len(rows) != 1 || rows[0].(map[string]any)["id"] != second["id"] {
		t.Fatal(rows)
	}
}
