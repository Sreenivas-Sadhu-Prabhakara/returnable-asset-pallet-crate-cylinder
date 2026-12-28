// Package ledger is the pure logic of the returnable asset ledger: who holds
// how many pallets, crates, cylinders and kegs, since when, and how much
// deposit stands against them. Nothing here touches the disk or the network.
package ledger

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Key is the matching form of any code a person types: a customer code, an
// asset-type code, a tag. Case, spaces and punctuation are removed, so
// "CYL-0001", "cyl 0001" and "Cyl0001" are one tag and "Sharma Dairy" and
// "SHARMA-DAIRY" are one customer. Two spellings of one thing silently
// becoming two things is how a ledger reports a customer clear while the
// cylinder sits under their twin.
func Key(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

// Date is a calendar day as YYYY-MM-DD. That form sorts as text in date order.
type Date string

// ParseDate refuses anything that is not a real calendar day.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", fmt.Errorf("%q is not a date; use YYYY-MM-DD", raw)
	}
	return Date(s), nil
}

// DaysUntil counts whole days from d to later.
func (d Date) DaysUntil(later Date) int {
	a, _ := time.Parse("2006-01-02", string(d))
	b, _ := time.Parse("2006-01-02", string(later))
	return int(b.Sub(a).Hours() / 24)
}

// Today is the calendar day in the machine's local zone, taken when called.
func Today() Date { return Date(time.Now().Format("2006-01-02")) }

// AssetType is one kind of returnable asset. Tagged types (cylinders, kegs)
// are tracked tag by tag; untagged types (crates, pallets) by count.
type AssetType struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Tagged bool   `json:"tagged"`
	// DepositMinor is the deposit per unit applied to NEW issues. Each issue
	// keeps its own copy, so changing this does not reprice what is already out.
	DepositMinor Minor `json:"depositMinor"`
}

// Tag is one physical tagged asset: the code on its QR label.
type Tag struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Type    string `json:"type"`
	AddedOn Date   `json:"addedOn"`
}

// Customer is whoever holds assets: a retailer, a household, a site.
type Customer struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Note string `json:"note"`
}

// Kind is what an entry records.
type Kind string

const (
	KindIssue      Kind = "issue"       // assets go out to a customer; deposit collected
	KindReturn     Kind = "return"      // assets come back; deposit refunded
	KindLost       Kind = "lost"        // assets written off as not coming back; deposit forfeited
	KindDepositIn  Kind = "deposit_in"  // deposit received with no movement
	KindDepositOut Kind = "deposit_out" // deposit refunded with no movement
	KindCancel     Kind = "cancel"      // supersedes an earlier entry with nothing
)

// Kinds lists every kind, for the interface's explicit option values.
func Kinds() []Kind {
	return []Kind{KindIssue, KindReturn, KindLost, KindDepositIn, KindDepositOut, KindCancel}
}

func parseKind(raw string) (Kind, error) {
	for _, k := range Kinds() {
		if string(k) == strings.TrimSpace(raw) {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not an entry this tool records", raw)
}

// rank orders entries within one day. Money and counted stock come in before
// they go out, so a same-day issue and return of crates replay the same
// whatever order they were typed in. Tagged moves share one rank and keep the
// order they were recorded in: a cylinder can come back from one customer and
// go out to another that day, and only the recording order says which came first.
func (e *Entry) rank() int {
	if len(e.Tags) > 0 {
		return 2
	}
	switch e.Kind {
	case KindDepositIn:
		return 0
	case KindIssue:
		return 1
	case KindReturn:
		return 3
	case KindLost:
		return 4
	}
	return 5
}

// Entry is one line of the ledger. The ledger is APPEND-ONLY: no edit and no
// delete path exists in the domain, the API or the interface. A mistake is
// put right by a cancel entry naming it, then a fresh entry; both stay.
//
// OnDate is the day the user says it happened (the challan date). RecordedAt
// is when the tool was told, set by the tool. They are separate on purpose.
type Entry struct {
	ID         string    `json:"id"`
	Seq        int       `json:"seq"`
	Kind       Kind      `json:"kind"`
	OnDate     Date      `json:"onDate"`
	RecordedAt time.Time `json:"recordedAt"`

	Customer string   `json:"customer"`
	Type     string   `json:"type"`
	Qty      int      `json:"qty"`
	Tags     []string `json:"tags"`

	// DepositMinor: issue = collected, return = refunded, lost = forfeited
	// (applied against the loss), deposit_in/out = the amount. Never negative.
	DepositMinor Minor `json:"depositMinor"`
	// DepositFromRate is true when the tool filled DepositMinor from the
	// per-unit rates, rather than the user typing it.
	DepositFromRate bool `json:"depositFromRate"`
	// RateMinor is the per-unit deposit rate frozen on an issue. Expected
	// deposit on what is still out is counted at this, not the current rate.
	RateMinor Minor `json:"rateMinor"`

	Challan string `json:"challan"`
	Note    string `json:"note"`

	Cancels string `json:"cancels"`
	Reason  string `json:"reason"`

	autoDeposit bool // set by Append when the user left the deposit blank
}

// Register is everything the tool holds.
type Register struct {
	Business  string      `json:"business"`
	Currency  Currency    `json:"currency"`
	Types     []AssetType `json:"types"`
	Tags      []Tag       `json:"tags"`
	Customers []Customer  `json:"customers"`
	Entries   []Entry     `json:"entries"`
	NextSeq   int         `json:"nextSeq"`
}

// New is an empty register. It starts with no example data on purpose:
// copied example numbers end up in real ledgers.
func New() *Register {
	return &Register{Currency: Currencies()[0], Types: []AssetType{}, Tags: []Tag{},
		Customers: []Customer{}, Entries: []Entry{}, NextSeq: 1}
}

// Normalise fills empty slices from an older or hand-edited file. It never
// changes an entry's quantities, dates or amounts.
func (r *Register) Normalise() {
	if r.Types == nil {
		r.Types = []AssetType{}
	}
	if r.Tags == nil {
		r.Tags = []Tag{}
	}
	if r.Customers == nil {
		r.Customers = []Customer{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	if r.Currency.Code == "" {
		r.Currency = Currencies()[0]
	}
	for i := range r.Entries {
		if r.Entries[i].Tags == nil {
			r.Entries[i].Tags = []string{}
		}
		if r.Entries[i].Seq >= r.NextSeq {
			r.NextSeq = r.Entries[i].Seq + 1
		}
	}
	if r.NextSeq < 1 {
		r.NextSeq = 1
	}
}

// Type finds an asset type by any spelling of its code.
func (r *Register) Type(code string) (AssetType, bool) {
	k := Key(code)
	for _, t := range r.Types {
		if t.Code == k {
			return t, true
		}
	}
	return AssetType{}, false
}

// Customer finds a customer by any spelling of their code.
func (r *Register) Customer(code string) (Customer, bool) {
	k := Key(code)
	for _, c := range r.Customers {
		if c.Code == k {
			return c, true
		}
	}
	return Customer{}, false
}

// Tag finds a registered tag by any spelling.
func (r *Register) Tag(code string) (Tag, bool) {
	k := Key(code)
	for _, t := range r.Tags {
		if t.Key == k {
			return t, true
		}
	}
	return Tag{}, false
}

func (r *Register) used(typeCode string) bool {
	for _, e := range r.Entries {
		if e.Type == typeCode {
			return true
		}
	}
	return false
}

// PutType adds an asset type or updates one. A changed deposit applies to
// new issues only. Whether a type is tagged cannot change once it has tags
// or entries, because the past entries were counted the other way.
func (r *Register) PutType(in AssetType) (AssetType, error) {
	in.Code = Key(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	if in.Code == "" || len(in.Code) > 24 {
		return AssetType{}, fmt.Errorf("an asset type needs a code of 1 to 24 letters or digits, such as CRATE24 or LPG142")
	}
	if in.Name == "" {
		in.Name = in.Code
	}
	if in.DepositMinor < 0 || in.DepositMinor > MaxMinor {
		return AssetType{}, fmt.Errorf("the deposit per unit is outside what this tool will handle")
	}
	for i, t := range r.Types {
		if t.Code != in.Code {
			continue
		}
		if t.Tagged != in.Tagged && (r.used(t.Code) || r.tagCount(t.Code) > 0) {
			return AssetType{}, fmt.Errorf("asset type %s already has tags or entries; it cannot switch between tagged and counted", t.Code)
		}
		r.Types[i] = in
		return in, nil
	}
	r.Types = append(r.Types, in)
	sort.SliceStable(r.Types, func(a, b int) bool { return r.Types[a].Code < r.Types[b].Code })
	return in, nil
}

func (r *Register) tagCount(typeCode string) int {
	n := 0
	for _, t := range r.Tags {
		if t.Type == typeCode {
			n++
		}
	}
	return n
}

// PutCustomer adds a customer or renames one. A new customer whose code or
// name matches an existing one once case, spaces and punctuation are removed
// is refused: that is the same customer typed twice. The second result names
// customers whose names are one letter apart, for the interface to show.
func (r *Register) PutCustomer(in Customer) (Customer, []string, error) {
	in.Code = Key(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
	if in.Code == "" || len(in.Code) > 32 {
		return Customer{}, nil, fmt.Errorf("a customer needs a code of 1 to 32 letters or digits")
	}
	if in.Name == "" {
		return Customer{}, nil, fmt.Errorf("a customer needs a name")
	}
	for _, c := range r.Customers {
		if c.Code != in.Code && Key(c.Name) == Key(in.Name) {
			return Customer{}, nil, fmt.Errorf("%q is already customer %s (%s); give this one a name that tells them apart, such as the town", in.Name, c.Code, c.Name)
		}
	}
	for i, c := range r.Customers {
		if c.Code == in.Code {
			r.Customers[i] = in
			return in, r.LookAlikes(in.Code), nil
		}
	}
	r.Customers = append(r.Customers, in)
	sort.SliceStable(r.Customers, func(a, b int) bool { return r.Customers[a].Code < r.Customers[b].Code })
	return in, r.LookAlikes(in.Code), nil
}

// LookAlikes names other customers whose code or name is within one letter of
// this one's, such as "Ravi Store" and "Ravi Stores". They are not refused —
// they may be two real shops — but they are shown beside the balance.
func (r *Register) LookAlikes(code string) []string {
	me, ok := r.Customer(code)
	if !ok {
		return nil
	}
	out := []string{}
	for _, c := range r.Customers {
		if c.Code == me.Code {
			continue
		}
		if withinOne(Key(c.Name), Key(me.Name)) || withinOne(c.Code, me.Code) {
			out = append(out, c.Code)
		}
	}
	return out
}

// withinOne reports whether a and b differ by at most one insertion,
// deletion or substitution.
func withinOne(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if len(ra) > len(rb) {
		ra, rb = rb, ra
	}
	if len(rb)-len(ra) > 1 {
		return false
	}
	i, j, diff := 0, 0, 0
	for i < len(ra) && j < len(rb) {
		if ra[i] == rb[j] {
			i++
			j++
			continue
		}
		diff++
		if diff > 1 {
			return false
		}
		if len(ra) == len(rb) {
			i++
		}
		j++
	}
	return diff+(len(rb)-j)+(len(ra)-i) <= 1
}

// AddTags registers tags for a tagged type: either the labels given, or a run
// prefix+number from start for count, zero-padded to width. A tag whose key
// already exists is refused, naming it; nothing is added if any is refused.
func (r *Register) AddTags(typeCode string, labels []string, on Date) ([]Tag, error) {
	t, ok := r.Type(typeCode)
	if !ok {
		return nil, fmt.Errorf("there is no asset type %q; add it first", typeCode)
	}
	if !t.Tagged {
		return nil, fmt.Errorf("asset type %s is counted, not tagged; tags are for types tracked one by one", t.Code)
	}
	if len(labels) == 0 {
		return nil, fmt.Errorf("no tags were given")
	}
	if len(labels) > 2000 {
		return nil, fmt.Errorf("add at most 2000 tags at a time")
	}
	seen := map[string]string{}
	out := make([]Tag, 0, len(labels))
	for _, l := range labels {
		l = strings.TrimSpace(l)
		k := Key(l)
		if k == "" || len(k) > 40 {
			return nil, fmt.Errorf("%q is not a usable tag: 1 to 40 letters or digits", l)
		}
		if prev, dup := seen[k]; dup {
			return nil, fmt.Errorf("%q and %q are the same tag once spaces and punctuation are removed", prev, l)
		}
		if old, exists := r.Tag(k); exists {
			return nil, fmt.Errorf("tag %q is already registered (as %q, %s)", l, old.Label, old.Type)
		}
		seen[k] = l
		out = append(out, Tag{Key: k, Label: l, Type: t.Code, AddedOn: on})
	}
	r.Tags = append(r.Tags, out...)
	return out, nil
}

// TagRun builds labels prefix+NNN for count tags from start.
func TagRun(prefix string, start, count, width int) ([]string, error) {
	if count < 1 || count > 2000 {
		return nil, fmt.Errorf("a run is 1 to 2000 tags")
	}
	if start < 0 || width < 1 || width > 8 {
		return nil, fmt.Errorf("the start number must be 0 or more and the width 1 to 8 digits")
	}
	out := make([]string, count)
	for i := range out {
		out[i] = fmt.Sprintf("%s%0*d", strings.TrimSpace(prefix), width, start+i)
	}
	return out, nil
}

// Find returns the entry with this ID.
func (r *Register) Find(id string) (Entry, bool) {
	for _, e := range r.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// CancelledBy maps each cancelled entry to the cancel entry that superseded it.
func (r *Register) CancelledBy() map[string]string {
	out := map[string]string{}
	for _, e := range r.Entries {
		if e.Kind == KindCancel {
			out[e.Cancels] = e.ID
		}
	}
	return out
}

// Draft is what a person submits. Deposit is the typed text; blank means
// "work it out from the per-unit rates".
type Draft struct {
	Kind     string   `json:"kind"`
	OnDate   string   `json:"onDate"`
	Customer string   `json:"customer"`
	Type     string   `json:"type"`
	Qty      int      `json:"qty"`
	Tags     []string `json:"tags"`
	Deposit  string   `json:"deposit"`
	Challan  string   `json:"challan"`
	Note     string   `json:"note"`
	Cancels  string   `json:"cancels"`
	Reason   string   `json:"reason"`
}

// MaxQty caps one entry's count.
const MaxQty = 100_000

// Append validates a draft, replays the whole ledger with it in place, and
// keeps it only if everything still reconciles. A refused draft leaves the
// register exactly as it was. today is passed in so the no-future-dates rule
// can be tested; the server passes the day at the moment of the request.
func (r *Register) Append(d Draft, today Date, now time.Time) (Entry, error) {
	kind, err := parseKind(d.Kind)
	if err != nil {
		return Entry{}, err
	}
	e := Entry{Kind: kind, Tags: []string{}, Challan: strings.TrimSpace(d.Challan),
		Note: strings.TrimSpace(d.Note), Reason: strings.TrimSpace(d.Reason)}

	if strings.TrimSpace(d.OnDate) == "" {
		return Entry{}, fmt.Errorf("give the date it happened — the challan date, which may be earlier than today")
	}
	if e.OnDate, err = ParseDate(d.OnDate); err != nil {
		return Entry{}, err
	}
	if e.OnDate > today {
		return Entry{}, fmt.Errorf("%s is in the future; record an entry on or after the day it happens", e.OnDate)
	}

	if kind == KindCancel {
		if err := r.shapeCancel(&e, d); err != nil {
			return Entry{}, err
		}
	} else if err := r.shapeMovement(&e, d); err != nil {
		return Entry{}, err
	}

	e.ID = fmt.Sprintf("E-%05d", r.NextSeq)
	e.Seq = r.NextSeq
	e.RecordedAt = now.UTC().Truncate(time.Second)

	candidate := append(append([]Entry{}, r.Entries...), e)
	if _, err := replay(r, candidate, ""); err != nil {
		if kind == KindCancel {
			return Entry{}, fmt.Errorf("cancelling %s would leave a later entry impossible — cancel that one first: %w", e.Cancels, err)
		}
		return Entry{}, err
	}
	// replay filled a blank deposit from the rates on the candidate's copy.
	e = candidate[len(candidate)-1]
	e.autoDeposit = false
	candidate[len(candidate)-1] = e
	r.Entries = candidate
	r.NextSeq++
	return e, nil
}

func (r *Register) shapeCancel(e *Entry, d Draft) error {
	e.Cancels = strings.TrimSpace(d.Cancels)
	target, ok := r.Find(e.Cancels)
	if !ok {
		return fmt.Errorf("there is no entry %q to cancel", d.Cancels)
	}
	if target.Kind == KindCancel {
		return fmt.Errorf("%s is itself a cancellation; record the entry again instead", target.ID)
	}
	if by, gone := r.CancelledBy()[target.ID]; gone {
		return fmt.Errorf("%s was already cancelled by %s", target.ID, by)
	}
	if e.Reason == "" {
		return fmt.Errorf("a cancellation has to say why, so the ledger shows the reason beside the entry")
	}
	e.Customer, e.Type = target.Customer, target.Type
	return nil
}

func (r *Register) shapeMovement(e *Entry, d Draft) error {
	c, ok := r.Customer(d.Customer)
	if !ok {
		return fmt.Errorf("there is no customer %q; add them under Customers first", d.Customer)
	}
	e.Customer = c.Code

	if strings.TrimSpace(d.Deposit) != "" {
		amt, err := ParseMinor(d.Deposit)
		if err != nil {
			return fmt.Errorf("deposit: %w", err)
		}
		e.DepositMinor = amt
	} else {
		e.autoDeposit = true
	}

	if e.Kind == KindDepositIn || e.Kind == KindDepositOut {
		if e.autoDeposit || e.DepositMinor == 0 {
			return fmt.Errorf("a deposit entry needs an amount above nought")
		}
		e.autoDeposit = false
		return nil
	}

	t, ok := r.Type(d.Type)
	if !ok {
		return fmt.Errorf("there is no asset type %q; add it under Assets first", d.Type)
	}
	e.Type = t.Code

	if t.Tagged {
		seen := map[string]bool{}
		for _, raw := range d.Tags {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			tag, ok := r.Tag(raw)
			if !ok {
				return fmt.Errorf("tag %q is not in this register; register it under Assets before it can move", strings.TrimSpace(raw))
			}
			if tag.Type != t.Code {
				return fmt.Errorf("tag %s is a %s, not a %s", tag.Label, tag.Type, t.Code)
			}
			if seen[tag.Key] {
				return fmt.Errorf("tag %s was scanned twice in this entry", tag.Label)
			}
			seen[tag.Key] = true
			e.Tags = append(e.Tags, tag.Key)
		}
		if len(e.Tags) == 0 {
			return fmt.Errorf("%s is a tagged type: scan or type each tag", t.Code)
		}
		if d.Qty != 0 && d.Qty != len(e.Tags) {
			return fmt.Errorf("the quantity says %d but %d tags were given", d.Qty, len(e.Tags))
		}
		e.Qty = len(e.Tags)
	} else {
		if len(d.Tags) > 0 && strings.TrimSpace(strings.Join(d.Tags, "")) != "" {
			return fmt.Errorf("%s is counted, not tagged; give a quantity, not tags", t.Code)
		}
		if d.Qty < 1 || d.Qty > MaxQty {
			return fmt.Errorf("give a quantity from 1 to %d", MaxQty)
		}
		e.Qty = d.Qty
	}
	if e.Kind == KindIssue {
		e.RateMinor = t.DepositMinor
		if e.autoDeposit {
			e.DepositMinor = Minor(int64(e.Qty) * int64(t.DepositMinor))
			e.DepositFromRate = true
			e.autoDeposit = false
		}
	}
	return nil
}
