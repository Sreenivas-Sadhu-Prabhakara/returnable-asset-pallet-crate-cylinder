package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/returnable-asset-pallet-crate-cylinder/internal/ledger"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ledger.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	s := NewServer(store, ui)
	s.now = func() time.Time { return time.Date(2026, 6, 30, 9, 0, 0, 0, time.Local) }
	return s, path
}

func call(t *testing.T, s *Server, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func ok200(t *testing.T, s *Server, method, path, body string) string {
	t.Helper()
	code, out := call(t, s, method, path, body)
	if code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, code, out)
	}
	return out
}

// The whole job once through the API, and the file read back from disk.
func TestIssueReturnSurvivesRestart(t *testing.T) {
	s, path := newTestServer(t)
	ok200(t, s, "POST", "/api/type", `{"code":"CRATE-24","name":"Crate","deposit":"150"}`)
	ok200(t, s, "POST", "/api/customer", `{"code":"RAVI","name":"Ravi Stores"}`)
	ok200(t, s, "POST", "/api/entry", `{"kind":"issue","onDate":"2026-05-01","customer":"ravi","type":"crate24","qty":40}`)
	ok200(t, s, "POST", "/api/entry", `{"kind":"return","onDate":"2026-06-01","customer":"RAVI","type":"CRATE24","qty":25}`)
	if code, out := call(t, s, "POST", "/api/entry", `{"kind":"issue","onDate":"2026-07-01","customer":"RAVI","type":"CRATE24","qty":1}`); code == 200 || !strings.Contains(out, "future") {
		t.Fatalf("future entry: %d %s", code, out)
	}

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	again := NewServer(store, ui)
	again.now = s.now
	var sum ledger.Summary
	if err := json.Unmarshal([]byte(ok200(t, again, "GET", "/api/summary?asOf=2026-06-30", "")), &sum); err != nil {
		t.Fatal(err)
	}
	// 40 out on 1 May at ₹150 = ₹6,000; 25 back = ₹3,750 refunded; 15 left,
	// 60 days old on 30 June, ₹2,250 held.
	c := sum.Customers[0]
	if c.Out != 15 || c.OldestDays != 60 || c.Lines[0].Buckets != [4]int{0, 15, 0, 0} || c.HeldMinor != 225000 {
		t.Fatalf("after restart: %+v", c)
	}
	csv := ok200(t, again, "GET", "/api/outstanding.csv?asOf=2026-06-30", "")
	if !strings.Contains(csv, "RAVI,Ravi Stores,CRATE24,15,0,15,0,0,2026-05-01,0,2250.00,2250.00,0.00") {
		t.Fatalf("csv:\n%s", csv)
	}
}

func TestBadInputIsRefusedLoudly(t *testing.T) {
	s, _ := newTestServer(t)
	for _, c := range []struct{ path, body, want string }{
		{"/api/type", `{"code":"C","deposit":"1,5"}`, "not a thousands separator"},
		{"/api/type", `{"code":"C","deposit":"1","extra":1}`, "could not read"},
		{"/api/settings", `{"business":"x","currency":"USD"}`, "not a currency"},
		{"/api/entry", `{"kind":"issue","onDate":"2026-06-01","customer":"X","type":"Y","qty":1}`, "no customer"},
	} {
		code, out := call(t, s, "POST", c.path, c.body)
		if code == 200 || !strings.Contains(out, c.want) {
			t.Errorf("%s %s: %d %s", c.path, c.body, code, out)
		}
	}
	if code, out := call(t, s, "GET", "/api/tag?code=CYL-1", ""); code != 404 || !strings.Contains(out, "not in this tool's register") {
		t.Fatalf("unknown tag: %d %s", code, out)
	}
	if code, _ := call(t, s, "GET", "/api/qr.svg?tag=ANY", ""); code != 404 {
		t.Fatal("a QR was drawn for an unregistered tag")
	}
	if code, out := call(t, s, "GET", "/api/statement?customer=NOBODY", ""); code == 200 {
		t.Fatalf("statement for an unknown customer: %s", out)
	}
}

func TestCurrencyLockedOnceEntriesExist(t *testing.T) {
	s, _ := newTestServer(t)
	ok200(t, s, "POST", "/api/settings", `{"business":"Depot","currency":"PHP"}`)
	ok200(t, s, "POST", "/api/type", `{"code":"KEG","name":"Keg","deposit":"₱1,500"}`)
	ok200(t, s, "POST", "/api/customer", `{"code":"BAR1","name":"Bar Uno"}`)
	ok200(t, s, "POST", "/api/entry", `{"kind":"issue","onDate":"2026-06-01","customer":"BAR1","type":"KEG","qty":2}`)
	if code, out := call(t, s, "POST", "/api/settings", `{"business":"Depot","currency":"INR"}`); code == 200 || !strings.Contains(out, "cannot change") {
		t.Fatalf("currency switched under entries: %d %s", code, out)
	}
}

func TestStatementCSVNameCarriesNoIdentity(t *testing.T) {
	s, _ := newTestServer(t)
	ok200(t, s, "POST", "/api/customer", `{"code":"RAVI","name":"Ravi Stores"}`)
	req := httptest.NewRequest("GET", "/api/statement.csv?customer=RAVI", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if cd := rec.Header().Get("Content-Disposition"); strings.Contains(strings.ToUpper(cd), "RAVI") || !strings.Contains(cd, "customer-statement") {
		t.Fatalf("Content-Disposition %q", cd)
	}
}

func TestQRForRegisteredTag(t *testing.T) {
	s, _ := newTestServer(t)
	ok200(t, s, "POST", "/api/type", `{"code":"LPG142","name":"Cylinder","tagged":true,"deposit":"2000"}`)
	ok200(t, s, "POST", "/api/tags", `{"type":"LPG142","prefix":"CYL-","start":7,"count":2,"width":4}`)
	svg := ok200(t, s, "GET", "/api/qr.svg?tag=cyl%200008", "")
	if !strings.HasPrefix(svg, "<svg") {
		t.Fatalf("not an svg: %.60s", svg)
	}
}

func TestEmptyDataFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	// "null" is valid JSON that decodes to nothing: it is a lost ledger, not a new one (review fix).
	for _, body := range []string{"", "{\"entries\": [", "not json", "null", " null\n"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Fatalf("a damaged data file %q opened as a ledger", body)
		}
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	name := func() (n string) { s.Read(func(r *ledger.Register) { n = r.Business }); return }
	rename := func(to string, fail error) error {
		return s.Write(func(r *ledger.Register) error { r.Business = to; return fail })
	}
	if err := rename("Good", nil); err != nil {
		t.Fatal(err)
	}
	if err := rename("Rejected", errors.New("no")); err == nil || name() != "Good" {
		t.Fatalf("a rejected edit left %q in memory", name())
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // the folder is now a file, so every save fails
		t.Fatal(err)
	}
	if err := rename("Unsaved", nil); err == nil || name() != "Good" {
		t.Fatalf("a failed save left %q in memory", name())
	}
}

func TestDataFileIsPrivate(t *testing.T) {
	s, path := newTestServer(t)
	ok200(t, s, "POST", "/api/customer", `{"code":"RAVI","name":"Ravi Stores"}`)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v, want 0600", info.Mode().Perm())
	}
}

// Review fix: saving a code that is already used renames that customer, and
// every unit they hold then shows under the new name. The answer must say so
// with the old name, so a second shop typed under the same code is noticed.
func TestSavingAnExistingCodeSaysItRenamed(t *testing.T) {
	s, _ := newTestServer(t)
	if out := ok200(t, s, "POST", "/api/customer", `{"code":"SHARMA","name":"Sharma Dairy, Hosur"}`); strings.Contains(out, "renamedFrom") {
		t.Fatalf("a new customer was reported as a rename: %s", out)
	}
	out := ok200(t, s, "POST", "/api/customer", `{"code":"sharma","name":"Sharma Traders, Salem"}`)
	if !strings.Contains(out, `"renamedFrom":"Sharma Dairy, Hosur"`) {
		t.Fatalf("rename not reported: %s", out)
	}
	if out := ok200(t, s, "POST", "/api/customer", `{"code":"SHARMA","name":"Sharma Traders, Salem","note":"new phone"}`); strings.Contains(out, "renamedFrom") {
		t.Fatalf("a note change was reported as a rename: %s", out)
	}
}

// Review fix: entry IDs are sequential, so a page on another site could post
// "cancel E-00001" to this loopback port. Browsers send Origin on such posts.
func TestCrossSitePostIsRefused(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"business":"x","currency":"INR"}`))
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST answered %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"business":"x","currency":"INR"}`))
	req.Header.Set("Origin", "http://"+req.Host)
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("same-origin POST answered %d %s", rec.Code, rec.Body.String())
	}
}
