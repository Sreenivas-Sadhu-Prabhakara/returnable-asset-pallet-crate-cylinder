package ledger

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Minor is money as an int64 count of minor units: paise in India, centavos
// in the Philippines. There is no float anywhere in this tool's money path.
// A deposit ledger is added up over thousands of crates and cylinders, and a
// drifting float would land in an argument with a customer over a refund.
type Minor int64

// MinorPerMajor is 100 in both markets: 100 paise to the rupee, 100 centavos to the peso.
const MinorPerMajor int64 = 100

// MaxMinor caps any one amount at one hundred crore major units, so a
// mistyped deposit cannot overflow when multiplied by a quantity.
const MaxMinor Minor = 1_000_000_000 * 100

// String renders minor units as a plain decimal with two places, no symbol
// and no grouping, which is what a CSV wants.
func (m Minor) String() string {
	v := int64(m)
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/MinorPerMajor, v%MinorPerMajor)
}

var (
	plainDigits   = regexp.MustCompile(`^[0-9]+$`)
	groupedIntl   = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+$`)          // 100,000 · 1,234,567
	groupedIndian = regexp.MustCompile(`^[0-9]{1,2}(,[0-9]{2})*,[0-9]{3}$`) // 1,00,000 · 12,34,567
)

// ParseMinor reads a non-negative amount typed by a person — "150",
// "1,250.50", "₹1,00,000" — into minor units, exactly.
//
// A comma is accepted only as a well-formed thousands separator, in Indian
// (1,00,000) or international (100,000) grouping. Anything else — "1,5",
// "80,50", "1,00,00" — is refused with what was typed, because stripping the
// commas would silently turn a decimal comma or a slip into a much larger sum.
// More than two decimal places is refused rather than rounded.
func ParseMinor(raw string) (Minor, error) {
	s := strings.TrimSpace(raw)
	for _, p := range []string{"₹", "₱", "Rs.", "Rs", "INR", "PHP", "PhP"} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimSpace(strings.TrimPrefix(s, p))
			break
		}
	}
	if s == "" {
		return 0, fmt.Errorf("no amount was typed")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative; type the amount without a minus sign", raw)
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if strings.Contains(whole, ",") {
		if !groupedIntl.MatchString(whole) && !groupedIndian.MatchString(whole) {
			return 0, fmt.Errorf("%q has a comma that is not a thousands separator; use a full stop for decimals (1.50) and group digits as 1,00,000 or 100,000", raw)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !plainDigits.MatchString(whole) {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if hasFrac {
		if frac == "" || !plainDigits.MatchString(frac) {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		if len(frac) > 2 {
			return 0, fmt.Errorf("%q has more than two decimal places; amounts are in whole paise or centavos", raw)
		}
	}
	if len(whole) > 10 {
		return 0, fmt.Errorf("%q is larger than this tool will handle", raw)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	var f int64
	if hasFrac {
		f, _ = strconv.ParseInt(frac+strings.Repeat("0", 2-len(frac)), 10, 64)
	}
	out := Minor(w*MinorPerMajor + f)
	if out > MaxMinor {
		return 0, fmt.Errorf("%q is larger than this tool will handle", raw)
	}
	return out, nil
}

// Currency is the one currency a register is kept in. The tool converts nothing.
type Currency struct {
	Code   string `json:"code"`
	Symbol string `json:"symbol"`
	Minor  string `json:"minor"`
}

// Currencies are the two markets this tool was written for.
func Currencies() []Currency {
	return []Currency{
		{Code: "INR", Symbol: "₹", Minor: "paise"},
		{Code: "PHP", Symbol: "₱", Minor: "centavos"},
	}
}

// ParseCurrency accepts INR or PHP and refuses anything else loudly.
func ParseCurrency(code string) (Currency, error) {
	want := strings.ToUpper(strings.TrimSpace(code))
	for _, c := range Currencies() {
		if c.Code == want {
			return c, nil
		}
	}
	return Currency{}, fmt.Errorf("%q is not a currency this tool knows: use INR or PHP", code)
}

// Format prints an amount for a person: symbol, digit grouping (Indian lakh
// grouping for rupees, thousands for pesos) and two decimals.
func (c Currency) Format(m Minor) string {
	sign, v := "", int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	whole := strconv.FormatInt(v/MinorPerMajor, 10)
	if len(whole) > 3 {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		step := 3
		if c.Code == "INR" {
			step = 2
		}
		var parts []string
		for len(head) > step {
			parts = append([]string{head[len(head)-step:]}, parts...)
			head = head[:len(head)-step]
		}
		parts = append([]string{head}, parts...)
		whole = strings.Join(parts, ",") + "," + tail
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, c.Symbol, whole, v%MinorPerMajor)
}
