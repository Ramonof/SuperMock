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

func TestBuiltinStripeCancel(t *testing.T) {
	c := newStripeClient(t)
	c.call("POST", "payment_intents/pi_unknown/cancel", "", 404)
	for _, params := range []string{"", "&payment_method=pm_card_visa", "&payment_method=pm_card_visa&confirm=true&capture_method=manual"} {
		payment := c.call("POST", "payment_intents", "amount=3200&currency=gbp"+params, 200)
		path := "payment_intents/" + payment["id"].(string)
		c.call("POST", path+"/cancel", "cancellation_reason=invalid", 400)
		form := ""
		if params != "" {
			form = "cancellation_reason=requested_by_customer"
		}
		got := c.call("POST", path+"/cancel", form, 200)
		if got["status"] != "canceled" || got["amount_capturable"] != 0.0 || got["canceled_at"] == nil {
			t.Fatal(got)
		}
		if params == "" && got["cancellation_reason"] != nil || params != "" && got["cancellation_reason"] != "requested_by_customer" {
			t.Fatal(got)
		}
		for _, action := range []string{"confirm", "capture", "cancel"} {
			c.call("POST", path+"/"+action, "", 400)
		}
		if latest := c.call("GET", path, "", 200); latest["status"] != "canceled" {
			t.Fatal(latest)
		}
		if id, ok := payment["latest_charge"].(string); ok {
			charge := c.call("GET", "charges/"+id, "", 200)
			if charge["amount_captured"] != 0.0 || charge["captured"] != false || charge["refunded"] != true || charge["amount_refunded"] != 3200.0 {
				t.Fatal(charge)
			}
		}
	}
	paid := c.call("POST", "payment_intents", "amount=800&currency=eur&confirm=true&payment_method=pm_card_visa", 200)
	c.call("POST", "payment_intents/"+paid["id"].(string)+"/cancel", "", 400)
}

func TestBuiltinStripeDeclineAndRetry(t *testing.T) {
	c := newStripeClient(t)
	for suffix, code := range map[string]string{"": "generic_decline", "InsufficientFunds": "insufficient_funds", "LostCard": "lost_card", "StolenCard": "stolen_card"} {
		method := "payment_method=pm_card_chargeDeclined" + suffix
		failed := c.call("POST", "payment_intents", "amount=555&currency=usd&confirm=true&"+method, 402)
		issue := failed["error"].(map[string]any)
		if issue["type"] != "card_error" || issue["code"] != "card_declined" || issue["decline_code"] != code {
			t.Fatal(issue)
		}
		payment := issue["payment_intent"].(map[string]any)
		if payment["status"] != "requires_payment_method" || payment["latest_charge"] != nil || payment["amount_received"] != 0.0 {
			t.Fatal(payment)
		}
		path := "payment_intents/" + payment["id"].(string)
		if got := c.call("GET", path, "", 200); got["last_payment_error"].(map[string]any)["decline_code"] != code {
			t.Fatal(got)
		}
		retry := c.call("POST", path+"/confirm", method, 402)
		if retry["error"].(map[string]any)["payment_intent"].(map[string]any)["id"] != payment["id"] {
			t.Fatal(retry)
		}
		paid := c.call("POST", path+"/confirm", "payment_method=pm_card_visa", 200)
		if paid["status"] != "succeeded" || paid["id"] != payment["id"] || paid["last_payment_error"] != nil || paid["amount_received"] != 555.0 {
			t.Fatal(paid)
		}
		c.call("POST", path+"/confirm", method, 400)
	}
}

func TestBuiltinStripeRequiresAction(t *testing.T) {
	c := newStripeClient(t)
	const method = "payment_method=pm_card_threeDSecure2Required"
	for _, immediate := range []bool{true, false} {
		body := "amount=100&currency=usd"
		if immediate {
			body += "&confirm=true&" + method
		}
		intent := c.call("POST", "payment_intents", body, 200)
		path := "payment_intents/" + intent["id"].(string)
		if !immediate {
			intent = c.call("POST", path+"/confirm", method, 200)
		}
		for _, got := range []map[string]any{intent, c.call("GET", path, "", 200)} {
			if got["status"] != "requires_action" || got["next_action"].(map[string]any)["type"] != "use_stripe_sdk" || got["amount_received"] != 0.0 || got["latest_charge"] != nil {
				t.Fatal(got)
			}
		}
		c.call("POST", path+"/capture", "", 400)
		canceled := c.call("POST", path+"/cancel", "", 200)
		if canceled["status"] != "canceled" || canceled["next_action"] != nil {
			t.Fatal(canceled)
		}
	}
}

func TestBuiltinStripeRefunds(t *testing.T) {
	c := newStripeClient(t)
	intent := c.call("POST", "payment_intents", "amount=1550&currency=usd&confirm=true&payment_method=pm_card_visa", 200)
	charge := intent["latest_charge"].(string)
	ref := "charge=" + charge
	byIntent := "payment_intent=" + intent["id"].(string)
	c.call("GET", "refunds/re_missing", "", 404)
	c.call("POST", "refunds", "charge=ch_missing", 404)
	c.call("POST", "refunds", "payment_intent=pi_missing", 404)
	manual := c.call("POST", "payment_intents", "amount=550&currency=usd&capture_method=manual&confirm=true&payment_method=pm_card_visa", 200)
	for _, form := range []string{"", ref + "&" + byIntent, ref + "&amount=0", ref + "&amount=-1", ref + "&amount=1551", ref + "&amount=1&amount=2", ref + "&reason=bad", ref + "&reason=duplicate&reason=fraudulent", ref + "&charge=ch_other", byIntent + "&payment_intent=pi_other", "charge=" + manual["latest_charge"].(string)} {
		c.call("POST", "refunds", form, 400)
	}
	if rows := c.call("GET", "refunds", "", 200)["data"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	first := c.call("POST", "refunds", ref+"&amount=550&reason=duplicate", 200)
	id := first["id"].(string)
	if !strings.HasPrefix(id, "re_") || first["charge"] != charge || first["payment_intent"] != intent["id"] || first["reason"] != "duplicate" || first["currency"] != "usd" || first["amount"] != 550.0 || first["status"] != "succeeded" {
		t.Fatal(first)
	}
	if got := c.call("GET", "charges/"+charge, "", 200); got["amount_refunded"] != 550.0 || got["refunded"] != false {
		t.Fatal(got)
	}
	c.call("POST", "refunds", byIntent+"&amount=1001", 400)
	last := c.call("POST", "refunds", byIntent, 200)
	if last["amount"] != 1000.0 || last["charge"] != charge || last["reason"] != nil || last["id"] == id {
		t.Fatal(last)
	}
	c.call("POST", "refunds", ref, 400)
	if got := c.call("GET", "charges/"+charge, "", 200); got["amount_refunded"] != 1550.0 || got["refunded"] != true {
		t.Fatal(got)
	}
	if got := c.call("GET", "refunds/"+id, "", 200); got["amount"] != 550.0 || got["id"] != id {
		t.Fatal(got)
	}
	rows := c.call("GET", "refunds", "", 200)["data"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["id"] != last["id"] || rows[1].(map[string]any)["id"] != id {
		t.Fatal(rows)
	}
}

func TestBuiltinStripeConcurrentRefunds(t *testing.T) {
	c := newStripeClient(t)
	intent := c.call("POST", "payment_intents", "amount=1000&currency=usd&confirm=true&payment_method=pm_card_visa", 200)
	charge := intent["latest_charge"].(string)
	const count = 8
	results := make(chan int, count)
	start := make(chan struct{})
	for range count {
		go func() {
			req := httptest.NewRequest("POST", "/v1/refunds", strings.NewReader("charge="+charge+"&amount=800"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			<-start
			c.api.ServeHTTP(w, req)
			results <- w.Code
		}()
	}
	close(start)
	successes := 0
	for range count {
		switch status := <-results; status {
		case 200:
			successes++
		case 400, 409:
		default:
			t.Errorf("unexpected refund status %d", status)
		}
	}
	if successes != 1 {
		t.Fatalf("accepted %d refunds", successes)
	}
	if got := c.call("GET", "charges/"+charge, "", 200); got["amount_refunded"] != 800.0 || got["refunded"] != false {
		t.Fatal(got)
	}
	if got := c.call("GET", "refunds", "", 200)["data"].([]any); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestBuiltinStripeDisputes(t *testing.T) {
	c := newStripeClient(t)
	c.call("GET", "disputes/du_missing", "", 404)
	const method = "payment_method=pm_card_createDispute"
	const form = "amount=1250&currency=eur"
	manual := c.call("POST", "payment_intents", form+"&capture_method=manual", 200)
	c.call("POST", "payment_intents/"+manual["id"].(string)+"/confirm", method, 400)
	normal := c.call("POST", "payment_intents", form+"&confirm=true&payment_method=pm_card_visa", 200)
	if got := c.call("GET", "charges/"+normal["latest_charge"].(string), "", 200); got["disputed"] != false {
		t.Fatal(got)
	}
	if rows := c.call("GET", "disputes", "", 200)["data"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	first := c.call("POST", "payment_intents", form+"&confirm=true&"+method, 200)
	pending := c.call("POST", "payment_intents", form, 200)
	path := "payment_intents/" + pending["id"].(string) + "/confirm"
	second := c.call("POST", path, method, 200)
	c.call("POST", path, method, 400)
	rows := c.call("GET", "disputes", "", 200)["data"].([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	for i, intent := range []map[string]any{second, first} {
		if intent["status"] != "succeeded" || intent["payment_method"] != "pm_card_createDispute" {
			t.Fatal(intent)
		}
		id := rows[i].(map[string]any)["id"].(string)
		dispute := c.call("GET", "disputes/"+id, "", 200)
		if !strings.HasPrefix(id, "du_") || dispute["charge"] != intent["latest_charge"] || dispute["payment_intent"] != intent["id"] || dispute["amount"] != 1250.0 || dispute["currency"] != "eur" || dispute["reason"] != "fraudulent" || dispute["status"] != "needs_response" {
			t.Fatal(dispute)
		}
		if got := c.call("GET", "charges/"+intent["latest_charge"].(string), "", 200); got["disputed"] != true || got["payment_method"] != intent["payment_method"] {
			t.Fatal(got)
		}
	}
}

func TestBuiltinStripeRadarReviews(t *testing.T) {
	c := newStripeClient(t)
	const method = "payment_method=pm_card_riskLevelElevated"
	const form = "amount=1990&currency=usd"
	c.call("GET", "reviews/prv_missing", "", 404)
	c.call("POST", "payment_intents", form+"&capture_method=manual&confirm=true&"+method, 400)
	if rows := c.call("GET", "reviews", "", 200)["data"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	first := c.call("POST", "payment_intents", form+"&confirm=true&"+method, 200)
	pending := c.call("POST", "payment_intents", form, 200)
	path := "payment_intents/" + pending["id"].(string) + "/confirm"
	second := c.call("POST", path, method, 200)
	c.call("POST", path, method, 400)
	rows := c.call("GET", "reviews", "", 200)["data"].([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	for i, intent := range []map[string]any{second, first} {
		id := rows[i].(map[string]any)["id"].(string)
		if !strings.HasPrefix(id, "prv_") || intent["review"] != id || intent["status"] != "succeeded" || intent["payment_method"] != "pm_card_riskLevelElevated" {
			t.Fatal(intent)
		}
		review := c.call("GET", "reviews/"+id, "", 200)
		if review["charge"] != intent["latest_charge"] || review["payment_intent"] != intent["id"] || review["open"] != true || review["reason"] != "rule" || review["closed_reason"] != nil {
			t.Fatal(review)
		}
		charge := c.call("GET", "charges/"+intent["latest_charge"].(string), "", 200)
		if charge["review"] != id || charge["disputed"] != false || charge["outcome"].(map[string]any)["risk_level"] != "elevated" {
			t.Fatal(charge)
		}
	}
	if rows := c.call("GET", "disputes", "", 200)["data"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
}
