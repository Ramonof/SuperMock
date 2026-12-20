package rest

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These templates are also executed by the optional WireMock reference test.
var parseDateExamples = []struct{ source, want string }{
	{`{{parseDate '10/11/2021' format='dd/MM/yyyy'}}`, "2021-11-10T00:00:00Z"},
	{`{{parseDate '10/11/2021' format='MM/dd/yyyy'}}`, "2021-10-11T00:00:00Z"},
	{`{{parseDate '2024' format='uuuu'}}`, "2024-01-01T00:00:00Z"},
	{`{{parseDate '2024-02' format='uuuu-MM'}}`, "2024-02-01T00:00:00Z"},
	{`{{parseDate 'Feb 2024' format='MMM uuuu'}}`, "2024-02-01T00:00:00Z"},
	{`{{parseDate '2024' format='yyyy[-MM[-dd]]'}}`, "2024-01-01T00:00:00Z"},
	{`{{parseDate '2024-02' format='yyyy[-MM[-dd]]'}}`, "2024-02-01T00:00:00Z"},
	{`{{parseDate '2024-02-29' format='yyyy[-MM[-dd]]'}}`, "2024-02-29T00:00:00Z"},
	{`{{date (parseDate '2024-02' format='uuuu-MM') offset='1 months' format='yyyy-MM-dd'}}`, "2024-03-01"},
	{`{{dateFormat (parseDate '2024' format='uuuu') 'full'}}`, "Monday, January 1, 2024"},
	{`{{parseDate 'Fri, 1 Mar 2024 12:30:00 +0200'}}`, "2024-03-01T12:30:00+02:00"},
	{`{{parseDate '1 Mar 2024 12:30 GMT'}}`, "2024-03-01T12:30:00Z"},
	{`{{parseDate 'fri, 1 mar 2024 12:30 gmt'}}`, "2024-03-01T12:30:00Z"},
	{`{{parseDate '1 Mar 2024 12:30:00 +03'}}`, "2024-03-01T12:30:00+03:00"},
	{`{{parseDate 'Fri, 1 Mar 2024 12:30:00 -0330'}}`, "2024-03-01T12:30:00-03:30"},
	{`{{parseDate 'Friday, 01-Mar-24 12:30:00 GMT'}}`, "2024-03-01T12:30:00Z"},
	{`{{parseDate 'Fri Mar  1 12:30:00 2024'}}`, "2024-03-01T12:30:00Z"},
	{`{{date (truncateDate (parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') 'first hour of day') format='HH:mm Z'}}`, "00:00 -0500"},
	{`{{val (parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') assign='stamp'}}{{date (truncateDate stamp 'first hour of day') format='HH:mm Z'}}`, "00:00 -0500"},
	{`{{val (truncateDate (parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') 'first hour of day') assign='d'}}{{date d format='HH:mm Z'}}`, "00:00 -0500"},
	{`{{parseDate '2024-03-01T12:30+03'}}`, "2024-03-01T12:30:00+03:00"},
	{`{{parseDate '2024-02-29T00:15:00+02:00'}}`, "2024-02-29T00:15:00+02:00"},
	{`{{parseDate '2024-02-29T23:59:59.999Z'}}`, "2024-02-29T23:59:59Z"},
	{`{{parseDate '2024-03-01T12:30:00+08:00[America/New_York]'}}`, "2024-02-29T23:30:00-05:00"},
	{`{{parseDate '2024-03-01T12:30:00+01:00:30'}}`, "2024-03-01T11:29:30Z"},
	{`{{val (parseDate '2024-03-01T12:30:00.007+03') assign='x'}}{{x}}|{{date x format='HH:mm:ss.SSS Z z'}}|{{date x format='epoch'}}`, "2024-03-01T12:30:00+03:00|12:30:00.007 +0300 GMT+03:00|1709285400007"},
	{`{{date (parseDate '2024-03-09T12:00-05:00[America/New_York]') offset='1 days' format='yyyy-MM-dd HH:mm Z'}}`, "2024-03-10 13:00 -0400"},
	{`{{date (truncateDate (parseDate '2024-02-29T23:59:59.999-02:00') 'first hour of day') format='yyyy-MM-dd HH:mm Z'}}`, "2024-02-29 00:00 -0200"},
	{`{{dateFormat (parseDate '2024-03-01T12:30:00+03') 'HH:mm XXX'}}`, "09:30 Z"},
	{`{{date (parseDate '2024-03-09 12:00 America/New_York' format='yyyy-MM-dd HH:mm VV') offset='1 days' format='yyyy-MM-dd HH:mm Z'}}`, "2024-03-10 13:00 -0400"},
	{`{{date (parseDate '2024-03-09 12:00 America/New_York' format='yyyy-MM-dd HH:mm VV') offset='24 hours' format='yyyy-MM-dd HH:mm Z'}}`, "2024-03-10 13:00 -0400"},
	{`{{date (parseDate '2024-03-09 12:00 America/New_York' format='yyyy-MM-dd HH:mm VV') offset='1 months' format='yyyy-MM-dd HH:mm Z'}}`, "2024-04-09 13:00 -0400"},
	{`{{date (parseDate '2024-03-09 12:00 America/New_York' format='yyyy-MM-dd HH:mm VV') offset='1 years' format='yyyy-MM-dd HH:mm Z'}}`, "2025-03-09 13:00 -0400"},
	{`{{date (parseDate '2024-11-02 12:00 America/New_York' format='yyyy-MM-dd HH:mm VV') offset='1 days' format='yyyy-MM-dd HH:mm Z'}}`, "2024-11-03 11:00 -0500"},
	{`{{date (parseDate '2024-10-05 12:00 Australia/Lord_Howe' format='yyyy-MM-dd HH:mm VV') offset='1 days' format='yyyy-MM-dd HH:mm Z'}}`, "2024-10-06 12:30 +1100"},
	{`{{date (parseDate '2024-01-31 23:30 America/New_York' format='yyyy-MM-dd HH:mm VV') offset='1 months' format='yyyy-MM-dd HH:mm Z'}}`, "2024-02-29 23:30 -0500"},
	{`{{date (parseDate '2024-03-10 13:00 America/New_York' format='yyyy-MM-dd HH:mm VV') offset='-1 days' format='yyyy-MM-dd HH:mm Z'}}`, "2024-03-09 12:00 -0500"},
	{`{{date (parseDate '2024-10-27 02:30 Europe/Paris' format='yyyy-MM-dd HH:mm VV') offset='1 hours' format='yyyy-MM-dd HH:mm Z'}}`, "2024-10-27 02:30 +0100"},
	{`{{date (parseDate '2024-01-31 00:30 Asia/Tokyo' format='yyyy-MM-dd HH:mm VV') offset='1 months' format='epoch'}}`, "1709220600000"},
	{`{{date (parseDate '2024-01-31 00:30 Asia/Tokyo' format='yyyy-MM-dd HH:mm VV') offset='1 months' format='yyyy-MM-dd HH:mm Z'}}`, "2024-03-01 00:30 +0900"},
	{`{{val (parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') assign='base'}}{{base}}|{{date base format='epoch'}}`, "2024-03-09T12:00:00-05:00|1710003600789"},
	{`{{val (truncateDate (parseDate '2021-06-14T00:00:00Z') 'last day of month') assign='eom'}}{{date eom format='yyyyMMdd'}}`, "20210630"},
	{`{{val (parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') assign='base'}}{{date base format='yyyy-MM-dd HH:mm:ss.SSS Z'}}`, "2024-03-09 12:00:00.789 -0500"},
	{`{{val (parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') assign='base'}}{{val base assign='copy'}}{{date copy format='HH:mm:ss.SSS z'}}`, "12:00:00.789 EST"},
	{`{{val (parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') assign='base'}}{{dateFormat base format='HH:mm:ss.SSS Z'}}`, "17:00:00.789 +0000"},
	{`{{val null or=(parseDate '2024-03-09 12:00:00.789 America/New_York' format='yyyy-MM-dd HH:mm:ss.SSS VV') assign='base'}}{{date base format='HH:mm:ss.SSS Z'}}`, "12:00:00.789 -0500"},
	{`{{parseDate '2024-07-15 10:15 Pacific Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00-07:00"},
	{`{{parseDate '2024-07-15 10:15 Pacific Daylight Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00-07:00"},
	{`{{parseDate '2024-07-15 10:15 Pacific Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00-07:00"},
	{`{{parseDate '2024-07-15 10:15 China Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+08:00"},
	{`{{parseDate '2024-07-15 10:15 Gulf Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+04:00"},
	{`{{parseDate '2024-07-15 10:15 Chatham Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+12:45"},
	{`{{parseDate '2024-07-15 10:15 Lord Howe Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+10:30"},
	{`{{parseDate '2024-07-15 10:15 India Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+05:30"},
	{`{{parseDate '2024-07-15 10:15 Central European Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+02:00"},
	{`{{parseDate '2024-07-15 10:15 Nepal Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+05:45"},
	{`{{parseDate '2024-07-15 10:15 Eastern Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00-04:00"},
	{`{{parseDate '2024-07-15 10:15 New Zealand Daylight Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+12:00"},
	{`{{parseDate '2024-07-15 10:15 Australian Central Western Standard Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00+08:45"},
	{`{{parseDate '2024-07-15 10:15 St. Pierre & Miquelon Daylight Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00-02:00"},
	{`{{parseDate '2024-07-15 10:15 Eastern Daylight Time' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-07-15T10:15:00-04:00"},
	{`{{date (parseDate '2024-07-15 10:15 Asia/Dubai' format='yyyy-MM-dd HH:mm VV') format='zzzz'}}`, "Gulf Standard Time"},
	{`{{date (parseDate '2024-07-15 10:15 Asia/Shanghai' format='yyyy-MM-dd HH:mm VV') format='zzzz'}}`, "China Standard Time"},
	{`{{date (parseDate '2024-07-15 10:15 Australia/Lord_Howe' format='yyyy-MM-dd HH:mm VV') format='zzzz'}}`, "Lord Howe Standard Time"},
	{`{{date (parseDate '2024-07-15 10:15 Pacific/Chatham' format='yyyy-MM-dd HH:mm VV') format='zzzz'}}`, "Chatham Standard Time"},
	{`{{date (parseDate '2024-07-15 10:15 America/St_Johns' format='yyyy-MM-dd HH:mm VV') format='zzzz'}}`, "Newfoundland Daylight Time"},
	{`{{date (parseDate '2024-07-15 10:15 Pacific/Honolulu' format='yyyy-MM-dd HH:mm VV') format='zzzz'}}`, "Hawaii-Aleutian Standard Time"},
	{`{{date (parseDate '2024-07-15 10:00:00.7 Europe/Paris' format='yyyy-MM-dd HH:mm:ss.S z') format='SSS'}}`, "700"},
	{`{{parseDate '2024-01-15 10:15 Asia/Shanghai' format='yyyy-MM-dd HH:mm z'}}`, "2024-01-15T10:15:00+08:00"},
	{`{{parseDate '2024-07-15 10:15 America/New_York' format='yyyy-MM-dd HH:mm zzz'}}`, "2024-07-15T10:15:00-04:00"},
	{`{{parseDate '2024-01-15 10:15 America/New_York' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-01-15T10:15:00-05:00"},
	{`{{parseDate '2024-07-15 10:15 America/Argentina/Buenos_Aires' format='yyyy-MM-dd HH:mm z'}}`, "2024-07-15T10:15:00-03:00"},
	{`{{parseDate '2024-03-31 02:30 Europe/Paris' format='yyyy-MM-dd HH:mm z'}}`, "2024-03-31T03:30:00+02:00"},
	{`{{parseDate '2024-10-27 02:30 Europe/Paris' format='yyyy-MM-dd HH:mm zzzz'}}`, "2024-10-27T02:30:00+02:00"},
	{`{{parseDate '2024-07-15 10:15 +01:00 Europe/Paris' format='yyyy-MM-dd HH:mm XXX z'}}`, "2024-07-15T11:15:00+02:00"},
	{`{{date (parseDate '2024-07-15 10:15 Europe/Paris' format='yyyy-MM-dd HH:mm z') format='HH:mm zzzz'}}`, "10:15 Central European Summer Time"},
	{`{{parseDate '10/11/2021' format="dd/MM/yyyy"}}`, "2021-11-10T00:00:00Z"},
	{`{{parseDate '1577964091000' format="epoch"}}`, "2020-01-02T11:21:31Z"},
	{`{{dateFormat (parseDate '2020-01-01T11:11:11Z') 'full'}}`, "Wednesday, January 1, 2020"},
	{`{{parseDate '2024-02-29' format='uuuu-MM-dd'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '20240229' format='uuuuMMdd'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-060' format='uuuu-DDD'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-02-29 12:12:12+05:30' format='uuuu-MM-dd HH:mm:ssXXX'}}`, "2024-02-29T12:12:12+05:30"},
	{`{{date (parseDate '2024-02-29 12:12:12.123456' format='uuuu-MM-dd HH:mm:ss.SSSSSS') format='SSS'}}`, "123"},
	{`{{parseDate '2024-02-29 11:12:13.123456' format='yyyy-MM-dd[ HH:mm[:ss[.SSSSSS]]]'}}`, "2024-02-29T11:12:13Z"},
	{`{{parseDate '2024-02-29 11:12' format='yyyy-MM-dd[ HH:mm[:ss[.SSSSSS]]]'}}`, "2024-02-29T11:12:00Z"},
	{`{{parseDate '2024-02-29' format='yyyy-MM-dd[ HH:mm[:ss[.SSSSSS]]]'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-02-29T23:45+05:30' format="yyyy-MM-dd['T'HH:mm[:ss][XXX]]"}}`, "2024-02-29T23:45:00+05:30"},
	{`{{parseDate '2024-02-29' format="yyyy-MM-dd['T'HH:mm[:ss][XXX]]"}}`, "2024-02-29T00:00:00Z"},
	{`{{date (parseDate '2024-02-29 12:12:12+05:30' format='uuuu-MM-dd HH:mm:ssXXX') format='yyyy-MM-dd HH:mm:ss Z'}}`, "2024-02-29 12:12:12 +0530"},
	{`{{parseDate '2024-03-31 02:30 Europe/Paris' format='yyyy-MM-dd HH:mm VV'}}`, "2024-03-31T03:30:00+02:00"},
	{`{{parseDate '2024-10-27 02:30 Europe/Paris' format='yyyy-MM-dd HH:mm VV'}}`, "2024-10-27T02:30:00+02:00"},
	{`{{parseDate '2024-03-10 02:30 America/New_York' format='uuuu-MM-dd HH:mm VV'}}`, "2024-03-10T03:30:00-04:00"},
	{`{{parseDate '2024-11-03 01:30 America/New_York' format='uuuu-MM-dd HH:mm VV'}}`, "2024-11-03T01:30:00-04:00"},
	{`{{parseDate '2024-10-06 02:15 Australia/Lord_Howe' format='yyyy-MM-dd HH:mm VV'}}`, "2024-10-06T02:45:00+11:00"},
	{`{{parseDate '2024-02-29 12:12 Asia/Kathmandu' format='yyyy-MM-dd HH:mm VV'}}`, "2024-02-29T12:12:00+05:45"},
	{`{{date (parseDate '2024-02-29 12:12 Europe/Paris' format='yyyy-MM-dd HH:mm VV') format='yyyy-MM-dd HH:mm Z'}}`, "2024-02-29 12:12 +0100"},
	{`{{dateFormat (parseDate '2024-02-29 12:12 Europe/Paris' format='yyyy-MM-dd HH:mm VV') 'yyyy-MM-dd HH:mm Z'}}`, "2024-02-29 11:12 +0000"},
	{`{{parseDate '2024-03-31 12:30 +01:00 Europe/Paris' format='yyyy-MM-dd HH:mm XXX VV'}}`, "2024-03-31T13:30:00+02:00"},
	{`{{parseDate '2024-10-27 02:30 +01:00 Europe/Paris' format='yyyy-MM-dd HH:mm XXX VV'}}`, "2024-10-27T02:30:00+01:00"},
	{`{{parseDate '2024-03-01 00:05 +05' format='yyyy-MM-dd HH:mm x'}}`, "2024-03-01T00:05:00+05:00"},
	{`{{parseDate '2024-03-01 00:05 +0530' format='yyyy-MM-dd HH:mm x'}}`, "2024-03-01T00:05:00+05:30"},
	{`{{parseDate '2024-03-01 00:05 +0000' format='yyyy-MM-dd HH:mm xx'}}`, "2024-03-01T00:05:00Z"},
	{`{{parseDate '2024-03-01 00:05 +05:30' format='yyyy-MM-dd HH:mm xxx'}}`, "2024-03-01T00:05:00+05:30"},
	{`{{parseDate '2024-03-01 00:05 -023015' format='yyyy-MM-dd HH:mm xxxx'}}`, "2024-03-01T02:35:15Z"},
	{`{{parseDate '2024-03-01 00:05 +02:30:15' format='yyyy-MM-dd HH:mm xxxxx'}}`, "2024-02-29T21:34:45Z"},
	{`{{parseDate '2024-03-01 00:05 Z' format='yyyy-MM-dd HH:mm XXXX'}}`, "2024-03-01T00:05:00Z"},
	{`{{parseDate '2024-03-01 00:05 +053015' format='yyyy-MM-dd HH:mm XXXX'}}`, "2024-02-29T18:34:45Z"},
	{`{{parseDate '2024-03-01 00:05 -00:00:45' format='yyyy-MM-dd HH:mm XXXXX'}}`, "2024-03-01T00:05:45Z"},
	{`{{parseDate '2024-03-01 00:05 +02:00' format='yyyy-MM-dd HH:mm XXXXX'}}`, "2024-03-01T00:05:00+02:00"},
	{`{{parseDate '2024-02-29 43200000' format='yyyy-MM-dd A'}}`, "2024-02-29T12:00:00Z"},
	{`{{parseDate '2024-02-29 86399999999999' format='yyyy-MM-dd N'}}`, "2024-02-29T23:59:59Z"},
	{`{{date (parseDate '2024-02-29 43200123' format='yyyy-MM-dd A') format='HH:mm:ss.SSS'}}`, "12:00:00.123"},
	{`{{date (parseDate '2024-02-29 43200123456789' format='yyyy-MM-dd N') format='HH:mm:ss.SSS'}}`, "12:00:00.123"},
	{`{{date (parseDate '2024-02-29 12:34:56 456000000' format='yyyy-MM-dd HH:mm:ss n') format='HH:mm:ss.SSS'}}`, "12:34:56.456"},
	{`{{parseDate '2024-02-29 12:34:56 1' format='yyyy-MM-dd HH:mm:ss n'}}`, "2024-02-29T12:34:56Z"},
	{`{{parseDate '2024-02-29 0 -02:30' format='yyyy-MM-dd A xxx'}}`, "2024-02-29T00:00:00-02:30"},
	{`{{parseDate '2024-02-29 1' format='yyyy-MM-dd n'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-W09-5' format="YYYY-'W'ww-e"}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-W09-05' format="YYYY-'W'ww-ee"}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-01-1' format='YYYY-ww-e'}}`, "2023-12-31T00:00:00Z"},
	{`{{parseDate '2024-09-Thu' format='YYYY-ww-eee'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-09-Thursday' format='YYYY-ww-eeee'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-09-5' format='YYYY-ww-c'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-02-5-5' format='yyyy-MM-W-e'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-02-29 Thu' format='yyyy-MM-dd ccc'}}`, "2024-02-29T00:00:00Z"},
	{`{{parseDate '2024-02-29 5' format='yyyy-MM-dd e'}}`, "2024-02-29T00:00:00Z"},
}

func TestParseDateReferenceCases(t *testing.T) {
	r := templateRenderer{}
	for _, tc := range parseDateExamples {
		if got, err := r.render(tc.source, 256); err != nil || got != tc.want {
			t.Errorf("%s: got %q (%v), want %q", tc.source, got, err, tc.want)
		}
	}
}

// Cloud documents this Java Date representation. Standalone 3.13.1 emits ISO instead.
func TestCloudTruncateDateRepresentation(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{truncateDate (parseDate '2021-06-14T00:00:00Z') 'last day of month'}}`, 256)
	if err != nil || got != "Wed Jun 30 00:00:00 UTC 2021" {
		t.Fatal(got, err)
	}
}

func TestParseDateYearAndWeekday(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Stamp", "29/02/2024")
	req.Header.Set("Pattern", "dd/MM/uuuu")
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	for query, want := range map[string]string{
		`{{parseDate request.headers.Stamp format=request.headers.Pattern.first}}`: "2024-02-29T00:00:00Z",
		`{{parseDate '2024-02-29 0004' format='yyyy-MM-dd uuuu'}}`:                 "2024-02-29T00:00:00Z",
		`{{parseDate '2024 09 4' format='YYYY ww u'}}`:                             "2024-02-29T00:00:00Z",
		`{{parseDate 'uuuu 2024-02-29 4' format="'uuuu' yyyy-MM-dd u"}}`:           "2024-02-29T00:00:00Z",
		`{{parseDate '2024-02-29 00:00:00.7' format='yyyy-MM-dd HH:mm:ss.S'}}`:     "2024-02-29T00:00:00.007Z",
		`{{dateFormat (parseDate '2024-02-29' format='uuuu-MM-dd') 'uuuu'}}`:       "0004",
	} {
		if got, err := r.render(query, 256); err != nil || got != want {
			t.Errorf("%s: got %q (%v), want %q", query, got, err, want)
		}
	}
	for _, input := range []string{"2023-02-29", "2024-02-29x", "2024-13-01"} {
		if _, err := r.render("{{parseDate '"+input+"' format='uuuu-MM-dd'}}", 256); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestWireMockParseDateReference(t *testing.T) {
	checkWireMockReference(t, parseDateExamples)
}

func checkWireMockReference(t *testing.T, examples []struct{ source, want string }) {
	t.Helper()
	jar := os.Getenv("SUPERMOCK_TEST_WIREMOCK_JAR")
	home := os.Getenv("JAVA_HOME")
	if jar == "" || home == "" {
		t.Skip("requires local WireMock standalone and JDK 17")
	}
	source := filepath.Join(t.TempDir(), "DateReference.java")
	const program = `import java.util.Map;
import com.github.tomakehurst.wiremock.extension.responsetemplating.TemplateEngine;
class DateReference {
  public static void main(String[] args) {
    var engine = TemplateEngine.defaultTemplateEngine();
    for (String template : args) {
      System.out.println("RESULT:" + engine.getUncachedTemplate(template).apply(Map.of()));
    }
  }
}`
	if err := os.WriteFile(source, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-Duser.language=en", "-Duser.country=US", "-Duser.timezone=UTC", "-cp", jar, source}
	for _, tc := range examples {
		args = append(args, tc.source)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, filepath.Join(home, "bin", "java"), args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	index := 0
	for _, line := range strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n") {
		got, ok := strings.CutPrefix(line, "RESULT:")
		if !ok {
			continue
		}
		if index >= len(examples) {
			t.Fatal("unexpected extra result", got)
		}
		tc := examples[index]
		if got != tc.want {
			t.Errorf("WireMock %s: got %q, want %q", tc.source, got, tc.want)
		}
		index++
	}
	if index != len(examples) {
		t.Fatalf("received %d reference results: %s", index, output)
	}
}

func TestParseDateOptionalSections(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Pattern", "yyyy-MM-dd[ HH:mm[:ss]]")
	req.Header.Set("Stamp", "2024-02-29 13:01")
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	for source, want := range map[string]string{
		`{{parseDate request.headers.Stamp format=request.headers.Pattern.first}}`: "2024-02-29T13:01:00Z",
		`{{parseDate '2024-02-29[11:12]' format="yyyy-MM-dd'['HH:mm']'"}}`:         "2024-02-29T11:12:00Z",
		`{{parseDate '29 février 2024' format='d MMMM yyyy[ HH:mm]' locale='fr'}}`: "2024-02-29T00:00:00Z",
	} {
		if got, err := r.render(source, 256); err != nil || got != want {
			t.Errorf("%s: got %q (%v), want %q", source, got, err, want)
		}
	}
	for _, format := range []string{"yyyy-MM-dd[ HH:mm", "yyyy-MM-dd]", "yyyy-MM-dd" + strings.Repeat("[", 17) + "HH" + strings.Repeat("]", 17)} {
		if _, err := parseRequestTemplate("{{parseDate '2024-02-29' format='" + format + "'}}"); err == nil {
			t.Errorf("accepted %q", format)
		}
	}
	for _, input := range []string{"", "2024-02-29 11:", "2024-02-29 11:12:", "2024-02-29 11:12:60", "2024-02-29 11:12:13+"} {
		if _, err := r.render("{{parseDate '"+input+"' format='yyyy-MM-dd[ HH:mm[:ss]]'}}", 256); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestParseDateZoneID(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Pattern", "yyyy-MM-dd HH:mm VV")
	req.Header.Set("Stamp", "2024-12-31 23:30 America/New_York")
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	for source, want := range map[string]string{
		`{{date (parseDate request.headers.Stamp format=request.headers.Pattern.first) timezone='UTC' format='yyyy-MM-dd HH:mm'}}`: "2025-01-01 04:30",
		`{{parseDate '2024-12-31 VV' format="yyyy-MM-dd 'VV'"}}`:                                                                   "2024-12-31T00:00:00Z",
		`{{parseDate '2024-10-27 03:00 Europe/Paris' format='yyyy-MM-dd HH:mm VV'}}`:                                               "2024-10-27T03:00:00+01:00",
		`{{parseDate '2024-03-31 03:00 Europe/Paris' format='yyyy-MM-dd HH:mm VV'}}`:                                               "2024-03-31T03:00:00+02:00",
	} {
		if got, err := r.render(source, 256); err != nil || got != want {
			t.Errorf("%s: got %q (%v), want %q", source, got, err, want)
		}
	}
	for _, zone := range []string{"Local", "Missing/Zone", "../etc", "Europe/Paris trailing"} {
		if _, err := r.render("{{parseDate '2024-02-29 12:30 "+zone+"' format='yyyy-MM-dd HH:mm VV'}}", 256); err == nil {
			t.Errorf("accepted %s", zone)
		}
	}
}

func TestParseDateExtendedOffsetLimits(t *testing.T) {
	r := templateRenderer{}
	for _, tc := range []struct{ format, offset string }{
		{"x", "Z"}, {"xxx", "Z"}, {"xxxx", "Z"}, {"xxxxx", "+18:00:01"}, {"XXXX", "+006000"}, {"XXXXX", "+01:00:60"}, {"XXXXX", "+00:0001"}, {"XXXXXX", "Z"}, {"xxxxxx", "+00"},
	} {
		query := "{{parseDate '2024-02-29 11:12 " + tc.offset + "' format='yyyy-MM-dd HH:mm " + tc.format + "'}}"
		if _, err := r.render(query, 256); err == nil {
			t.Errorf("accepted %q", query)
		}
	}
	if _, err := parseRequestTemplate(`{{now format='XXXX'}}`); err == nil {
		t.Error("output accepted an input-only offset")
	}
	if got, err := r.render(`{{parseDate '2024-02-29 00:00:00.2 xxxx' format="yyyy-MM-dd HH:mm:ss.S 'xxxx'"}}`, 256); err != nil || got != "2024-02-29T00:00:00.002Z" {
		t.Fatal(got, err)
	}
}

func TestParseDateNumericTime(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Pattern", "yyyy-MM-dd N")
	req.Header.Set("Stamp", "2024-02-29 43200123456789")
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	got, err := r.render(`{{date (parseDate request.headers.Stamp format=request.headers.Pattern.first) format='epoch'}}`, 256)
	if err != nil || got != "1709208000123" {
		t.Fatal(got, err)
	}
	for _, tc := range []struct{ pattern, clock string }{{"A", "86400000"}, {"N", "86400000000000"}, {"n", "1000000000"}, {"A HH:mm", "100 12:00"}, {"A N", "1 999999"}, {"A", "-1"}, {"n", "9999999999999999999"}} {
		source := "{{parseDate '2024-02-29 " + tc.clock + "' format='yyyy-MM-dd " + tc.pattern + "'}}"
		if _, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestParseDateLocalizedWeek(t *testing.T) {
	req := httptest.NewRequest("GET", "/?lang=fr-FR", nil)
	req.Header.Set("Week", "2024-01-1")
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	for source, want := range map[string]string{
		`{{parseDate request.headers.Week format='YYYY-ww-e' locale=request.query.lang.first}}`: "2024-01-01T00:00:00Z",
		`{{parseDate request.headers.Week format='YYYY-ww-e' locale='en-US'}}`:                  "2023-12-31T00:00:00Z",
		`{{parseDate '2024-09-jeudi' format='YYYY-ww-eeee' locale='fr-FR'}}`:                    "2024-02-29T00:00:00Z",
		`{{parseDate '2024-09-четверг' format='YYYY-ww-cccc' locale='ru-RU'}}`:                  "2024-02-29T00:00:00Z",
		`{{parseDate '-1' format='epoch'}}`:                                                     "1969-12-31T23:59:59.999Z",
	} {
		if got, err := r.render(source, 256); err != nil || got != want {
			t.Errorf("%s: got %q (%v), want %q", source, got, err, want)
		}
	}
	for _, query := range []string{`{{parseDate '2024-09-0' format='YYYY-ww-e'}}`, `{{parseDate '2024-09-8' format='YYYY-ww-c'}}`, `{{parseDate '2024-02-29 3' format='yyyy-MM-dd e'}}`, `{{parseDate '2024-09-04' format='YYYY-ww-cc'}}`} {
		if _, err := r.render(query, 256); err == nil {
			t.Errorf("accepted %q", query)
		}
	}
}

func TestParseDateRegionInTextZone(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Stamp", "2024-07-15 10:15 Asia/Kathmandu")
	req.Header.Set("Pattern", "yyyy-MM-dd HH:mm z")
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	for source, want := range map[string]string{
		`{{parseDate request.headers.Stamp format=request.headers.Pattern.first}}`:                             "2024-07-15T10:15:00+05:45",
		`{{date (parseDate request.headers.Stamp format='yyyy-MM-dd HH:mm z') timezone='UTC' format='HH:mm'}}`: "04:30",
		`{{dateFormat (parseDate request.headers.Stamp format='yyyy-MM-dd HH:mm z') 'HH:mm'}}`:                 "04:30",
		`{{parseDate '2024-07-15 10:15 Europe/Paris' format='yyyy-MM-dd HH:mm zzzz' locale='fr'}}`:             "2024-07-15T10:15:00+02:00",
		`{{parseDate '2024-07-15 10:15 Europe/Paris' format="yyyy-MM-dd HH:mm 'Europe/Paris'"}}`:               "2024-07-15T10:15:00Z",
	} {
		if got, err := r.render(source, 256); err != nil || got != want {
			t.Errorf("%s: %q, %v", source, got, err)
		}
	}
	for _, source := range []string{
		`{{parseDate '2024-07-15 Europe/Paris' format='yyyy-MM-dd z'}}`,
		`{{parseDate '2024-07-15 Europe/Paris' format='yyyy-MM-dd VV'}}`,
		`{{parseDate '2024-07-15 10:15 Europe/Unknown' format='yyyy-MM-dd HH:mm z'}}`,
		`{{parseDate '2024-07-15 10:15 Europe/Paris' format='yyyy-MM-dd HH:mm Z'}}`,
		`{{parseDate '2024-07-15 10:15 Europe/Paris Asia/Tokyo' format='yyyy-MM-dd HH:mm VV z'}}`,
		`{{parseDate '2024-07-15 10:15 ../zone' format='yyyy-MM-dd HH:mm z'}}`,
	} {
		if got, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s as %s", source, got)
		}
	}
}

func TestParseDatePartialCalendar(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Pattern", "uuuu[-MM[-dd]]")
	req.Header.Set("Stamp", "2024-02")
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	got, err := r.render(`{{val (parseDate request.headers.Stamp format=request.headers.Pattern.first) assign='start'}}{{date start format='epoch'}}`, 256)
	if err != nil || got != "1706745600000" {
		t.Fatal(got, err)
	}
	for _, source := range []string{
		`{{parseDate '2024-13' format='uuuu-MM'}}`,
		`{{parseDate '2024-02' format='uuuu-MM-dd'}}`,
		`{{parseDate '2024-02 16:30' format='uuuu-MM HH:mm'}}`,
		`{{parseDate '2024-02 Europe/Paris' format='uuuu-MM VV'}}`,
		`{{parseDate '2024-02' }}`,
	} {
		if got, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
}
