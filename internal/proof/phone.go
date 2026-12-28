package proof

import (
	"fmt"
	"net/url"
	"strings"
)

// Countries the tool knows a local mobile format for. Anything else must be
// typed in international form, with + and the country code.
const (
	India       = "IN"
	Philippines = "PH"
)

// NormalisePhone turns a typed WhatsApp number into the digits-only,
// country-code-first form a wa.me link needs. A number that could be read two
// ways is refused rather than guessed, because a wrong guess sends a client's
// proof to a stranger.
//
// Accepted:
//   - international form, "+" then 8 to 15 digits (any country), with no 0
//     after +91 or +63 and exactly 10 digits after +91;
//   - "00" then the same, the international dialling prefix;
//   - India, when the default country is IN: 10 digits starting 6–9, or the
//     same after 91;
//   - the Philippines, when the default country is PH: 11 digits starting 09,
//     or 12 starting 639.
//
// Spaces, dashes, dots and brackets are ignored; any other character is refused.
func NormalisePhone(raw, defaultCountry string) (string, error) {
	typed := strings.TrimSpace(raw)
	if typed == "" {
		return "", fmt.Errorf("no WhatsApp number was typed")
	}
	plus := strings.HasPrefix(typed, "+")
	var digits strings.Builder
	for i, r := range typed {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
		case r == '+' && i == 0:
		default:
			return "", fmt.Errorf("%q is not a phone number: it has %q in it", typed, string(r))
		}
	}
	d := digits.String()
	if !plus && strings.HasPrefix(d, "00") {
		plus, d = true, d[2:]
	}
	if plus {
		if len(d) < 8 || len(d) > 15 || d[0] == '0' {
			return "", fmt.Errorf("%q is not a full international number: after + it needs the country code and 8 to 15 digits in all", typed)
		}
		// wa.me wants no trunk 0 after the country code, and every Indian number is 10 digits after +91.
		if (strings.HasPrefix(d, "91") || strings.HasPrefix(d, "63")) && d[2] == '0' {
			return "", fmt.Errorf("%q has a 0 after +%s: leave it out (+%s %s)", typed, d[:2], d[:2], strings.TrimLeft(d[2:], "0"))
		}
		if strings.HasPrefix(d, "91") && len(d) != 12 {
			return "", fmt.Errorf("%q is not an Indian number: after +91 it needs exactly 10 digits, and it has %d", typed, len(d)-2)
		}
		return d, nil
	}
	// The two local forms overlap: a bare 10-digit Indian mobile starting 9 is
	// also a valid Philippine number without its 0, and 0 + an Indian mobile
	// looks like a Philippine 09XX number. So each country accepts only the
	// form that cannot be the other's.
	switch defaultCountry {
	case India:
		if len(d) == 12 && strings.HasPrefix(d, "91") {
			d = d[2:]
		}
		if len(d) == 10 && d[0] >= '6' && d[0] <= '9' {
			return "91" + d, nil
		}
		return "", fmt.Errorf("%q is not an Indian mobile number as this tool reads one: type the 10 digits without a leading 0 (98765 43210), or + and the country code for any number", typed)
	case Philippines:
		if len(d) == 12 && strings.HasPrefix(d, "639") {
			return d, nil
		}
		if len(d) == 11 && strings.HasPrefix(d, "09") {
			return "63" + d[1:], nil
		}
		return "", fmt.Errorf("%q is not a Philippine mobile number as this tool reads one: type it as 0917 123 4567, or + and the country code for any number", typed)
	}
	return "", fmt.Errorf("%q has no country code: type it with + and the country code", typed)
}

// WhatsAppURL is a click-to-chat link that opens WhatsApp on the studio's own
// device with the message filled in. Opening it sends nothing; the person
// still presses send.
func WhatsAppURL(phone, text string) string {
	// QueryEscape writes spaces as "+", which WhatsApp would show literally in some clients.
	return "https://wa.me/" + phone + "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

// ShowPhone writes a normalised number back in a form a person can check by
// eye: +91 98765 43210, +63 917 123 4567, or + and the digits for others.
func ShowPhone(d string) string {
	switch {
	case len(d) == 12 && strings.HasPrefix(d, "91"):
		return "+91 " + d[2:7] + " " + d[7:]
	case len(d) == 12 && strings.HasPrefix(d, "63"):
		return "+63 " + d[2:5] + " " + d[5:8] + " " + d[8:]
	}
	return "+" + d
}
