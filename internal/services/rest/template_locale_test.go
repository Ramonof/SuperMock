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

func TestLocalizedZoneRendering(t *testing.T) {
	req := httptest.NewRequest("GET", "/calendar?lang=de_DE&zone=Europe%2FBerlin", nil)
	r := templateRenderer{request: newRequestMetadata(req, "/calendar"), instant: time.Date(2024, 7, 1, 12, 0, 0, 0, time.UTC)}
	for source, want := range map[string]string{
		`{{now locale=request.query.lang.first timezone=request.query.zone.first format='HH:mm z / zzzz'}}`: "14:00 MESZ / Mitteleuropäische Sommerzeit",
		`{{date '2024-01-01T12:00:00Z' timezone='Europe/Berlin' locale='de' format='HH:mm zzz / zzzz'}}`:    "13:00 MEZ / Mitteleuropäische Normalzeit",
		`{{dateFormat (parseDate '2024-07-01T12:00:00Z') 'zzzz' 'ru-RU' tz='Europe/Moscow'}}`:               "Москва, стандартное время",
		`{{now timezone='America/Los_Angeles' locale='fr-FR' format='z / zzzz'}}`:                           "UTC−07:00 / heure d’été du Pacifique",
		`{{now timezone='Asia/Shanghai' locale='ja' format='zzzz'}}`:                                        "中国標準時",
		`{{now locale='ar-EG' format='zzzz'}}`:                                                              "التوقيت العالمي المنسق",
		`{{now locale='en-US' timezone='Australia/Sydney' format='zzzz'}}`:                                  "Australian Eastern Standard Time",
	} {
		got, err := r.render(source, 512)
		if err != nil || got != want {
			t.Errorf("%s: got %q (%v), want %q", source, got, err, want)
		}
	}
}

func TestParseDateLocalizedZoneFromHeader(t *testing.T) {
	req := httptest.NewRequest("GET", "/calendar?lang=fr-FR", nil)
	req.Header.Set("X-Time", "2024-07-01 14:30 heure d’été d’Europe centrale")
	r := templateRenderer{request: newRequestMetadata(req, "/calendar")}
	got, err := r.render(`{{parseDate request.headers.X-Time format='yyyy-MM-dd HH:mm zzzz' locale=request.query.lang.first}}`, 128)
	if err != nil || got != "2024-07-01T12:30:00Z" {
		t.Fatal(got, err)
	}
}
