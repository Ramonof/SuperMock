package numberlocale

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const maxDigits = 16384
const MaxOptionDigits = 2048

type Options struct {
	MinInteger, MaxInteger, MinFraction, MaxFraction *int
	Grouping                                         *bool
	Rounding                                         string
}

var decimalInput = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

type decimal struct {
	digits   string // unsigned coefficient with no leading or trailing zeroes
	point    int    // decimal point relative to the first digit
	negative bool
}

func parseDecimal(text string) (decimal, error) {
	text = strings.TrimSpace(text)
	if len(text) > maxDigits || !decimalInput.MatchString(text) {
		return decimal{}, errors.New("numberFormat requires a finite decimal number")
	}
	d := decimal{negative: text[0] == '-'}
	text = strings.TrimLeft(text, "+-")
	power := 0
	if i := strings.IndexAny(text, "Ee"); i >= 0 {
		var err error
		power, err = strconv.Atoi(text[i+1:])
		if err != nil || power > maxDigits || power < -maxDigits {
			return d, errors.New("decimal exponent exceeds format limit")
		}
		text = text[:i]
	}
	whole, frac, _ := strings.Cut(text, ".")
	raw := whole + frac
	significant := strings.TrimLeft(raw, "0")
	if significant == "" {
		d.digits = "0"
		d.point = 1
		return d, nil
	}
	d.digits = strings.TrimRight(significant, "0")
	d.point = len(whole) - (len(raw) - len(significant)) + power
	return d, nil
}

func ValidRounding(mode string) bool {
	switch mode {
	case "", "half_even", "up", "down", "half_up", "half_down", "ceiling", "floor":
		return true
	}
	return false
}

// Round the coefficient to cut digits before localization or grouping.
func rounded(d decimal, cut int, mode string) string {
	if cut >= len(d.digits) {
		return d.digits + strings.Repeat("0", cut-len(d.digits))
	}
	kept := d.digits[:max(0, cut)]
	if d.digits == "0" {
		return "0"
	}
	half := -1
	if cut >= 0 {
		switch digit := d.digits[cut]; {
		case digit > '5' || digit == '5' && cut+1 < len(d.digits):
			half = 1
		case digit == '5':
			half = 0
		}
	}
	odd := len(kept) > 0 && kept[len(kept)-1]%2 == 1
	away := false
	switch mode {
	case "up":
		away = true
	case "ceiling":
		away = !d.negative
	case "floor":
		away = d.negative
	case "half_up":
		away = half >= 0
	case "half_down":
		away = half > 0
	case "", "half_even":
		away = half > 0 || half == 0 && odd
	}
	if !away {
		if kept == "" {
			return "0"
		}
		return kept
	}
	digits := []byte(kept)
	for i := len(digits) - 1; i >= 0; i-- {
		if digits[i] < '9' {
			digits[i]++
			return string(digits)
		}
		digits[i] = '0'
	}
	return "1" + string(digits)
}

func (s *symbols) localize(text string) string {
	if s.zero == '0' {
		return text
	}
	return strings.Map(func(r rune) rune { return s.zero + r - '0' }, text)
}

func setBounds(minimum, maximum *int, lower, upper *int) {
	if upper != nil {
		*maximum = *upper
		*minimum = min(*minimum, *upper)
	}
	if lower != nil {
		*minimum = *lower
		*maximum = max(*maximum, *lower)
	}
}

func Format(text, style, locale string, options Options) (string, error) {
	s, err := lookup(locale)
	if err != nil {
		return "", err
	}
	source := style
	switch strings.ToLower(style) {
	case "", "default", "integer":
		source = s.decimalPattern
	case "currency":
		source = s.currencyPattern
	case "percent":
		source = s.percentPattern
	}
	p, err := s.pattern(source)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(style, "integer") {
		p.minFrac = 0
		p.maxFrac = 0
	}
	mode := strings.ToLower(options.Rounding)
	if !ValidRounding(mode) {
		return "", errors.New("invalid decimal rounding mode")
	}
	for _, v := range []*int{options.MinInteger, options.MaxInteger, options.MinFraction, options.MaxFraction} {
		if v != nil && (*v < 0 || *v > MaxOptionDigits) {
			return "", errors.New("invalid decimal digit limit")
		}
	}
	setBounds(&p.minInt, &p.maxInt, options.MinInteger, options.MaxInteger)
	setBounds(&p.minFrac, &p.maxFrac, options.MinFraction, options.MaxFraction)
	if options.Grouping != nil && !*options.Grouping {
		p.group = 0
	}
	d, err := parseDecimal(text)
	if err != nil {
		return "", err
	}
	if d.digits != "0" {
		d.point += p.shift
		if p.exponentDigits == 0 && d.point >= maxDigits {
			return "", errors.New("formatted number exceeds digit limit")
		}
	}
	return s.format(d, p, mode), nil
}

func (s *symbols) format(d decimal, p pattern, mode string) string {
	suffix := ""
	if p.exponentDigits > 0 {
		precision := p.maxInt + p.maxFrac
		if precision > 0 && len(d.digits) > precision {
			value := rounded(d, precision, mode)
			d.point += len(value) - precision
			d.digits = strings.TrimRight(value, "0")
		}
		before := p.minInt
		minSignificant := p.minInt + p.minFrac
		if p.maxInt > p.minInt && p.maxInt > 1 {
			before = 1 + ((d.point-1)%p.maxInt+p.maxInt)%p.maxInt
		}
		exponent := d.point - before
		if d.digits == "0" {
			exponent = 0
		}
		d.point = before
		p.minInt = before
		p.minFrac = max(0, minSignificant-before)
		p.maxFrac = max(p.minFrac, len(d.digits)-before)
		suffix = s.exponent
		if exponent < 0 {
			suffix += s.minus
			exponent = -exponent
		}
		exp := strconv.Itoa(exponent)
		suffix += s.localize(strings.Repeat("0", max(0, p.exponentDigits-len(exp))) + exp)
	}
	scaled := rounded(d, d.point+p.maxFrac, mode)
	if len(scaled) <= p.maxFrac {
		scaled = strings.Repeat("0", p.maxFrac+1-len(scaled)) + scaled
	}
	split := len(scaled) - p.maxFrac
	whole := strings.TrimLeft(scaled[:split], "0")
	if len(whole) > p.maxInt {
		whole = whole[len(whole)-p.maxInt:]
	}
	whole = strings.Repeat("0", max(0, p.minInt-len(whole))) + whole
	fraction := strings.TrimRight(scaled[split:], "0")
	fraction += strings.Repeat("0", max(0, p.minFrac-len(fraction)))
	if whole == "" && fraction == "" {
		whole = "0"
	}
	point, group := s.point, s.group
	if p.money {
		point, group = s.moneyPoint, s.moneyGroup
	}
	affix := p.positive
	if d.negative {
		affix = p.negative
	}
	var out strings.Builder
	out.WriteString(affix.prefix)
	for i, c := range whole {
		if p.group > 0 && i > 0 && (len(whole)-i)%p.group == 0 {
			out.WriteString(group)
		}
		out.WriteRune(s.zero + c - '0')
	}
	if fraction != "" || p.forcePoint {
		out.WriteString(point)
		out.WriteString(s.localize(fraction))
	}
	out.WriteString(suffix)
	out.WriteString(affix.suffix)
	return out.String()
}
