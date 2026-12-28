package ledger

import (
	"strings"
	"testing"
)

func TestParseMinorAcceptsWellFormedAmounts(t *testing.T) {
	cases := map[string]Minor{
		"150":          15000,
		"150.5":        15050,
		"150.05":       15005,
		".5":           50,
		"1,000":        100000,
		"1,00,000":     10000000, // Indian grouping
		"100,000":      10000000, // international grouping
		"12,34,567.89": 123456789,
		"1,234,567":    123456700,
		"₹ 2,500":      250000,
		"₱1,250.50":    125050,
		"Rs.300":       30000,
		"0":            0,
	}
	for in, want := range cases {
		got, err := ParseMinor(in)
		if err != nil || got != want {
			t.Errorf("ParseMinor(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// Trap 25: stripping commas turned "1,5" into 15 and "1,00,00" into 10,000.
func TestParseMinorRefusesBadCommas(t *testing.T) {
	for _, in := range []string{"1,5", "80,50", "1,00,00", "1000,00", ",100", "1,,000", "12,3456", "150,"} {
		_, err := ParseMinor(in)
		if err == nil {
			t.Errorf("ParseMinor(%q) accepted a malformed comma", in)
			continue
		}
		if !strings.Contains(err.Error(), in) {
			t.Errorf("ParseMinor(%q) error does not say what was typed: %v", in, err)
		}
	}
}

func TestParseMinorRefusesOtherNonsense(t *testing.T) {
	for _, in := range []string{"", "  ", "-5", "1.234", "1.2.3", "abc", "1e5", "12 000", "99999999999", "1.", "0x10"} {
		if got, err := ParseMinor(in); err == nil {
			t.Errorf("ParseMinor(%q) = %d, want an error", in, got)
		}
	}
}

func TestMinorString(t *testing.T) {
	for m, want := range map[Minor]string{0: "0.00", 5: "0.05", 15050: "150.50", -1999: "-19.99"} {
		if got := m.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", m, got, want)
		}
	}
}

func TestParseCurrency(t *testing.T) {
	if c, err := ParseCurrency(" php "); err != nil || c.Symbol != "₱" {
		t.Fatalf("PHP: %v %v", c, err)
	}
	if _, err := ParseCurrency("USD"); err == nil {
		t.Fatal("USD should be refused, not defaulted")
	}
}

func TestCurrencyFormat(t *testing.T) {
	inr, php := Currencies()[0], Currencies()[1]
	for m, want := range map[Minor]string{0: "₹0.00", 99999: "₹999.99", 100000: "₹1,000.00", 1234567890: "₹1,23,45,678.90", -15000000: "-₹1,50,000.00"} {
		if got := inr.Format(m); got != want {
			t.Errorf("INR %d = %q, want %q", m, got, want)
		}
	}
	if got := php.Format(1234567890); got != "₱12,345,678.90" {
		t.Errorf("PHP = %q", got)
	}
}
