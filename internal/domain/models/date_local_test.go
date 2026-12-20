package models

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

type dateMatchExample struct {
	zone, expected, input, format string
	match                         bool
}

var localDateMatches = []dateMatchExample{
	{"America/New_York", "2024-03-10T07:30Z", "2024-03-10T02:30", "", true},
	{"America/New_York", "2024-03-10T06:30Z", "2024-03-10T02:30", "", false},
	{"America/New_York", "2024-03-10T07:30:12.123456789Z", "2024-03-10T02:30:12.123456789", "", true},
	{"America/New_York", "2024-03-10T07:30Z", "2024-03-10 02:30", "yyyy-MM-dd HH:mm", true},
	{"Europe/Paris", "2024-10-27T00:30Z", "2024-10-27T02:30", "", true},
	{"Europe/Paris", "2024-10-27T01:30Z", "2024-10-27T02:30", "", false},
	{"Australia/Lord_Howe", "2024-04-06T14:45Z", "2024-04-07T01:45", "", true},
	{"Pacific/Apia", "2011-12-30T10:00Z", "2011-12-30", "", true},
	{"America/New_York", "2024-03-10T02:30", "2024-03-10T02:30-07:00", "", true},
	{"Europe/Paris", "2024-10-27T01:30Z", "2024-10-27T02:30+01:00", "", true},
}

func checkDateMatches(t *testing.T, examples []dateMatchExample) {
	t.Helper()
	for _, tc := range examples {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		m, err := compileDate(nil, nil, &tc.expected, tc.format, "", DateAdjustment{})
		if err != nil {
			t.Errorf("%+v: %v", tc, err)
			continue
		}
		if got := m.matchesIn(tc.input, time.Time{}, loc); got != tc.match {
			t.Errorf("%+v got %v", tc, got)
		}
	}
}
func TestLocalDateMatches(t *testing.T)         { checkDateMatches(t, localDateMatches) }
func TestWireMockLocalDateMatches(t *testing.T) { checkDateReference(t, localDateMatches) }

// Check the same fixtures against WireMock without changing time.Local in the Go process.
func checkDateReference(t *testing.T, examples []dateMatchExample) {
	t.Helper()
	jar, home := os.Getenv("SUPERMOCK_TEST_WIREMOCK_JAR"), os.Getenv("JAVA_HOME")
	if jar == "" || home == "" {
		t.Skip("requires WireMock standalone and JDK 17")
	}
	source := filepath.Join(t.TempDir(), "MatcherReference.java")
	const program = `import java.util.TimeZone;
import com.github.tomakehurst.wiremock.matching.EqualToDateTimePattern;
class MatcherReference {
 public static void main(String[] args) {
   for (int i = 0; i < args.length; i += 5) {
     TimeZone.setDefault(TimeZone.getTimeZone(args[i]));
     var matcher = new EqualToDateTimePattern(args[i+1]);
     if (!args[i+3].isEmpty()) matcher.actualFormat(args[i+3]);
     if (matcher.match(args[i+2]).isExactMatch() != Boolean.parseBoolean(args[i+4]))
       throw new AssertionError("Unexpected result for " + args[i+2] + " in " + args[i]);
   }
 }
}`
	if err := os.WriteFile(source, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-Duser.language=en", "-Duser.country=US", "-cp", jar, source}
	for _, tc := range examples {
		args = append(args, tc.zone, tc.expected, tc.input, tc.format, strconv.FormatBool(tc.match))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, filepath.Join(home, "bin", "java"), args...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

var regionalDateMatches = []dateMatchExample{
	{"UTC", "2024-03-10T07:30Z", "2024-03-10 02:30 America/New_York", "yyyy-MM-dd HH:mm VV", true},
	{"UTC", "2024-03-10T07:30Z", "2024-03-10 02:30 America/New_York", "yyyy-MM-dd HH:mm z", true},
	{"UTC", "2024-10-27T00:30Z", "2024-10-27 02:30 Europe/Paris", "yyyy-MM-dd HH:mm zzz", true},
	{"UTC", "2024-10-27T00:30Z", "2024-10-27 02:30 Central European Standard Time", "yyyy-MM-dd HH:mm zzzz", true},
	{"UTC", "2024-10-27T01:30Z", "2024-10-27 02:30 Europe/Paris +01:00", "yyyy-MM-dd HH:mm VV XXX", true},
	{"UTC", "2024-10-27T02:30Z", "2024-10-27 02:30 Europe/Paris Z", "yyyy-MM-dd HH:mm VV XXX", true},
	{"UTC", "2024-10-27T02:30", "2024-10-27 02:30 Europe/Paris Z", "yyyy-MM-dd HH:mm VV XXX", true},
	{"UTC", "2024-10-27T00:00Z", "2024-10-27 Europe/Paris", "yyyy-MM-dd[ HH:mm] VV", true},
	{"America/New_York", "2024-10-27T04:00Z", "2024-10-27 +04:00", "yyyy-MM-dd XXX", true},
	{"UTC", "2024-03-10T02:30", "2024-03-10 02:30 America/New_York", "yyyy-MM-dd HH:mm VV", true},
	{"UTC", "2024-03-10T03:30", "2024-03-10T02:30-05:00[America/New_York]", "", true},
	{"UTC", "2024-01-01T00:00Z", "2024-01-01 00:00 Invalid/Zone", "yyyy-MM-dd HH:mm VV", false},
}

func TestRegionalDateMatches(t *testing.T)         { checkDateMatches(t, regionalDateMatches) }
func TestWireMockRegionalDateMatches(t *testing.T) { checkDateReference(t, regionalDateMatches) }
