package ledger

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
)

// cell stops a name such as "=HYPERLINK(...)" from running as a formula when
// the CSV is opened in a spreadsheet.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// OutstandingCSV is one row per customer per asset type, as of the summary day.
// Money columns are major units with two decimals, named with the currency.
func OutstandingCSV(sum *Summary, cur Currency) []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"as_of", "customer_code", "customer_name", "asset_type", "out",
		"0_30_days", "31_60_days", "61_90_days", "over_90_days", "oldest_issue", "lost",
		"deposit_at_issue_rates_" + cur.Code, "deposit_held_" + cur.Code, "held_minus_expected_" + cur.Code})
	for _, c := range sum.Customers {
		if len(c.Lines) == 0 {
			_ = w.Write([]string{string(sum.AsOf), cell(c.Customer.Code), cell(c.Customer.Name), "", "0", "0", "0", "0", "0", "", "0",
				"0.00", c.HeldMinor.String(), c.GapMinor.String()})
			continue
		}
		for i, l := range c.Lines {
			held, gap := "", ""
			if i == 0 { // customer-level money once, not repeated per type, so a column sum is right
				held, gap = c.HeldMinor.String(), c.GapMinor.String()
			}
			_ = w.Write([]string{string(sum.AsOf), cell(c.Customer.Code), cell(c.Customer.Name), cell(l.Type), strconv.Itoa(l.Out),
				strconv.Itoa(l.Buckets[0]), strconv.Itoa(l.Buckets[1]), strconv.Itoa(l.Buckets[2]), strconv.Itoa(l.Buckets[3]),
				string(l.Oldest), strconv.Itoa(l.Lost), l.ExpectedMinor.String(), held, gap})
		}
	}
	w.Flush()
	return b.Bytes()
}

// StatementCSV is a customer's ledger with the balance after each entry.
func StatementCSV(st *Statement, cur Currency, types []AssetType, label func(string) string) []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	head := []string{"entry", "date", "recorded_at", "kind", "asset_type", "qty", "tags", "deposit_" + cur.Code, "deposit_from_rate", "challan", "note"}
	for _, t := range types {
		head = append(head, "balance_"+t.Code)
	}
	head = append(head, "deposit_held_after_"+cur.Code)
	_ = w.Write(head)
	for _, s := range st.Steps {
		e := s.Entry
		row := []string{e.ID, string(e.OnDate), e.RecordedAt.Format("2006-01-02 15:04 MST"), string(e.Kind), cell(e.Type),
			strconv.Itoa(e.Qty), cell(strings.Join(labels(e.Tags, label), " ")), e.DepositMinor.String(), strconv.FormatBool(e.DepositFromRate),
			cell(e.Challan), cell(e.Note)}
		for _, t := range types {
			row = append(row, strconv.Itoa(s.Balance[t.Code]))
		}
		row = append(row, s.HeldMinor.String())
		_ = w.Write(row)
	}
	w.Flush()
	return b.Bytes()
}

func labels(keys []string, label func(string) string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = label(k)
	}
	return out
}

// TagLabel is the label a person wrote for a tag key, for exports.
func (r *Register) TagLabel(key string) string { return r.label(key) }
