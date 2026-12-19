// Package datelocale provides ISO calendar symbols from the JDK 17 CLDR data.
// The accompanying CLDR license is in internal/services/rest/numberlocale.
package datelocale

import (
	_ "embed"
	"errors"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/language"
)

//go:generate java -Dfile.encoding=UTF-8 -Djava.locale.providers=CLDR Generate.java
//go:embed locales.tsv
var table string

type period struct {
	minute int
	label  string
}

// Locale is shared by all requests for the same set of CLDR symbols.
type Locale struct {
	zones                            func() *zoneProfile
	styles, months, days, ampm, eras []string
	periods                          []period
	first                            time.Weekday
	minimum                          int
}

var locales = func() map[string]*Locale {
	data := map[string]*Locale{}
	profiles := zoneProfiles()
	for _, row := range strings.Split(strings.TrimSuffix(table, "\n"), "\n") {
		f := strings.Split(strings.TrimSuffix(row, "\r"), "\t")
		loc := &Locale{styles: f[1:21], months: f[21:69], days: f[69:97], ampm: f[97:99], eras: f[99:105], first: time.Weekday(f[106][0] - '0'), minimum: int(f[107][0] - '0')}
		for _, entry := range strings.Split(f[105], "|") {
			if start, label, ok := strings.Cut(entry, ":"); ok {
				m, _ := strconv.Atoi(start)
				loc.periods = append(loc.periods, period{m, label})
			}
		}
		for _, tag := range strings.Fields(f[0]) {
			// Calendar symbols may be identical even when zone labels differ.
			regional := *loc
			regional.zones = profiles[tag]
			data[strings.ToLower(tag)] = &regional
		}
	}
	return data
}()

func Lookup(raw string) (*Locale, error) {
	if raw == "" {
		return locales["en-us"], nil
	}
	if len(raw) <= 128 {
		key := strings.ToLower(strings.ReplaceAll(raw, "_", "-"))
		if l := locales[key]; l != nil {
			return l, nil
		}
		if tag, err := language.Parse(key); err == nil {
			for ; tag != language.Und; tag = tag.Parent() {
				if l := locales[strings.ToLower(tag.String())]; l != nil {
					return l, nil
				}
			}
		}
	}
	return nil, errors.New("unknown date locale")
}

func style(name string) int {
	switch name {
	case "full":
		return 0
	case "long":
		return 1
	case "medium":
		return 2
	case "short":
		return 3
	}
	return -1
}
func IsStyle(name string) bool { return style(name) >= 0 }

// Pattern selects CLDR's date and optional time combination, including the
// locale-specific order, punctuation and literal words joining them.
func (l *Locale) Pattern(date, clock string) string {
	if l == nil {
		l = locales["en-us"]
	}
	if !IsStyle(date) || clock != "" && !IsStyle(clock) {
		return ""
	}
	return l.styles[5*style(date)+style(clock)+1]
}

// Names returns calendar labels in numeric order. Weekdays start on Sunday.
// Callers must not change these shared slices.
func (l *Locale) Names(field byte, width int) []string {
	if l == nil {
		l = locales["en-us"]
	}
	index := 0
	if width >= 4 {
		index++
	}
	if field == 'L' || field == 'c' {
		index += 2
	}
	switch field {
	case 'L', 'M':
		return l.months[12*index : 12*(index+1)]
	case 'c', 'E', 'e':
		return l.days[7*index : 7*(index+1)]
	case 'a':
		return l.ampm
	case 'G':
		switch width {
		case 4:
			return l.eras[2:4]
		case 5:
			return l.eras[4:6]
		}
		return l.eras[:2]
	}
	return nil
}

func (l *Locale) Period(t time.Time) string {
	if l != nil {
		minute := t.Hour()*60 + t.Minute()
		for i := len(l.periods) - 1; i >= 0; i-- {
			if minute >= l.periods[i].minute {
				return l.periods[i].label
			}
		}
	}
	return l.Names('a', 1)[t.Hour()/12]
}
