package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"kawaa/internal/platform/objectstore"
)

// A one-pixel PNG and a minimal PDF: what a slip photo and a scanned slip look like to the server.
var (
	pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xcf\xc0\x00\x00\x03\x01\x01\x00\x18\xdd\x8d\xb0\x00\x00\x00\x00IEND\xaeB`\x82")
	pdfBytes = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
)

// upload sends a multipart form the way the web page does.
func upload(a *api, token string, fields map[string]string, name string, data []byte) resp {
	a.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if data != nil {
		part, _ := w.CreateFormFile("file", name)
		_, _ = part.Write(data)
	}
	_ = w.Close()
	req := httptest.NewRequest("POST", "/api/v1/attachments", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	out := resp{Code: rec.Code, Raw: rec.Body.String()}
	_ = json.Unmarshal(rec.Body.Bytes(), &out.Body)
	return out
}

// Payment slips: kept for the record they prove, seen only by those who may see that record, added only
// by those who work on it, and only photos and PDFs are taken.
func TestAttachments(t *testing.T) {
	store := objectstore.NewMemory()
	a := newAPIWithStore(t, time.Minute, store)
	f := fieldSetup(a)
	member := func(phone, role string) string {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "slip-pass-1",
			"roles": []any{map[string]any{"role_code": role}},
		}), 201)
		return a.token(phone, "slip-pass-1")
	}
	accountant := member("0788970100", "finance_officer")
	otherAccountant := member("0788970101", "finance_officer")
	auditor := member("0788970102", "auditor")
	clerk := member("0788970103", "expense_clerk")

	// Something to attach to: a grant paid into the bank.
	today := time.Now().UTC().Format("2006-01-02")
	var grant string
	for _, x := range a.expect(a.call("GET", "/api/v1/cashbook/purposes", accountant, nil), 200).Body["items"].([]any) {
		if m := x.(map[string]any); m["code"] == "4100" {
			grant = m["id"].(string)
		}
	}
	entry := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/cashbook/entries", accountant, map[string]any{
		"id": entry, "direction": "in", "money_account": "bank", "purpose_id": grant,
		"amount": "1000000", "entry_on": today, "reason": "Grant from the district", "reference": "GR-1",
	}), 201)
	own := map[string]string{"owner_type": "cash_book_entry", "owner_id": entry}

	// The accountant attaches a photo of the bank slip.
	made := a.expect(upload(a, accountant, own, "../../bank slip.png", pngBytes), 201)
	if made.Body["file_name"] != "bank slip.png" || made.Body["content_type"] != "image/png" {
		t.Fatalf("the name is cleaned of any path and the type read from the bytes: %v", made.Body)
	}
	id := str(made, "id")
	if store.Len() != 1 {
		t.Fatalf("the file should be in the store: %d", store.Len())
	}

	// The file comes back as it went in, shown rather than run.
	req := httptest.NewRequest("GET", "/api/v1/attachments/"+id+"/file", nil)
	req.Header.Set("Authorization", "Bearer "+accountant)
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("download: %d %q", rec.Code, rec.Body.String())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "inline") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download headers: %v", h)
	}

	// Who may see it: the auditor reads the cash book, so reads the slip; an expense clerk does not.
	listed := func(tok string, code int) []any {
		r := a.expect(a.call("GET", "/api/v1/attachments?owner_type=cash_book_entry&owner_id="+entry, tok, nil), code)
		if code != 200 {
			return nil
		}
		return r.Body["items"].([]any)
	}
	if got := listed(accountant, 200); len(got) != 1 || got[0].(map[string]any)["uploaded_by_name"] == "" {
		t.Fatalf("the accountant sees the slip and who attached it: %v", got)
	}
	if len(listed(auditor, 200)) != 1 {
		t.Fatal("the auditor may see it")
	}
	listed(clerk, 403)
	getFile := func(tok string) int {
		r := httptest.NewRequest("GET", "/api/v1/attachments/"+id+"/file", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		return w.Code
	}
	if getFile(clerk) != 403 || getFile(auditor) != 200 {
		t.Fatal("the file follows the record's permissions")
	}

	// Who may add: the auditor only reads.
	a.expect(upload(a, auditor, own, "x.png", pngBytes), 403)
	a.expect(upload(a, clerk, own, "x.png", pngBytes), 403)

	// What is refused.
	a.expect(upload(a, accountant, own, "notes.png", []byte("just some text, renamed to look like a picture")), 422)
	a.expect(upload(a, accountant, own, "page.html", []byte("<html><script>alert(1)</script></html>")), 422)
	a.expect(upload(a, accountant, own, "empty.png", []byte{}), 422)
	a.expect(upload(a, accountant, own, "big.pdf", append(append([]byte{}, pdfBytes...), make([]byte, 5<<20)...)), 422)
	a.expect(upload(a, accountant, own, "", nil), 422) // no file at all
	a.expect(upload(a, accountant, map[string]string{"owner_type": "farmer", "owner_id": entry}, "x.png", pngBytes), 422)
	a.expect(upload(a, accountant, map[string]string{"owner_type": "cash_book_entry", "owner_id": "nope"}, "x.png", pngBytes), 422)
	a.expect(upload(a, accountant, map[string]string{"owner_type": "cash_book_entry", "owner_id": uuid.NewString()}, "x.png", pngBytes), 404)
	if store.Len() != 1 {
		t.Fatalf("a refused file leaves nothing in the store: %d", store.Len())
	}

	// A PDF is fine, and the record's count shows in a list.
	a.expect(upload(a, accountant, own, "slip.pdf", pdfBytes), 201)
	counts := a.expect(a.call("GET", "/api/v1/attachments/counts?owner_type=cash_book_entry&ids="+entry+","+uuid.NewString(), accountant, nil), 200)
	if counts.Body["counts"].(map[string]any)[entry] != float64(2) {
		t.Fatalf("counts: %v", counts.Body)
	}
	a.expect(a.call("GET", "/api/v1/attachments/counts?owner_type=cash_book_entry&ids="+entry, clerk, nil), 200) // sees nothing, not an error

	// A record holds at most ten.
	for i := 2; i < 10; i++ {
		a.expect(upload(a, accountant, own, fmt.Sprintf("s%d.png", i), pngBytes), 201)
	}
	a.expect(upload(a, accountant, own, "one-too-many.png", pngBytes), 409)

	// Removing: only whoever attached it, and the file goes from the store.
	a.expect(a.call("DELETE", "/api/v1/attachments/"+id, otherAccountant, nil), 403)
	a.expect(a.call("DELETE", "/api/v1/attachments/"+id, accountant, nil), 204)
	a.expect(a.call("DELETE", "/api/v1/attachments/"+id, accountant, nil), 404)
	if got := listed(accountant, 200); len(got) != 9 || store.Len() != 9 {
		t.Fatalf("after removing one of ten: %d listed, %d stored", len(got), store.Len())
	}
	if getFile(accountant) != 404 {
		t.Fatal("a removed file is gone")
	}

	// Both the adding and the removing are in the audit log.
	var adds, removes int
	for _, x := range a.expect(a.call("GET", "/api/v1/audit-logs?limit=200", f.adminTok, nil), 200).Body["items"].([]any) {
		switch x.(map[string]any)["action"] {
		case "attachment.add":
			adds++
		case "attachment.remove":
			removes++
		}
	}
	if adds != 10 || removes != 1 {
		t.Fatalf("audit: %d adds, %d removes", adds, removes)
	}
}

// With no store configured the rest of the API works and attaching says plainly that it is off.
func TestAttachmentsWithoutAStore(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	r := upload(a, f.adminTok, map[string]string{"owner_type": "expense", "owner_id": uuid.NewString()}, "x.png", pngBytes)
	if r.Code != http.StatusServiceUnavailable || r.Body["code"] != "attachments_unavailable" {
		t.Fatalf("got %d %s", r.Code, r.Raw)
	}
}
