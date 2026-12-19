package rest

import (
	"net/http/httptest"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func TestDateFormatLocaleAndTime(t *testing.T) {
	req := httptest.NewRequest("GET", "/calendar?lang=fr-FR&style=full", nil)
	r := templateRenderer{request: newRequestMetadata(req, "/calendar"), instant: time.Date(2024, 2, 29, 23, 7, 0, 0, time.UTC)}
	for args, want := range map[string]string{
		"'full' 'ru_RU'":                                            "четверг, 29 февраля 2024 г.",
		"locale='ru-RU' format='LLLL MMMM EEEE'":                    "февраль февраля четверг",
		"request.query.style.first locale=request.query.lang.first": "jeudi 29 février 2024",
		"format='long' locale='de_DE' time='short'":                 "29. Februar 2024, 23:07",
		"locale='en_GB' 'short'":                                    "29/02/2024",
		"'full' locale='fr_FR' tz='Europe/Paris' time='short'":      "vendredi 1 mars 2024 00:07",
		"'yyyy-MM-dd HH:mm' tz='Asia/Kathmandu'":                    "2024-03-01 04:52",
		"'full' locale='zh_CN'":                                     "2024年2月29日星期四",
		"'EEEE d MMMM' locale='es'":                                 "jueves 29 febrero",
		"format='medium'":                                           "Feb 29, 2024",
	} {
		got, err := r.render("{{dateFormat (parseDate '2024-02-29T23:07:00Z') "+args+"}}", 256)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", args, got, err, want)
		}
	}
	got, err := r.render(`{{now locale='ru' format='EEE d MMMM'}} / {{date '2024-02-29' locale='fr' format='EEEE d MMM'}}`, 256)
	if err != nil || got != "чт 29 февраля / jeudi 29 févr." {
		t.Fatal(got, err)
	}
}

func TestDateFormatLocaleErrors(t *testing.T) {
	for _, args := range []string{"locale='!!'", "locale='fr' locale='en'", "time='hours'", "tz='No/SuchZone'", "'full' 'fr' locale='de'", "'short' 'fr' 'de'", "format='long' 'short'", "locale='ru' format='invalid'"} {
		if _, err := parseRequestTemplate("{{dateFormat '2024-01-01' " + args + "}}"); err == nil {
			t.Error(args)
		}
	}
}

func TestDateFormatLocalizedWireResponse(t *testing.T) {
	stub := models.RestStub{Name: "local", Path: "/calendar", Method: "GET", Type: "template", ResponseBody: `{{dateFormat (parseDate '2024-02-29') format='EEEE d MMMM yyyy' locale=request.query.lang.first}}`}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	svc := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for lang, want := range map[string]string{"ru": "четверг 29 февраля 2024", "fr": "jeudi 29 février 2024", "de": "Donnerstag 29 Februar 2024"} {
		w := httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("GET", "/projects/1/calendar?lang="+lang, nil))
		if w.Code != 200 || w.Body.String() != want {
			t.Fatal(lang, w.Code, w.Body.String())
		}
	}
}

func TestParseDateLocaleFromRequest(t *testing.T) {
	req := httptest.NewRequest("GET", "/calendar?lang=ru-RU", nil)
	req.Header.Set("DateText", "четверг 29 февраля 2024 23:07 +0200")
	req.Header.Set("Pattern", "EEEE d MMMM yyyy HH:mm Z")
	r := templateRenderer{request: newRequestMetadata(req, "/calendar")}
	for _, args := range []string{`locale='ru' format='EEEE d MMMM yyyy HH:mm Z'`, `format=request.headers.Pattern.first locale=request.query.lang.first`, `format='EEEE d MMMM yyyy HH:mm Z' locale=request.query.lang.first`} {
		got, err := r.render("{{dateFormat (parseDate request.headers.DateText "+args+") 'EEEE, d MMMM yyyy HH:mm' locale='fr'}}", 256)
		if err != nil || got != "jeudi, 29 février 2024 21:07" {
			t.Fatal(got, err)
		}
	}
	for _, args := range []string{`locale='fr'`, `locale='ru' locale='ru'`, `locale='??'`} {
		if _, err := r.render("{{parseDate request.headers.DateText format=request.headers.Pattern.first "+args+"}}", 256); err == nil {
			t.Error(args)
		}
	}
}
