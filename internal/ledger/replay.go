package ledger

import (
	"fmt"
	"sort"
)

// Lot is a quantity of one asset type standing against a customer since one
// issue. Untagged returns clear lots oldest first (FIFO): which crate came
// back cannot be known, and FIFO is the convention that does not make an old
// debt look newer by hiding it behind a recent delivery. A tagged lot is one
// tag.
type Lot struct {
	EntryID   string `json:"entryId"`
	Date      Date   `json:"date"`
	Qty       int    `json:"qty"`
	RateMinor Minor  `json:"rateMinor"`
	// PaidMinor is the deposit actually taken on the units still in this lot.
	// A blank refund or forfeit gives back this, not quantity x RateMinor: a
	// waived or negotiated deposit must not be paid out of another asset's.
	PaidMinor Minor  `json:"paidMinor"`
	Tag       string `json:"tag,omitempty"`
}

// CustState is one customer's position, derived by replay and never stored.
type CustState struct {
	Lots            map[string][]Lot `json:"lots"` // by asset type, oldest first
	LostQty         map[string]int   `json:"lostQty"`
	CollectedMinor  Minor            `json:"collectedMinor"`
	DepositInMinor  Minor            `json:"depositInMinor"`
	RefundedMinor   Minor            `json:"refundedMinor"`
	ForfeitedMinor  Minor            `json:"forfeitedMinor"`
	DepositOutMinor Minor            `json:"depositOutMinor"`
}

// HeldMinor is the deposit money the business is holding for this customer.
func (c *CustState) HeldMinor() Minor {
	return c.CollectedMinor + c.DepositInMinor - c.RefundedMinor - c.ForfeitedMinor - c.DepositOutMinor
}

// Out is the quantity of one type the customer holds.
func (c *CustState) Out(typeCode string) int {
	n := 0
	for _, l := range c.Lots[typeCode] {
		n += l.Qty
	}
	return n
}

// TagState is where one tag is.
type TagState struct {
	Status   string `json:"status"` // in, out, lost
	Customer string `json:"customer,omitempty"`
	Since    Date   `json:"since,omitempty"`
	EntryID  string `json:"entryId,omitempty"`
}

// Step is one applied entry and the customer's position right after it.
type Step struct {
	Entry     Entry          `json:"entry"`
	Balance   map[string]int `json:"balance"`
	HeldMinor Minor          `json:"heldMinor"`
}

// State is the ledger replayed up to a day.
type State struct {
	Customers map[string]*CustState
	Tags      map[string]*TagState
	Steps     []Step
}

func (s *State) cust(code string) *CustState {
	c, ok := s.Customers[code]
	if !ok {
		c = &CustState{Lots: map[string][]Lot{}, LostQty: map[string]int{}}
		s.Customers[code] = c
	}
	return c
}

// Replay derives every balance from the entries, up to and including asOf
// (blank = everything). Cancelled entries and the cancel entries are skipped.
// Order is by asserted date, then deposits in, issues, returns, losses,
// deposits out, then by the order they were recorded; so a late-recorded
// entry gives the same totals as one recorded on time.
func (r *Register) Replay(asOf Date) (*State, error) {
	return replay(r, r.Entries, asOf)
}

// replay works on entries in place, so Append sees a deposit it filled in.
func replay(r *Register, entries []Entry, asOf Date) (*State, error) {
	cancelled := map[string]bool{}
	for _, e := range entries {
		if e.Kind == KindCancel {
			cancelled[e.Cancels] = true
		}
	}
	order := make([]*Entry, 0, len(entries))
	for i := range entries {
		e := &entries[i]
		if e.Kind == KindCancel || cancelled[e.ID] || (asOf != "" && e.OnDate > asOf) {
			continue
		}
		order = append(order, e)
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := order[a], order[b]
		if x.OnDate != y.OnDate {
			return x.OnDate < y.OnDate
		}
		if x.rank() != y.rank() {
			return x.rank() < y.rank()
		}
		return x.Seq < y.Seq
	})

	s := &State{Customers: map[string]*CustState{}, Tags: map[string]*TagState{}}
	for _, t := range r.Tags {
		s.Tags[t.Key] = &TagState{Status: "in"}
	}
	for _, e := range order {
		if err := s.apply(r, e); err != nil {
			return nil, fmt.Errorf("entry %s (%s, %s, %s): %w", e.ID, e.Kind, e.OnDate, e.Customer, err)
		}
		c := s.cust(e.Customer)
		bal := map[string]int{}
		for t := range c.Lots {
			bal[t] = c.Out(t)
		}
		s.Steps = append(s.Steps, Step{Entry: *e, Balance: bal, HeldMinor: c.HeldMinor()})
	}
	return s, nil
}

func (s *State) apply(r *Register, e *Entry) error {
	c := s.cust(e.Customer)
	money := r.Currency.Format
	switch e.Kind {
	case KindDepositIn:
		c.DepositInMinor += e.DepositMinor
		return nil
	case KindDepositOut:
		if e.DepositMinor > c.HeldMinor() {
			return fmt.Errorf("refunds %s but only %s deposit is held for this customer on that date", money(e.DepositMinor), money(c.HeldMinor()))
		}
		c.DepositOutMinor += e.DepositMinor
		return nil
	case KindIssue:
		if len(e.Tags) > 0 {
			n := Minor(len(e.Tags))
			for i, k := range e.Tags {
				ts := s.Tags[k]
				if ts == nil {
					return fmt.Errorf("tag %s is not in this register", r.label(k))
				}
				// The deposit is split evenly; the first tags carry any odd paise.
				paid := e.DepositMinor / n
				if Minor(i) < e.DepositMinor%n {
					paid++
				}
				switch ts.Status {
				case "out":
					return fmt.Errorf("tag %s is already out with %s since %s (%s)", r.label(k), ts.Customer, ts.Since, ts.EntryID)
				case "lost":
					return fmt.Errorf("tag %s was written off as lost in %s; cancel that entry if it was found", r.label(k), ts.EntryID)
				}
				*ts = TagState{Status: "out", Customer: e.Customer, Since: e.OnDate, EntryID: e.ID}
				c.Lots[e.Type] = append(c.Lots[e.Type], Lot{EntryID: e.ID, Date: e.OnDate, Qty: 1, RateMinor: e.RateMinor, PaidMinor: paid, Tag: k})
			}
		} else {
			c.Lots[e.Type] = append(c.Lots[e.Type], Lot{EntryID: e.ID, Date: e.OnDate, Qty: e.Qty, RateMinor: e.RateMinor, PaidMinor: e.DepositMinor})
		}
		c.CollectedMinor += e.DepositMinor
		return nil
	case KindReturn, KindLost:
		due, err := s.take(r, c, e)
		if err != nil {
			return err
		}
		if e.autoDeposit {
			e.DepositMinor, e.DepositFromRate, e.autoDeposit = due, true, false
		}
		verb := "refunds"
		if e.Kind == KindLost {
			verb = "forfeits"
		}
		if e.DepositMinor > c.HeldMinor() {
			hint := ""
			if e.DepositFromRate {
				hint = fmt.Sprintf(" (%s is the deposit taken on these units; type the amount actually %s)", money(due), map[Kind]string{KindReturn: "refunded", KindLost: "forfeited"}[e.Kind])
			}
			return fmt.Errorf("%s %s but only %s deposit is held for this customer on that date%s", verb, money(e.DepositMinor), money(c.HeldMinor()), hint)
		}
		if e.Kind == KindReturn {
			c.RefundedMinor += e.DepositMinor
		} else {
			c.ForfeitedMinor += e.DepositMinor
			c.LostQty[e.Type] += e.Qty
		}
		return nil
	}
	return fmt.Errorf("cannot replay a %s entry", e.Kind)
}

// take removes the units an entry brings back (or writes off) from the
// customer's lots and returns the deposit that was taken on them. A partial
// take gets its share of the lot's deposit rounded down to the paisa; the
// lot's last unit carries the remainder, so a lot's deposit goes out once,
// exactly.
func (s *State) take(r *Register, c *CustState, e *Entry) (Minor, error) {
	lots := c.Lots[e.Type]
	var due Minor
	if len(e.Tags) > 0 {
		for _, k := range e.Tags {
			ts := s.Tags[k]
			if ts == nil {
				return 0, fmt.Errorf("tag %s is not in this register", r.label(k))
			}
			if ts.Status != "out" || ts.Customer != e.Customer {
				switch ts.Status {
				case "out":
					return 0, fmt.Errorf("tag %s is with %s since %s (%s), not with %s", r.label(k), ts.Customer, ts.Since, ts.EntryID, e.Customer)
				case "lost":
					return 0, fmt.Errorf("tag %s was already written off as lost in %s", r.label(k), ts.EntryID)
				}
				return 0, fmt.Errorf("tag %s is not out with anyone on that date", r.label(k))
			}
			for i, l := range lots {
				if l.Tag == k {
					due += l.PaidMinor
					lots = append(lots[:i:i], lots[i+1:]...)
					break
				}
			}
			if e.Kind == KindLost {
				*ts = TagState{Status: "lost", Customer: e.Customer, Since: e.OnDate, EntryID: e.ID}
			} else {
				*ts = TagState{Status: "in"}
			}
		}
		c.Lots[e.Type] = lots
		return due, nil
	}
	held := c.Out(e.Type)
	if e.Qty > held {
		return 0, fmt.Errorf("%s holds %d %s on that date, not %d; record the missing issue first, or check the customer", e.Customer, held, e.Type, e.Qty)
	}
	left := e.Qty
	for left > 0 {
		l := &lots[0]
		n := min(left, l.Qty)
		q := Minor(l.Qty)
		share := l.PaidMinor/q*Minor(n) + l.PaidMinor%q*Minor(n)/q // floor(paid*n/q) without overflow
		due += share
		l.PaidMinor -= share
		l.Qty -= n
		left -= n
		if l.Qty == 0 {
			lots = lots[1:]
		}
	}
	c.Lots[e.Type] = append([]Lot{}, lots...)
	return due, nil
}

// label is how a person wrote a tag; the key is only for matching.
func (r *Register) label(key string) string {
	if t, ok := r.Tag(key); ok {
		return t.Label
	}
	return key
}
