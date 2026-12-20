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

func TestBuiltinStripePaymentIntents(t *testing.T) {
	c := newStripeClient(t)
	for _, bad := range []string{"amount=15", "amount=-1&currency=usd", "amount=1550&currency=usd&confirm=true", "amount=100&currency=usd&payment_method=unexpected"} {
		c.call("POST", "payment_intents", bad, 400)
	}
	c.call("GET", "charges/ch_missing", "", 404)
	c.call("POST", "payment_intents/pi_missing/confirm", "payment_method=pm_card_visa", 404)
	for _, tc := range []struct{ create, initial, confirm string }{
		{"", "requires_payment_method", "payment_method=pm_card_visa"},
		{"&payment_method=pm_card_visa", "requires_confirmation", ""},
		{"&payment_method=pm_card_visa&confirm=true", "succeeded", ""},
	} {
		intent := c.call("POST", "payment_intents", "amount=1550&currency=EUR"+tc.create, 200)
		id := intent["id"].(string)
		if !strings.HasPrefix(id, "pi_") || intent["status"] != tc.initial || intent["currency"] != "eur" || intent["amount"] != 1550.0 {
			t.Fatal(intent)
		}
		path := "payment_intents/" + id
		if tc.initial != "succeeded" {
			if intent["latest_charge"] != nil {
				t.Fatal(intent)
			}
			if tc.initial == "requires_payment_method" {
				c.call("POST", path+"/confirm", "", 400)
			}
			intent = c.call("POST", path+"/confirm", tc.confirm, 200)
		}
		if intent["status"] != "succeeded" || intent["amount_received"] != 1550.0 {
			t.Fatal(intent)
		}
		charge := intent["latest_charge"].(string)
		if !strings.HasPrefix(charge, "ch_") {
			t.Fatal(charge)
		}
		c.call("POST", path+"/confirm", "payment_method=pm_card_visa", 400)
		if got := c.call("GET", path, "", 200); got["latest_charge"] != charge || got["payment_method"] != "pm_card_visa" {
			t.Fatal(got)
		}
		if got := c.call("GET", "charges/"+charge, "", 200); got["payment_intent"] != id || got["captured"] != true || got["amount_captured"] != 1550.0 || got["amount_refunded"] != 0.0 {
			t.Fatal(got)
		}
	}
}

func TestBuiltinStripeManualCapture(t *testing.T) {
	c := newStripeClient(t)
	c.call("POST", "payment_intents/pi_unknown/capture", "", 404)
	for _, tc := range []struct {
		body   string
		amount float64
	}{{"", 1500}, {"amount_to_capture=400", 400}} {
		created := c.call("POST", "payment_intents", "amount=1500&currency=usd&capture_method=manual&confirm=true&payment_method=pm_card_visa", 200)
		if created["status"] != "requires_capture" || created["amount_received"] != 0.0 || created["amount_capturable"] != 1500.0 {
			t.Fatal(created)
		}
		path := "payment_intents/" + created["id"].(string)
		charge := "charges/" + created["latest_charge"].(string)
		for _, bad := range []string{"0", "-1", "4000", "1.5", "x", "-1&amount_to_capture=10", "25&amount_to_capture=30"} {
			c.call("POST", path+"/capture", "amount_to_capture="+bad, 400)
		}
		if got := c.call("GET", charge, "", 200); got["captured"] != false || got["amount_captured"] != 0.0 {
			t.Fatal(got)
		}
		captured := c.call("POST", path+"/capture", tc.body, 200)
		if captured["status"] != "succeeded" || captured["amount_received"] != tc.amount || captured["amount_capturable"] != 0.0 {
			t.Fatal(captured)
		}
		c.call("POST", path+"/capture", "", 400)
		if got := c.call("GET", charge, "", 200); got["captured"] != true || got["amount_captured"] != tc.amount || got["amount"] != 1500.0 {
			t.Fatal(got)
		}
	}
}
