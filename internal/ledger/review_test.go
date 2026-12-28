package ledger

import (
	"strings"
	"testing"
)

// Review bug 1: a blank refund or forfeit must be the deposit actually taken on
// the units cleared, not quantity x the type's rate drawn from the customer's
// whole deposit. Before the fix, a negotiated ₹4,000 for two ₹2,500-rate
// cylinders refunded ₹2,500 for one, and crates issued with no deposit
// refunded ₹150 each out of the cylinder deposit.
func TestBlankRefundIsTheDepositTakenOnThoseUnits(t *testing.T) {
	r := fixture(t)
	ok(r.PutType(AssetType{Code: "LPG142", Name: "14.2 kg cylinder", Tagged: true, DepositMinor: 250000}))

	// Two cylinders at a negotiated ₹4,000 together: ₹2,000 each was taken.
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001", "CYL-0002"}, Deposit: "4,000"})
	ret := add(t, r, Draft{Kind: "return", OnDate: "2026-03-10", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001"}})
	if ret.DepositMinor != 200000 || !ret.DepositFromRate {
		t.Fatalf("refund for one cylinder = %d, want 200000 (what was taken on it)", ret.DepositMinor)
	}

	// A cylinder with its full ₹2,500 deposit, and 10 crates with none taken.
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0003"}})
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "CRATE24", Qty: 10, Deposit: "0"})
	crates := add(t, r, Draft{Kind: "return", OnDate: "2026-03-10", Customer: "RAVI", Type: "CRATE24", Qty: 10})
	if crates.DepositMinor != 0 {
		t.Fatalf("crates with no deposit taken refunded %d out of the cylinder deposit", crates.DepositMinor)
	}
	c := custLine(t, ok(r.Summarise(today)), "RAVI")
	if c.HeldMinor != 250000 || c.GapMinor != 0 {
		t.Fatalf("cylinder deposit after the crate return: held %d gap %d, want 250000 and 0", c.HeldMinor, c.GapMinor)
	}

	// A lost cylinder forfeits what was taken on it, so the GST mark carries the right figure.
	lost := add(t, r, Draft{Kind: "lost", OnDate: "2026-03-11", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0002"}})
	if lost.DepositMinor != 200000 {
		t.Fatalf("forfeit = %d, want 200000", lost.DepositMinor)
	}
	if a := custLine(t, ok(r.Summarise(today)), "ANNA"); a.HeldMinor != 0 || a.ForfeitedMinor != 200000 {
		t.Fatalf("ANNA held %d forfeited %d", a.HeldMinor, a.ForfeitedMinor)
	}
}

// The share of a lot's deposit for a partial return is rounded down to the
// paisa, and the lot's last unit carries the remainder: ₹100 on 3 crates comes
// back as ₹33.33 + ₹33.33 + ₹33.34, never more or less than ₹100 in all.
func TestPartialReturnsShareALotsDepositExactly(t *testing.T) {
	r := fixture(t)
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "CRATE24", Qty: 3, Deposit: "100"})
	var got []Minor
	for _, d := range []string{"2026-03-02", "2026-03-03", "2026-03-04"} {
		got = append(got, add(t, r, Draft{Kind: "return", OnDate: d, Customer: "RAVI", Type: "CRATE24", Qty: 1}).DepositMinor)
	}
	if got[0] != 3333 || got[1] != 3333 || got[2] != 3334 {
		t.Fatalf("refunds %v, want [3333 3333 3334]", got)
	}
	if c := custLine(t, ok(r.Summarise(today)), "RAVI"); c.HeldMinor != 0 {
		t.Fatalf("held %d after every crate came back", c.HeldMinor)
	}
	// Two tags sharing an odd paisa: ₹0.03 on 2 cylinders splits 2 + 1.
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0004", "CYL-0005"}, Deposit: "0.03"})
	a := add(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0004"}})
	b := add(t, r, Draft{Kind: "return", OnDate: "2026-03-02", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0005"}})
	if a.DepositMinor+b.DepositMinor != 3 {
		t.Fatalf("tag refunds %d + %d, want 3 in all", a.DepositMinor, b.DepositMinor)
	}
}

// A standing security deposit taken on its own is not refunded crate by crate:
// it stays held, and is flagged once nothing is out.
func TestStandingDepositIsNotRefundedPerReturn(t *testing.T) {
	r := fixture(t)
	add(t, r, Draft{Kind: "deposit_in", OnDate: "2026-03-01", Customer: "RAVI", Deposit: "5,000"})
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "RAVI", Type: "CRATE24", Qty: 20, Deposit: "0"})
	ret := add(t, r, Draft{Kind: "return", OnDate: "2026-03-05", Customer: "RAVI", Type: "CRATE24", Qty: 20})
	if ret.DepositMinor != 0 {
		t.Fatalf("return refunded %d of the standing deposit", ret.DepositMinor)
	}
	c := custLine(t, ok(r.Summarise(today)), "RAVI")
	if c.HeldMinor != 500000 || !strings.Contains(strings.Join(c.Flags, " "), "Nothing is out, but ₹5,000.00") {
		t.Fatalf("held %d flags %v", c.HeldMinor, c.Flags)
	}
}

// Review bug 2: a tag that comes back from one customer can go out to another
// on the same day. Before the fix every same-day issue replayed before every
// return, so the issue was refused as "already out" with the customer who had
// just returned it.
func TestTagTurnsAroundOnTheSameDay(t *testing.T) {
	r := fixture(t)
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-01", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001"}})
	add(t, r, Draft{Kind: "return", OnDate: "2026-03-05", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001"}})
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-05", Customer: "RAVI", Type: "LPG142", Tags: []string{"CYL-0001"}})
	rep := ok(r.LookupTag("CYL-0001", today))
	if rep.State.Status != "out" || rep.State.Customer != "RAVI" || rep.State.Since != "2026-03-05" {
		t.Fatalf("tag state %+v, want out with RAVI since 2026-03-05", rep.State)
	}
	if a := custLine(t, ok(r.Summarise(today)), "ANNA"); a.Out != 0 || a.HeldMinor != 0 {
		t.Fatalf("ANNA still shows %d out, %d held", a.Out, a.HeldMinor)
	}
	// A delivery refused at the door: out and back to the same customer that day.
	add(t, r, Draft{Kind: "issue", OnDate: "2026-03-06", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0002"}})
	add(t, r, Draft{Kind: "return", OnDate: "2026-03-06", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0002"}})
	// Typed in an impossible order, it is still refused, naming the holder.
	refuse(t, r, Draft{Kind: "issue", OnDate: "2026-03-07", Customer: "ANNA", Type: "LPG142", Tags: []string{"CYL-0001"}}, "already out with RAVI")
}
