package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/returnable-asset-pallet-crate-cylinder/internal/ledger"
	"github.com/sreenivas-sadhu-prabhakara/returnable-asset-pallet-crate-cylinder/internal/qr"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. All of it
// is same-origin on the loopback address; nothing goes anywhere else.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/summary", s.handleSummary)
	s.mux.HandleFunc("GET /api/statement", s.handleStatement)
	s.mux.HandleFunc("GET /api/tag", s.handleTag)
	s.mux.HandleFunc("GET /api/outstanding.csv", s.handleOutstandingCSV)
	s.mux.HandleFunc("GET /api/statement.csv", s.handleStatementCSV)
	s.mux.HandleFunc("GET /api/qr.svg", s.handleQR)
	s.mux.HandleFunc("POST /api/settings", s.handleSettings)
	s.mux.HandleFunc("POST /api/type", s.handleType)
	s.mux.HandleFunc("POST /api/customer", s.handleCustomer)
	s.mux.HandleFunc("POST /api/tags", s.handleTags)
	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// A page on another site cannot post here: browsers add Origin to
	// cross-site POSTs, and only our own origin is accepted.
	if r.Method == http.MethodPost {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			writeError(w, http.StatusForbidden, errors.New("requests from another site are refused"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() ledger.Date { return ledger.Date(s.now().Format("2006-01-02")) }

type tagRow struct {
	ledger.Tag
	ledger.TagState
}

type stateResponse struct {
	Today       ledger.Date        `json:"today"`
	DataFile    string             `json:"dataFile"`
	Business    string             `json:"business"`
	Currency    ledger.Currency    `json:"currency"`
	Currencies  []ledger.Currency  `json:"currencies"`
	Types       []ledger.AssetType `json:"types"`
	Customers   []ledger.Customer  `json:"customers"`
	Tags        []tagRow           `json:"tags"`
	Entries     []ledger.Entry     `json:"entries"`
	CancelledBy map[string]string  `json:"cancelledBy"`
	Rules       []ledger.Rule      `json:"rules"`
	Buckets     [4]string          `json:"buckets"`
	ReplayError string             `json:"replayError"`
	Kinds       []ledger.Kind      `json:"kinds"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: s.today(), DataFile: s.store.Path(), Currencies: ledger.Currencies(),
		Rules: ledger.Rules(), Buckets: ledger.BucketLabels, Kinds: ledger.Kinds(), Tags: []tagRow{}}
	s.store.Read(func(reg *ledger.Register) {
		out.Business, out.Currency = reg.Business, reg.Currency
		out.Types = append([]ledger.AssetType{}, reg.Types...)
		out.Customers = append([]ledger.Customer{}, reg.Customers...)
		out.Entries = append([]ledger.Entry{}, reg.Entries...)
		out.CancelledBy = reg.CancelledBy()
		state, err := reg.Replay("")
		if err != nil {
			// A hand-edited file that no longer replays is shown loudly, never as an empty ledger.
			out.ReplayError = err.Error()
		}
		for _, t := range reg.Tags {
			row := tagRow{Tag: t, TagState: ledger.TagState{Status: "unknown"}}
			if state != nil {
				row.TagState = *state.Tags[t.Key]
			}
			out.Tags = append(out.Tags, row)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func asOfParam(r *http.Request, today ledger.Date) (ledger.Date, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("asOf"))
	if raw == "" {
		return today, nil
	}
	return ledger.ParseDate(raw)
}

func (s *Server) summary(r *http.Request) (*ledger.Summary, ledger.Currency, error) {
	asOf, err := asOfParam(r, s.today())
	if err != nil {
		return nil, ledger.Currency{}, err
	}
	var sum *ledger.Summary
	var cur ledger.Currency
	s.store.Read(func(reg *ledger.Register) { sum, err = reg.Summarise(asOf); cur = reg.Currency })
	return sum, cur, err
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	sum, _, err := s.summary(r)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleOutstandingCSV(w http.ResponseWriter, r *http.Request) {
	sum, cur, err := s.summary(r)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeCSV(w, "outstanding-"+string(sum.AsOf)+".csv", ledger.OutstandingCSV(sum, cur))
}

func (s *Server) statement(r *http.Request) (*ledger.Statement, ledger.Currency, []ledger.AssetType, error) {
	asOf, err := asOfParam(r, s.today())
	if err != nil {
		return nil, ledger.Currency{}, nil, err
	}
	var st *ledger.Statement
	var cur ledger.Currency
	var types []ledger.AssetType
	s.store.Read(func(reg *ledger.Register) {
		st, err = reg.StatementFor(r.URL.Query().Get("customer"), asOf)
		cur, types = reg.Currency, append([]ledger.AssetType{}, reg.Types...)
	})
	return st, cur, types, err
}

func (s *Server) handleStatement(w http.ResponseWriter, r *http.Request) {
	st, _, _, err := s.statement(r)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleStatementCSV(w http.ResponseWriter, r *http.Request) {
	st, cur, types, err := s.statement(r)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	// The file name carries no customer code or name: exported names end up in shared folders.
	var out []byte
	s.store.Read(func(reg *ledger.Register) { out = ledger.StatementCSV(st, cur, types, reg.TagLabel) })
	writeCSV(w, "customer-statement-"+string(st.AsOf)+".csv", out)
}

func (s *Server) handleTag(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r, s.today())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var rep *ledger.TagReport
	s.store.Read(func(reg *ledger.Register) { rep, err = reg.LookupTag(r.URL.Query().Get("code"), asOf) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// handleQR draws the label for one tag. Only a registered tag gets a code, so
// a typo cannot be printed onto a cylinder.
func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	var tag ledger.Tag
	var ok bool
	s.store.Read(func(reg *ledger.Register) { tag, ok = reg.Tag(r.URL.Query().Get("tag")) })
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("that tag is not in this register"))
		return
	}
	code, err := qr.Encode(tag.Label)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	_, _ = io.WriteString(w, code.SVG())
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Business string `json:"business"`
		Currency string `json:"currency"`
	}
	if !decode(w, r, &in) {
		return
	}
	cur, err := ledger.ParseCurrency(in.Currency)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.write(w, func(reg *ledger.Register) (any, error) {
		if cur.Code != reg.Currency.Code && len(reg.Entries) > 0 {
			return nil, fmt.Errorf("the ledger already has entries in %s; the currency cannot change under them", reg.Currency.Code)
		}
		reg.Business, reg.Currency = strings.TrimSpace(in.Business), cur
		return map[string]string{"ok": "saved"}, nil
	})
}

func (s *Server) handleType(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Tagged  bool   `json:"tagged"`
		Deposit string `json:"deposit"`
	}
	if !decode(w, r, &in) {
		return
	}
	dep, err := ledger.ParseMinor(in.Deposit)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("deposit per unit: %w", err))
		return
	}
	s.write(w, func(reg *ledger.Register) (any, error) {
		return reg.PutType(ledger.AssetType{Code: in.Code, Name: in.Name, Tagged: in.Tagged, DepositMinor: dep})
	})
}

func (s *Server) handleCustomer(w http.ResponseWriter, r *http.Request) {
	var in ledger.Customer
	if !decode(w, r, &in) {
		return
	}
	s.write(w, func(reg *ledger.Register) (any, error) {
		old, existed := reg.Customer(in.Code)
		c, look, err := reg.PutCustomer(in)
		out := map[string]any{"customer": c, "lookAlikes": look}
		if existed && old.Name != c.Name {
			// Everything this code holds now shows under the new name: say so.
			out["renamedFrom"] = old.Name
		}
		return out, err
	})
}

func (s *Server) handleTags(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type   string   `json:"type"`
		Labels []string `json:"labels"`
		Prefix string   `json:"prefix"`
		Start  int      `json:"start"`
		Count  int      `json:"count"`
		Width  int      `json:"width"`
	}
	if !decode(w, r, &in) {
		return
	}
	labels := in.Labels
	if len(labels) == 0 {
		var err error
		if labels, err = ledger.TagRun(in.Prefix, in.Start, in.Count, in.Width); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
	}
	today := s.today()
	s.write(w, func(reg *ledger.Register) (any, error) { return reg.AddTags(in.Type, labels, today) })
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	var d ledger.Draft
	if !decode(w, r, &d) {
		return
	}
	now := s.now()
	today := ledger.Date(now.Format("2006-01-02"))
	s.write(w, func(reg *ledger.Register) (any, error) { return reg.Append(d, today, now) })
}

// write runs fn on a copy, saves, and answers with fn's result. Memory
// changes only once the file is saved.
func (s *Server) write(w http.ResponseWriter, fn func(reg *ledger.Register) (any, error)) {
	var result any
	err := s.store.Write(func(reg *ledger.Register) error {
		var err error
		result, err = fn(reg)
		return err
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the request: %w", err))
		return false
	}
	return true
}

func writeCSV(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
