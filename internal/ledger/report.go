package ledger

import (
	"fmt"
	"sort"
)

// BucketLabels are the aging buckets, counted in days since the issue a unit
// went out on. They are a bookkeeping convention, not a rule of law.
// shortcut: fixed 30/60/90 buckets; make them a setting if a user's terms differ.
var BucketLabels = [4]string{"0–30 days", "31–60 days", "61–90 days", "over 90 days"}

func bucket(days int) int {
	switch {
	case days <= 30:
		return 0
	case days <= 60:
		return 1
	case days <= 90:
		return 2
	}
	return 3
}

// TypeLine is one customer's holding of one asset type.
type TypeLine struct {
	Type          string   `json:"type"`
	Name          string   `json:"name"`
	Tagged        bool     `json:"tagged"`
	Out           int      `json:"out"`
	Buckets       [4]int   `json:"buckets"`
	Oldest        Date     `json:"oldest"`
	OldestDays    int      `json:"oldestDays"`
	ExpectedMinor Minor    `json:"expectedMinor"` // deposit taken on these units, at their issue rates
	Lost          int      `json:"lost"`
	Tags          []string `json:"tags"`
}

// CustomerLine is one customer's position.
type CustomerLine struct {
	Customer       Customer   `json:"customer"`
	Known          bool       `json:"known"`
	Lines          []TypeLine `json:"lines"`
	Out            int        `json:"out"`
	Over90         int        `json:"over90"`
	OldestDays     int        `json:"oldestDays"` // -1 when nothing is out
	HeldMinor      Minor      `json:"heldMinor"`
	ExpectedMinor  Minor      `json:"expectedMinor"`
	GapMinor       Minor      `json:"gapMinor"` // held − expected
	ForfeitedMinor Minor      `json:"forfeitedMinor"`
	LookAlikes     []string   `json:"lookAlikes"`
	Flags          []string   `json:"flags"`
}

// TypeTotal is one asset type across every customer.
type TypeTotal struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	Tagged     bool   `json:"tagged"`
	Out        int    `json:"out"`
	Lost       int    `json:"lost"`
	Registered int    `json:"registered"` // tagged only
	InYard     int    `json:"inYard"`     // tagged only; -1 for counted types, whose owned stock this tool does not know
}

// Summary is the whole register as of one day.
type Summary struct {
	AsOf           Date           `json:"asOf"`
	Buckets        [4]string      `json:"buckets"`
	Customers      []CustomerLine `json:"customers"`
	Types          []TypeTotal    `json:"types"`
	HeldMinor      Minor          `json:"heldMinor"`
	ExpectedMinor  Minor          `json:"expectedMinor"`
	ForfeitedMinor Minor          `json:"forfeitedMinor"`
	Entries        int            `json:"entries"`
}

// Summarise replays the ledger to asOf and reports every customer.
func (r *Register) Summarise(asOf Date) (*Summary, error) {
	s, err := r.Replay(asOf)
	if err != nil {
		return nil, err
	}
	sum := &Summary{AsOf: asOf, Buckets: BucketLabels, Customers: []CustomerLine{}, Types: []TypeTotal{}, Entries: len(s.Steps)}
	money := r.Currency.Format

	codes := map[string]bool{}
	for _, c := range r.Customers {
		codes[c.Code] = true
	}
	for code := range s.Customers {
		codes[code] = true
	}
	totals := map[string]*TypeTotal{}
	for _, t := range r.Types {
		tt := &TypeTotal{Type: t.Code, Name: t.Name, Tagged: t.Tagged, InYard: -1}
		if t.Tagged {
			tt.Registered = r.tagCount(t.Code)
			tt.InYard = 0
		}
		totals[t.Code] = tt
	}
	for code := range codes {
		cust, known := r.Customer(code)
		if !known {
			cust = Customer{Code: code, Name: "(not in the customer list)"}
		}
		line := CustomerLine{Customer: cust, Known: known, Lines: []TypeLine{}, OldestDays: -1,
			LookAlikes: r.LookAlikes(code), Flags: []string{}}
		if line.LookAlikes == nil {
			line.LookAlikes = []string{}
		}
		cs := s.Customers[code]
		if cs != nil {
			typeCodes := map[string]bool{}
			for t := range cs.Lots {
				typeCodes[t] = true
			}
			for t := range cs.LostQty {
				typeCodes[t] = true
			}
			for t := range typeCodes {
				at, _ := r.Type(t)
				tl := TypeLine{Type: t, Name: at.Name, Tagged: at.Tagged, OldestDays: -1, Lost: cs.LostQty[t], Tags: []string{}}
				for _, l := range cs.Lots[t] {
					days := l.Date.DaysUntil(asOf)
					tl.Out += l.Qty
					tl.Buckets[bucket(days)] += l.Qty
					tl.ExpectedMinor += Minor(int64(l.Qty) * int64(l.RateMinor))
					if tl.Oldest == "" || l.Date < tl.Oldest {
						tl.Oldest, tl.OldestDays = l.Date, days
					}
					if l.Tag != "" {
						tl.Tags = append(tl.Tags, r.label(l.Tag))
					}
				}
				if tl.Out == 0 && tl.Lost == 0 {
					continue
				}
				sort.Strings(tl.Tags)
				line.Lines = append(line.Lines, tl)
				line.Out += tl.Out
				line.Over90 += tl.Buckets[3]
				line.ExpectedMinor += tl.ExpectedMinor
				if tl.OldestDays > line.OldestDays {
					line.OldestDays = tl.OldestDays
				}
				tt := totals[t]
				if tt == nil {
					tt = &TypeTotal{Type: t, Name: "(not in the asset list)", InYard: -1}
					totals[t] = tt
				}
				tt.Out += tl.Out
				tt.Lost += tl.Lost
			}
			sort.Slice(line.Lines, func(a, b int) bool { return line.Lines[a].Type < line.Lines[b].Type })
			line.HeldMinor = cs.HeldMinor()
			line.ForfeitedMinor = cs.ForfeitedMinor
		}
		line.GapMinor = line.HeldMinor - line.ExpectedMinor
		switch {
		case line.GapMinor < 0:
			line.Flags = append(line.Flags, fmt.Sprintf("Deposit held is %s short of the %s taken at issue rates on what is out.", money(-line.GapMinor), money(line.ExpectedMinor)))
		case line.GapMinor > 0 && line.Out == 0:
			line.Flags = append(line.Flags, fmt.Sprintf("Nothing is out, but %s deposit is still held: refund it, or record why it is kept.", money(line.GapMinor)))
		case line.GapMinor > 0:
			line.Flags = append(line.Flags, fmt.Sprintf("Deposit held is %s more than the deposit taken at issue rates on what is out.", money(line.GapMinor)))
		}
		if line.Over90 > 0 {
			line.Flags = append(line.Flags, fmt.Sprintf("%d unit(s) out for over 90 days.", line.Over90))
		}
		if !known {
			line.Flags = append(line.Flags, "This code is on the ledger but not in the customer list; the data file may have been edited by hand.")
		}
		sum.HeldMinor += line.HeldMinor
		sum.ExpectedMinor += line.ExpectedMinor
		sum.ForfeitedMinor += line.ForfeitedMinor
		sum.Customers = append(sum.Customers, line)
	}
	sort.Slice(sum.Customers, func(a, b int) bool {
		x, y := sum.Customers[a], sum.Customers[b]
		if x.OldestDays != y.OldestDays {
			return x.OldestDays > y.OldestDays
		}
		if x.Out != y.Out {
			return x.Out > y.Out
		}
		return x.Customer.Code < y.Customer.Code
	})
	for k, ts := range s.Tags {
		if ts.Status != "in" {
			continue
		}
		if t, ok := r.Tag(k); ok && totals[t.Type] != nil {
			totals[t.Type].InYard++
		}
	}
	for _, tt := range totals {
		sum.Types = append(sum.Types, *tt)
	}
	sort.Slice(sum.Types, func(a, b int) bool { return sum.Types[a].Type < sum.Types[b].Type })
	return sum, nil
}

// Statement is one customer's ledger with the balance after each entry.
type Statement struct {
	Customer  Customer `json:"customer"`
	AsOf      Date     `json:"asOf"`
	Steps     []Step   `json:"steps"`
	Cancelled []Entry  `json:"cancelled"`
	HeldMinor Minor    `json:"heldMinor"`
}

// StatementFor builds a customer's statement. An unknown code is an error,
// never an empty statement that reads as "holds nothing".
func (r *Register) StatementFor(code string, asOf Date) (*Statement, error) {
	c, ok := r.Customer(code)
	if !ok {
		return nil, fmt.Errorf("there is no customer %q in this register", code)
	}
	s, err := r.Replay(asOf)
	if err != nil {
		return nil, err
	}
	st := &Statement{Customer: c, AsOf: asOf, Steps: []Step{}, Cancelled: []Entry{}}
	for _, step := range s.Steps {
		if step.Entry.Customer == c.Code {
			st.Steps = append(st.Steps, step)
		}
	}
	if cs := s.Customers[c.Code]; cs != nil {
		st.HeldMinor = cs.HeldMinor()
	}
	cancelledBy := r.CancelledBy()
	for _, e := range r.Entries {
		if e.Customer == c.Code && cancelledBy[e.ID] != "" && (asOf == "" || e.OnDate <= asOf) {
			st.Cancelled = append(st.Cancelled, e)
		}
	}
	return st, nil
}

// TagReport is where one tag is and every move it made.
type TagReport struct {
	Tag     Tag      `json:"tag"`
	State   TagState `json:"state"`
	History []Entry  `json:"history"`
}

// LookupTag answers "who has this tag". A tag that is not registered is an
// error naming it — never a reassuring "not out".
func (r *Register) LookupTag(raw string, asOf Date) (*TagReport, error) {
	t, ok := r.Tag(raw)
	if !ok {
		return nil, fmt.Errorf("tag %q is not in this tool's register: check the label, or register it under Assets", raw)
	}
	s, err := r.Replay(asOf)
	if err != nil {
		return nil, err
	}
	rep := &TagReport{Tag: t, State: *s.Tags[t.Key], History: []Entry{}}
	for _, step := range s.Steps {
		for _, k := range step.Entry.Tags {
			if k == t.Key {
				rep.History = append(rep.History, step.Entry)
			}
		}
	}
	return rep, nil
}
