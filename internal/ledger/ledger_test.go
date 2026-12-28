package ledger

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 6, 30, 10, 0, 0, 0, time.UTC)

const today Date = "2026-06-30"

// fixture: a counted crate at a ₹150 deposit, a tagged 14.2 kg cylinder at
// ₹2,000, and two customers.
func fixture(t *testing.T) *Register {
	t.Helper()
	r := New()
	ok(r.PutType(AssetType{Code: "CRATE-24", Name: "24-bottle crate", DepositMinor: 15000}))
	ok(r.PutType(AssetType{Code: "LPG 14.2", Name: "14.2 kg cylinder", Tagged: true, DepositMinor: 200000}))
	labels, _ := TagRun("CYL-", 1, 5, 4)
	if _, err := r.AddTags("lpg142", labels, "2026-01-01"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Customer{{Code: "RAVI", Name: "Ravi Stores, Hosur"}, {Code: "ANNA", Name: "Anna Dairy"}} {
		if _, _, err := r.PutCustomer(c); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// ok fails the test (by panic) on an error, so a call can sit inline.
func ok[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func add(t *testing.T, r *Register, d Draft) Entry {
	t.Helper()
	e, err := r.Append(d, today, now)
	if err != nil {
		t.Fatalf("append %+v: %v", d, err)
	}
	return e
}

func refuse(t *testing.T, r *Register, d Draft, want string) {
	t.Helper()
	before, _ := json.Marshal(r)
	_, err := r.Append(d, today, now)
	if err == nil {
		t.Fatalf("append %+v was accepted, want refusal mentioning %q", d, want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("append %+v: error %q does not mention %q", d, err, want)
	}
	after, _ := json.Marshal(r)
	if string(before) != string(after) {
		t.Fatal("a refused entry changed the register")
	}
}

func line(t *testing.T, s *Summary, cust, typ string) TypeLine {
	t.Helper()
	for _, c := range s.Customers {
		if c.Customer.Code == cust {
			for _, l := range c.Lines {
				if l.Type == typ {
					return l
				}
			}
		}
	}
	t.Fatalf("no line for %s %s", cust, typ)
	return TypeLine{}
}

func custLine(t *testing.T, s *Summary, cust string) CustomerLine {
	t.Helper()
	for _, c := range s.Customers {
		if c.Customer.Code == cust {
			return c
		}
	}
	t.Fatalf("no customer %s", cust)
	return CustomerLine{}
}

// Hazard 1: one thing typed two ways. Codes and tags match with case, spaces
// and punctuation removed, and a duplicate customer name is refused.
func TestOneThingTypedTwoWaysIsOneThing(t *testing.T) {
	r := fixture(t)
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "ravi", Type: "crate 24", Qty: 10, Deposit: "0"})
	add(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "R-A-V-I", Type: "CRATE24", Qty: 4, Deposit: "0"})
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "Ravi", Type: "LPG-14.2", Tags: []string{"cyl 0001", "CYL0002"}})
	s := ok(r.Summarise(today))
	if got := line(t, s, "RAVI", "CRATE24").Out; got != 6 {
		t.Fatalf("crates out = %d, want 6", got)
	}
	if got := line(t, s, "RAVI", "LPG142").Tags; !reflect.DeepEqual(got, []string{"CYL-0001", "CYL-0002"}) {
		t.Fatalf("tags = %v", got)
	}
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0003", "cyl 3"}}, "not in this register")
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0003", "cyl-0003"}}, "scanned twice")
	if _, _, err := r.PutCustomer(Customer{Code: "RS2", Name: "RAVI STORES hosur"}); err == nil {
		t.Fatal("a second customer with the same name once punctuation is removed was accepted")
	}
	if _, err := r.AddTags("LPG142", []string{"cyl-0001"}, today); err == nil {
		t.Fatal("re-registering CYL-0001 under another spelling was accepted")
	}
	_, look, err := r.PutCustomer(Customer{Code: "RAVIS", Name: "Ravi Store, Hosur"})
	if err != nil || !reflect.DeepEqual(look, []string{"RAVI"}) {
		t.Fatalf("look-alikes = %v, %v; want RAVI shown", look, err)
	}
}

// Hazard 2: aging must come from the issue each unit went out on, cleared
// oldest first, and the expected deposit from the rate frozen on that issue.
//
// Hand calculation: 10 crates on 1 Jan at ₹150, then the rate goes to ₹200,
// 10 more on 1 Mar. 10 come back on 5 Mar: FIFO clears the January lot, so
// the refund is 10 x 150 = ₹1,500 and the 10 left date from 1 Mar. As of
// 15 Apr that is 45 days (31–60 bucket) and ₹2,000 of deposit at issue rates.
// Collected 1,500 + 2,000 = 3,500, refunded 1,500, held ₹2,000: no gap.
func TestFIFOAgingAndFrozenRates(t *testing.T) {
	r := fixture(t)
	add(t, r, Draft{Kind: "issue", OnDate: "2026-01-01", Customer: "RAVI", Type: "CRATE24", Qty: 10})
	ok(r.PutType(AssetType{Code: "CRATE24", Name: "24-bottle crate", DepositMinor: 20000}))
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "CRATE24", Qty: 10})
	ret := add(t, r, Draft{Kind: "return", OnDate: "2026-03-05", Customer: "RAVI", Type: "CRATE24", Qty: 10})
	if ret.DepositMinor != 150000 || !ret.DepositFromRate {
		t.Fatalf("refund = %d (from rate %v), want 150000", ret.DepositMinor, ret.DepositFromRate)
	}
	s := ok(r.Summarise("2026-04-15"))
	l := line(t, s, "RAVI", "CRATE24")
	if l.Out != 10 || l.Oldest != "2026-03-01" || l.OldestDays != 45 || l.Buckets != [4]int{0, 10, 0, 0} || l.ExpectedMinor != 200000 {
		t.Fatalf("line = %+v", l)
	}
	c := custLine(t, s, "RAVI")
	if c.HeldMinor != 200000 || c.GapMinor != 0 {
		t.Fatalf("held %d gap %d", c.HeldMinor, c.GapMinor)
	}
	// Changing the rate again reprices nothing already out.
	ok(r.PutType(AssetType{Code: "CRATE24", Name: "24-bottle crate", DepositMinor: 99900}))
	if got := line(t, ok(r.Summarise("2026-04-15")), "RAVI", "CRATE24").ExpectedMinor; got != 200000 {
		t.Fatalf("expected deposit changed to %d after a rate edit", got)
	}
	// Bucket edges: 30 days is 0–30, 31 is 31–60, 90 is 61–90, 91 is over 90.
	for asOf, want := range map[Date]int{"2026-03-31": 0, "2026-04-01": 1, "2026-05-30": 2, "2026-05-31": 3} {
		if got := line(t, ok(r.Summarise(asOf)), "RAVI", "CRATE24").Buckets; got[want] != 10 {
			t.Errorf("as of %s buckets %v, want all 10 in bucket %d", asOf, got, want)
		}
	}
}

// Hazard 2b (trap 16): a late-recorded or out-of-order entry gives the same
// totals as one recorded on time.
func TestReplayOrderDoesNotChangeTotals(t *testing.T) {
	drafts := []Draft{
		{Kind: "issue", OnDate: "2026-02-01", Customer: "RAVI", Type: "CRATE24", Qty: 20},
		{Kind: "issue", OnDate: "2026-02-10", Customer: "RAVI", Type: "CRATE24", Qty: 5, Deposit: "500"},
		{Kind: "return", OnDate: "2026-02-15", Customer: "RAVI", Type: "CRATE24", Qty: 22},
		{Kind: "issue", OnDate: "2026-02-15", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0001"}},
		{Kind: "lost", OnDate: "2026-04-01", Customer: "RAVI", Type: "CRATE24", Qty: 1},
	}
	inOrder := fixture(t)
	for _, d := range drafts {
		add(t, inOrder, d)
	}
	// Reverse order fails on the return (nothing out yet), so record the
	// same facts in an order a busy depot might: the issues typed in late.
	late := fixture(t)
	for _, i := range []int{0, 3, 1} {
		add(t, late, drafts[i])
	}
	// Same day, typed return first then issue: the issue still replays first.
	sameDay := fixture(t)
	add(t, sameDay, drafts[0])
	add(t, sameDay, Draft{Kind: "issue", OnDate: "2026-02-15", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0001"}})
	add(t, sameDay, Draft{Kind: "issue", OnDate: "2026-02-10", Customer: "RAVI", Type: "CRATE24", Qty: 5, Deposit: "500"})
	for _, r := range []*Register{late, sameDay} {
		add(t, r, drafts[2])
		add(t, r, drafts[4])
	}
	want := ok(inOrder.Summarise(today))
	for name, r := range map[string]*Register{"late": late, "same-day": sameDay} {
		got := ok(r.Summarise(today))
		a, _ := json.Marshal(want.Customers)
		b, _ := json.Marshal(got.Customers)
		if string(a) != string(b) {
			t.Fatalf("%s order gave different totals:\n%s\n%s", name, a, b)
		}
	}
	// Hand check: 20 + 5 out, all at the frozen rate of ₹150 a crate (the ₹500
	// typed for the 5 is what was collected, not a new rate). 22 back FIFO, 1
	// lost from the 3 left: 2 out from 10 Feb, ₹300 at issue rates.
	l := line(t, want, "RAVI", "CRATE24")
	if l.Out != 2 || l.Lost != 1 || l.Oldest != "2026-02-10" || l.ExpectedMinor != 30000 {
		t.Fatalf("line = %+v", l)
	}
	c := custLine(t, want, "RAVI")
	// collected 3000 + 500 + 2000 (cylinder) = 5500. The blank refund is the
	// deposit taken on the crates cleared: 20 from 1 Feb (3000) and 2 of the
	// 5 from 10 Feb, which carried ₹100 each (200) = 3200. The lost crate is
	// one more of those: forfeited 100 → held 2200. Expected at issue rates
	// 2 x 150 + 2000 = 2300, so ₹100 short: the 2 crates still out were taken
	// at ₹100 against the ₹150 rate.
	if c.HeldMinor != 220000 || c.ForfeitedMinor != 10000 || c.ExpectedMinor != 230000 || c.GapMinor != -10000 {
		t.Fatalf("held %d forfeited %d expected %d gap %d", c.HeldMinor, c.ForfeitedMinor, c.ExpectedMinor, c.GapMinor)
	}
}

// Hazard 3: deposits cannot go below what is held, and a refusal changes nothing.
func TestDepositCannotGoBelowHeld(t *testing.T) {
	r := fixture(t)
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "ANNA", Type: "CRATE24", Qty: 10, Deposit: "1,000"})
	// rate says 10 x 150 = 1,500 but only 1,000 was collected
	refuse(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "ANNA", Type: "CRATE24", Qty: 10, Deposit: "1,500"}, "only ₹1,000.00 deposit is held")
	refuse(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "ANNA", Type: "CRATE24", Qty: 10, Deposit: "1000.01"}, "only ₹1,000.00")
	refuse(t, r, Draft{Kind: "deposit_out", OnDate: "2026-03-02", Customer: "ANNA", Deposit: "1,500"}, "only ₹1,000.00")
	refuse(t, r, Draft{Kind: "deposit_in", OnDate: "2026-03-02", Customer: "ANNA"}, "amount above nought")
	s := ok(r.Summarise(today))
	c := custLine(t, s, "ANNA")
	if c.GapMinor != -50000 || len(c.Flags) == 0 || !strings.Contains(c.Flags[0], "₹500.00 short") {
		t.Fatalf("gap %d flags %v", c.GapMinor, c.Flags)
	}
	add(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "ANNA", Type: "CRATE24", Qty: 10, Deposit: "900"})
	c = custLine(t, ok(r.Summarise(today)), "ANNA")
	if c.Out != 0 || c.HeldMinor != 10000 || !strings.Contains(strings.Join(c.Flags, " "), "Nothing is out, but ₹100.00") {
		t.Fatalf("after return: %+v", c)
	}
}

// Hazard 1b / 5: a tag can be with one customer only, a lost tag cannot go
// out again, and an unknown tag is an error, not "not out".
func TestTagsHaveOneHolder(t *testing.T) {
	r := fixture(t)
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0001"}})
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-02", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001"}}, "already out with RAVI")
	refuse(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001"}, Deposit: "0"}, "is with RAVI")
	refuse(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0002"}, Deposit: "0"}, "not out with anyone")
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-02", Customer: "RAVI", Type: "CRATE24", Tags: []string{"CYL-0002"}}, "counted, not tagged")
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-02", Customer: "RAVI", Type: "LPG142", Qty: 2, Tags: []string{"CYL-0002"}}, "quantity says 2")
	lost := add(t, r, Draft{Kind: "lost", OnDate: "2026-05-01", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0001"}})
	if lost.DepositMinor != 200000 {
		t.Fatalf("forfeit %d", lost.DepositMinor)
	}
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-05-02", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001"}}, "written off as lost")
	rep := ok(r.LookupTag("cyl 0001", today))
	if rep.State.Status != "lost" || len(rep.History) != 2 {
		t.Fatalf("tag report %+v", rep)
	}
	if _, err := r.LookupTag("CYL-9999", today); err == nil || !strings.Contains(err.Error(), "not in this tool's register") {
		t.Fatalf("unknown tag: %v", err)
	}
	// Found again: cancel the loss, the tag is back with RAVI and the forfeit undone.
	add(t, r, Draft{Kind: "cancel", OnDate: "2026-05-03", Cancels: lost.ID, Reason: "found at the godown"})
	rep = ok(r.LookupTag("CYL-0001", today))
	if rep.State.Status != "out" || rep.State.Customer != "RAVI" {
		t.Fatalf("after cancel: %+v", rep.State)
	}
	s := ok(r.Summarise(today))
	for _, tt := range s.Types {
		if tt.Type == "LPG142" && (tt.Registered != 5 || tt.Out != 1 || tt.InYard != 4 || tt.Lost != 0) {
			t.Fatalf("type totals %+v", tt)
		}
		if tt.Type == "CRATE24" && tt.InYard != -1 {
			t.Fatalf("counted type claims a yard count: %+v", tt)
		}
	}
}

// Hazard 4 (trap 4): corrections are new entries; a cancel that would break a
// later entry is refused; nothing is ever edited or deleted.
func TestCancelIsAnEntryAndMustReplay(t *testing.T) {
	r := fixture(t)
	iss := add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "CRATE24", Qty: 10})
	ret := add(t, r, Draft{Kind: "return", OnDate: "2026-03-05", Customer: "RAVI", Type: "CRATE24", Qty: 6})
	refuse(t, r, Draft{Kind: "cancel", OnDate: "2026-03-06", Cancels: iss.ID, Reason: "wrong customer"}, "cancel that one first")
	refuse(t, r, Draft{Kind: "cancel", OnDate: "2026-03-06", Cancels: ret.ID}, "has to say why")
	refuse(t, r, Draft{Kind: "cancel", OnDate: "2026-03-06", Cancels: "E-99999", Reason: "x"}, "no entry")
	c := add(t, r, Draft{Kind: "cancel", OnDate: "2026-03-06", Cancels: ret.ID, Reason: "typed 6, was 4"})
	refuse(t, r, Draft{Kind: "cancel", OnDate: "2026-03-06", Cancels: ret.ID, Reason: "again"}, "already cancelled by "+c.ID)
	refuse(t, r, Draft{Kind: "cancel", OnDate: "2026-03-06", Cancels: c.ID, Reason: "undo"}, "itself a cancellation")
	add(t, r, Draft{Kind: "return", OnDate: "2026-03-05", Customer: "RAVI", Type: "CRATE24", Qty: 4})
	if len(r.Entries) != 4 {
		t.Fatalf("%d entries, want all 4 kept", len(r.Entries))
	}
	st := ok(r.StatementFor("ravi", today))
	if len(st.Steps) != 2 || len(st.Cancelled) != 1 || st.Steps[1].Balance["CRATE24"] != 6 || st.HeldMinor != 90000 {
		t.Fatalf("statement %+v", st)
	}
	if _, err := r.StatementFor("NOBODY", today); err == nil {
		t.Fatal("an unknown customer gave a statement")
	}
}

func TestDatesAreChecked(t *testing.T) {
	r := fixture(t)
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-07-01", Customer: "RAVI", Type: "CRATE24", Qty: 1}, "in the future")
	refuse(t, r, Draft{Kind: "issue", OnDate: "", Customer: "RAVI", Type: "CRATE24", Qty: 1}, "date it happened")
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-02-30", Customer: "RAVI", Type: "CRATE24", Qty: 1}, "not a date")
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-10", Customer: "RAVI", Type: "CRATE24", Qty: 5})
	// a return dated before the issue cannot replay
	refuse(t, r, Draft{Kind: "return", OnDate: "2026-03-09", Customer: "RAVI", Type: "CRATE24", Qty: 5}, "holds 0 CRATE24")
	refuse(t, r, Draft{Kind: "return", OnDate: "2026-03-11", Customer: "RAVI", Type: "CRATE24", Qty: 6}, "holds 5 CRATE24")
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-10", Customer: "NOBODY", Type: "CRATE24", Qty: 1}, "no customer")
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-10", Customer: "RAVI", Type: "KEG", Qty: 1}, "no asset type")
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-10", Customer: "RAVI", Type: "CRATE24", Qty: 0}, "quantity from 1")
	refuse(t, r, Draft{Kind: "swap", OnDate: "2026-03-10"}, "not an entry")
	e := r.Entries[0]
	if e.RecordedAt != now || e.OnDate != "2026-03-10" {
		t.Fatalf("recorded %v on %v", e.RecordedAt, e.OnDate)
	}
	// as-of replay ignores later entries
	if s := ok(r.Summarise("2026-03-09")); len(custLine(t, s, "RAVI").Lines) != 0 {
		t.Fatal("an entry after the as-of day was counted")
	}
}

func TestTaggedFlagLockedOnceUsed(t *testing.T) {
	r := fixture(t)
	if _, err := r.PutType(AssetType{Code: "LPG142", Name: "x", Tagged: false}); err == nil {
		t.Fatal("a type with tags switched to counted")
	}
	if _, err := r.AddTags("CRATE24", []string{"C1"}, today); err == nil {
		t.Fatal("tags were added to a counted type")
	}
}

func TestWithinOne(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"RAVISTORE", "RAVISTORES", true}, {"ANNA", "ANA", true}, {"ANNA", "ANNB", true}, {"ANNA", "BNNB", false}, {"AB", "ABCD", false}, {"", "A", true}} {
		if got := withinOne(c.a, c.b); got != c.want {
			t.Errorf("withinOne(%q,%q) = %v", c.a, c.b, got)
		}
	}
}

func TestCSVEscapesFormulas(t *testing.T) {
	r := fixture(t)
	must3(t, r, Customer{Code: "EVIL", Name: "=HYPERLINK(\"x\")"})
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "EVIL", Type: "CRATE24", Qty: 2})
	out := string(OutstandingCSV(ok(r.Summarise(today)), r.Currency))
	if strings.Contains(out, ",=HYPERLINK") || !strings.Contains(out, "'=HYPERLINK") {
		t.Fatalf("formula not escaped:\n%s", out)
	}
	if !strings.Contains(out, "deposit_held_INR") {
		t.Fatal("money columns do not name the currency")
	}
}

func must3(t *testing.T, r *Register, c Customer) {
	t.Helper()
	if _, _, err := r.PutCustomer(c); err != nil {
		t.Fatal(err)
	}
}

func TestRulesCarrySources(t *testing.T) {
	for _, rule := range Rules() {
		if rule.Verified && (!strings.HasPrefix(rule.Source, "https://") || rule.Checked == "") {
			t.Errorf("rule %s is marked verified without a source and date", rule.ID)
		}
	}
}
