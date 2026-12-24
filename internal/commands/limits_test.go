package commands

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"cloud.google.com/go/shopping/merchant/products/apiv1/productspb"
	"cloud.google.com/go/shopping/type/typepb"
	"github.com/nicolasacchi/clicore/cierrors"
)

// run executes the real command line and returns its JSON and its stderr.
func run(t *testing.T, args ...string) (map[string]any, string, error) {
	t.Helper()
	t.Cleanup(func() {
		reportPerfLimit, reportIssuesLimit, reportCompLimit = 50, 100, 50
		productsMaxResults, accountsPageSize, productsFull = 50, 50, false
		reportStartDate, reportEndDate, reportCategoryID = "", "", ""
		rootCmd.SetArgs(nil)
	})
	oldErr := os.Stderr
	r, w, _ := os.Pipe()
	os.Stderr = w
	rootCmd.SetArgs(args)
	out, err := capture(t, rootCmd.Execute)
	_ = w.Close()
	os.Stderr = oldErr
	notes, _ := io.ReadAll(r)
	var got map[string]any
	if err == nil {
		if jerr := json.Unmarshal([]byte(out), &got); jerr != nil {
			t.Fatalf("not JSON: %v\n%s", jerr, out)
		}
	}
	return got, string(notes), err
}

func TestReportLimits(t *testing.T) {
	commands := map[string][]string{
		"performance": {"report", "performance", "--start-date", "2026-01-01", "--end-date", "2026-01-02", "--limit"},
		"issues":      {"report", "issues", "--limit"},
		"competitive": {"report", "competitive", "--start-date", "2026-01-01", "--end-date", "2026-01-02", "--category-id", "1", "--limit"},
		"search":      {"products", "search", "mug", "--max-results"},
	}
	for name, args := range commands {
		for _, tc := range []struct {
			limit     string
			rows      float64
			truncated bool
		}{
			{"0", 8, false},
			{"5", 5, true},
			{"8", 8, false},
			{"20", 8, false},
		} {
			t.Run(name+"/"+tc.limit, func(t *testing.T) {
				f := setup(t)
				f.stored = 8
				got, notes, err := run(t, append(append([]string{}, args...), tc.limit)...)
				if err != nil {
					t.Fatal(err)
				}
				if got["row_count"] != tc.rows || len(got["rows"].([]any)) != int(tc.rows) {
					t.Errorf("row_count = %v, want %v", got["row_count"], tc.rows)
				}
				if _, marked := got["truncated"]; marked != tc.truncated || strings.Contains(notes, "more exist") != tc.truncated {
					t.Errorf("truncated = %v, want %v (stderr %q)", marked, tc.truncated, notes)
				}
			})
		}
	}
}

func TestNegativeLimitsAreRefused(t *testing.T) {
	for _, args := range [][]string{
		{"report", "issues", "--limit", "-1"},
		{"report", "performance", "--start-date", "2026-01-01", "--end-date", "2026-01-02", "--limit", "-1"},
		{"products", "search", "mug", "--max-results", "-1"},
		{"products", "list", "--max-results", "-1"},
		{"products", "status", "--max-results", "-1"},
		{"accounts", "list", "--max-results", "-1"},
		{"accounts", "status", "--max-results", "-1"},
	} {
		f := setup(t)
		_, _, err := run(t, args...)
		var aerr *cierrors.APIError
		if !errors.As(err, &aerr) || aerr.Kind != "validation" {
			t.Errorf("%v: err = %v, want a validation error", args, err)
		}
		if f.gotParent != "" || f.gotQuery != "" {
			t.Errorf("%v: the API was called", args)
		}
	}
}

func fullProduct() *productspb.Product {
	inStock := productspb.Availability_IN_STOCK
	micros, eur := int64(9990000), "EUR"
	return &productspb.Product{
		Name: "accounts/1/products/en~US~7", OfferId: "7",
		ProductAttributes: &productspb.ProductAttributes{
			Title: ptr("Red mug"), Description: ptr("a long text"), Brand: ptr("Acme"), Link: ptr("https://example.com/7"),
			Availability: &inStock, Price: &typepb.Price{AmountMicros: &micros, CurrencyCode: &eur},
		},
		ProductStatus: &productspb.ProductStatus{
			DestinationStatuses: []*productspb.ProductStatus_DestinationStatus{{ApprovedCountries: []string{"US"}}},
			ItemLevelIssues: []*productspb.ProductStatus_ItemLevelIssue{
				{Code: "missing_gtin", Attribute: "gtin", Detail: "a long detail", ReportingContext: typepb.ReportingContext_SHOPPING_ADS},
				{Code: "missing_gtin", Attribute: "gtin", Detail: "a long detail", ReportingContext: typepb.ReportingContext_FREE_LISTINGS},
			},
		},
	}
}

// wantNoted checks that the note on stderr names what the short rows leave out.
func wantNoted(t *testing.T, cmd, notes string, fields ...string) {
	t.Helper()
	for _, f := range fields {
		if !strings.Contains(notes, f) {
			t.Errorf("%s: the note does not name %q: %q", cmd, f, notes)
		}
	}
}

func TestProductListsAreShortUnlessFull(t *testing.T) {
	f := setup(t)
	f.products = []*productspb.Product{fullProduct()}

	got, notes, err := run(t, "products", "list")
	if err != nil {
		t.Fatal(err)
	}
	row := got["products"].([]any)[0].(map[string]any)
	if row["title"] != "Red mug" || row["offerId"] != "7" || row["brand"] != "Acme" || row["availability"] != "IN_STOCK" || row["price"] == nil {
		t.Errorf("short row lacks a field: %v", row)
	}
	if row["productStatus"] != nil || row["productAttributes"] != nil || !strings.Contains(notes, "--full") {
		t.Errorf("row not short (%v) or omission not announced (%q)", row, notes)
	}
	wantNoted(t, "list", notes, "language", "feed label", "data source", "productStatus", "other top-level fields", "other attributes")
	if got["count"] != 1.0 || got["nextPageToken"] != "tok" || got["totalResults"] != nil {
		t.Errorf("count/token wrong: %v", got)
	}

	got, notes, err = run(t, "products", "status")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if s := string(b); strings.Count(s, "missing_gtin") != 1 || !strings.Contains(s, `["SHOPPING_ADS","FREE_LISTINGS"]`) || !strings.Contains(s, "approvedCountries") || strings.Contains(s, "a long detail") {
		t.Errorf("short status wrong: %s", s)
	}
	wantNoted(t, "status", notes, "resolution", "issue texts", "documentation links", "issue countries", "status dates")
	if got["count"] != 1.0 || got["totalResults"] != nil || !strings.Contains(notes, "--full") {
		t.Errorf("status count %v, notes %q", got["count"], notes)
	}

	for cmd, want := range map[string]string{"list": "a long text", "status": "a long detail"} {
		got, notes, err = run(t, "products", cmd, "--full")
		b, _ = json.Marshal(got)
		if err != nil || !strings.Contains(string(b), want) || notes != "" || got["count"] != 1.0 {
			t.Errorf("%s --full: err=%v notes=%q out=%s", cmd, err, notes, b)
		}
	}
}
