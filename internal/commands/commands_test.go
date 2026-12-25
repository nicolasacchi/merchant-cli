package commands

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"cloud.google.com/go/shopping/merchant/accounts/apiv1/accountspb"
	"cloud.google.com/go/shopping/merchant/products/apiv1/productspb"
	"cloud.google.com/go/shopping/merchant/reports/apiv1/reportspb"
	"github.com/nicolasacchi/clicore/cierrors"
	"github.com/spf13/cobra"
)

type fakeService struct {
	err        error
	gotParent  string
	gotName    string
	gotQuery   string
	queries    []string
	rows       []*reportspb.ReportRow
	gotLimit   int
	gotAccount string
	gotEmail   string
	registered int
	stored     int // rows in the simulated report table
	products   []*productspb.Product
}

// reportRows answers like the reports API: the LIMIT of the query decides.
func (f *fakeService) reportRows(q string) []*reportspb.ReportRow {
	n := f.stored
	if m := regexp.MustCompile(`LIMIT (\d+)`).FindStringSubmatch(q); m != nil {
		limit, _ := strconv.Atoi(m[1])
		n = min(n, limit)
	}
	rows := []*reportspb.ReportRow{}
	for i := range n {
		rows = append(rows, &reportspb.ReportRow{ProductView: &reportspb.ProductView{Id: ptr(strconv.Itoa(i))}})
	}
	return rows
}

func (f *fakeService) ListAccounts(context.Context, int32, string) ([]*accountspb.Account, string, error) {
	return []*accountspb.Account{{Name: "accounts/1", AccountName: "Shop"}}, "tok", f.err
}
func (f *fakeService) GetAccount(_ context.Context, n string) (*accountspb.Account, error) {
	f.gotName = n
	return &accountspb.Account{Name: n}, f.err
}
func (f *fakeService) ListAccountIssues(_ context.Context, p string, _ int32, _ string) ([]*accountspb.AccountIssue, string, error) {
	f.gotParent = p
	return []*accountspb.AccountIssue{{Title: "Missing policy"}}, "", f.err
}
func (f *fakeService) ListProducts(_ context.Context, p string, _ int32, _ string) ([]*productspb.Product, string, error) {
	f.gotParent = p
	if f.products != nil {
		return f.products, "tok", f.err
	}
	return []*productspb.Product{{Name: p + "/products/it~IT~1", OfferId: "1"}}, "", f.err
}
func (f *fakeService) GetProduct(_ context.Context, n string) (*productspb.Product, error) {
	f.gotName = n
	return &productspb.Product{Name: n}, f.err
}
func (f *fakeService) SearchReport(_ context.Context, p, q string, l int) ([]*reportspb.ReportRow, error) {
	f.gotParent, f.gotQuery, f.gotLimit = p, q, l
	f.queries = append(f.queries, q)
	if f.stored > 0 {
		return f.reportRows(q), f.err
	}
	if f.rows != nil {
		return f.rows, f.err
	}
	return []*reportspb.ReportRow{{}}, f.err
}
func (f *fakeService) RegisterGcp(_ context.Context, a, e string) (*accountspb.DeveloperRegistration, error) {
	f.gotAccount, f.gotEmail = a, e
	f.registered++
	return &accountspb.DeveloperRegistration{Name: "accounts/" + a + "/developerRegistration"}, f.err
}
func (f *fakeService) GetDeveloperRegistration(_ context.Context, a string) (*accountspb.DeveloperRegistration, error) {
	f.gotAccount = a
	return &accountspb.DeveloperRegistration{Name: "accounts/" + a + "/developerRegistration"}, f.err
}

func setup(t *testing.T) *fakeService {
	t.Helper()
	f := &fakeService{}
	orig, origID := newService, merchantID
	newService = func() service { return f }
	merchantID = "123456789"
	t.Cleanup(func() { newService, merchantID, registerYes, registerEmail, quotaProject = orig, origID, false, "", "" })
	return f
}

func capture(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	err := fn()
	_ = w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b), err
}

func TestAccountsStatusUsesAccountIssues(t *testing.T) {
	f := setup(t)
	out, err := capture(t, func() error { return accountsStatusCmd.RunE(accountsStatusCmd, nil) })
	if err != nil || f.gotParent != "accounts/123456789" || !strings.Contains(out, "Missing policy") {
		t.Fatalf("err=%v parent=%q out=%s", err, f.gotParent, out)
	}
}

func TestAccountsGet(t *testing.T) {
	f := setup(t)
	if _, err := capture(t, func() error { return accountsGetCmd.RunE(accountsGetCmd, nil) }); err != nil || f.gotName != "accounts/123456789" {
		t.Fatalf("err=%v name=%q", err, f.gotName)
	}
}

func TestInvalidMerchantID(t *testing.T) {
	setup(t)
	merchantID = "abc"
	if err := accountsGetCmd.RunE(accountsGetCmd, nil); err == nil {
		t.Fatal("want error for non-numeric id")
	}
	merchantID = ""
	t.Setenv("MERCHANT_ID", "")
	if err := accountsGetCmd.RunE(accountsGetCmd, nil); err == nil {
		t.Fatal("want error for missing id")
	}
}

func TestProductsGetBuildsName(t *testing.T) {
	f := setup(t)
	if _, err := capture(t, func() error { return productsGetCmd.RunE(productsGetCmd, []string{"it~IT~42"}) }); err != nil {
		t.Fatal(err)
	}
	if f.gotName != "accounts/123456789/products/it~IT~42" {
		t.Fatalf("name=%q", f.gotName)
	}
	if _, err := capture(t, func() error { return productsGetCmd.RunE(productsGetCmd, []string{"accounts/9/products/x"}) }); err != nil || f.gotName != "accounts/9/products/x" {
		t.Fatalf("full name passthrough failed: %q %v", f.gotName, err)
	}
}

func TestProductsGetRefusesAnEmptyID(t *testing.T) {
	for _, id := range []string{"", "  ", "accounts/9/products/", "accounts/9/products", "accounts/9"} {
		f := setup(t)
		out, err := capture(t, func() error { return productsGetCmd.RunE(productsGetCmd, []string{id}) })
		var aerr *cierrors.APIError
		if !errors.As(err, &aerr) || aerr.Kind != "validation" {
			t.Errorf("%q: err = %v, want a validation error", id, err)
		}
		if f.gotName != "" || out != "" {
			t.Errorf("%q: asked for %q, printed %q", id, f.gotName, out)
		}
	}
}

func TestProductsStatus(t *testing.T) {
	setup(t)
	out, err := capture(t, func() error { return productsStatusCmd.RunE(productsStatusCmd, nil) })
	if err != nil || !strings.Contains(out, `"offerId": "1"`) {
		t.Fatalf("err=%v out=%s", err, out)
	}
}

func TestProductsSearchUsesMCQLAndEscapes(t *testing.T) {
	f := setup(t)
	productsMaxResults = 7
	if _, err := capture(t, func() error { return productsSearchCmd.RunE(productsSearchCmd, []string{`o'brien`}) }); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != len(searchFields) || f.gotLimit != 8 || f.gotParent != "accounts/123456789" {
		t.Fatalf("queries=%q limit=%d parent=%q", f.queries, f.gotLimit, f.gotParent)
	}
	for i, q := range f.queries {
		if !strings.Contains(q, "FROM product_view") || !strings.Contains(q, `%o\'brien%`) ||
			!strings.Contains(q, "product_view."+searchFields[i]+" LIKE") {
			t.Errorf("bad query: %q", q)
		}
		if strings.Contains(q, " OR ") || strings.Contains(q, "COUNT(") {
			t.Errorf("MCQL has no OR/COUNT: %q", q)
		}
	}
}

func TestProductsSearchDedupesAndLimits(t *testing.T) {
	f := setup(t)
	f.rows = []*reportspb.ReportRow{
		{ProductView: &reportspb.ProductView{Id: ptr("a")}},
		{ProductView: &reportspb.ProductView{Id: ptr("b")}},
	}
	productsMaxResults = 2
	out, err := capture(t, func() error { return productsSearchCmd.RunE(productsSearchCmd, []string{"x"}) })
	if err != nil || !strings.Contains(out, `"row_count": 2`) {
		t.Fatalf("err=%v out=%s", err, out)
	}
	productsMaxResults = 50
	out, _ = capture(t, func() error { return productsSearchCmd.RunE(productsSearchCmd, []string{"x"}) })
	if !strings.Contains(out, `"row_count": 2`) {
		t.Fatalf("not deduplicated across queries: %s", out)
	}
}

func TestProductsSearchNoMatchPrintsEmptyArray(t *testing.T) {
	f := setup(t)
	f.rows = []*reportspb.ReportRow{}
	productsMaxResults = 3
	out, err := capture(t, func() error { return productsSearchCmd.RunE(productsSearchCmd, []string{"zzz"}) })
	if err != nil || !strings.Contains(out, `"rows": []`) || !strings.Contains(out, `"row_count": 0`) {
		t.Fatalf("err=%v out=%s", err, out)
	}
}

func TestReportLimitFlagsIndependent(t *testing.T) {
	for cmd, want := range map[*cobra.Command]string{reportPerformanceCmd: "50", reportIssuesCmd: "100", reportCompetitiveCmd: "50"} {
		if got := cmd.Flags().Lookup("limit").DefValue; got != want {
			t.Errorf("%s default %s want %s", cmd.Name(), got, want)
		}
	}
	f := setup(t)
	reportIssuesLimit = 100
	if _, err := capture(t, func() error { return reportIssuesCmd.RunE(reportIssuesCmd, nil) }); err != nil || !strings.Contains(f.gotQuery, "LIMIT 101") {
		t.Fatalf("err=%v q=%s", err, f.gotQuery)
	}
}

func TestGCPNotRegisteredIsActionable(t *testing.T) {
	f := setup(t)
	f.err = errors.New("googleapi: Error 401: GCP project is not registered, reason: GCP_NOT_REGISTERED")
	for name, fn := range map[string]func() error{
		"accounts": func() error { return accountsListCmd.RunE(accountsListCmd, nil) },
		"products": func() error { return productsListCmd.RunE(productsListCmd, nil) },
		"report":   func() error { return runReport("SELECT 1") },
		"status":   func() error { return setupStatusCmd.RunE(setupStatusCmd, nil) },
	} {
		_, err := capture(t, fn)
		if err == nil || !strings.Contains(err.Error(), "merchant-cli setup register-gcp --id 123456789") ||
			!errors.Is(err, f.err) {
			t.Errorf("%s: not actionable: %v", name, err)
		}
	}
	// Other errors are not decorated.
	f.err = errors.New("boom")
	if err := WrapAPIError(f.err); strings.Contains(err.Error(), "register-gcp") {
		t.Error("unrelated error decorated")
	}
}

func TestRegisterGcpDryRunThenYes(t *testing.T) {
	f := setup(t)
	registerEmail = "admin@example.com"
	if err := setupRegisterCmd.RunE(setupRegisterCmd, nil); err != nil || f.registered != 0 {
		t.Fatalf("dry run must not call API: err=%v n=%d", err, f.registered)
	}
	registerYes = true
	out, err := capture(t, func() error { return setupRegisterCmd.RunE(setupRegisterCmd, nil) })
	if err != nil || f.registered != 1 || f.gotAccount != "123456789" || f.gotEmail != "admin@example.com" || !strings.Contains(out, "developerRegistration") {
		t.Fatalf("err=%v n=%d acct=%q out=%s", err, f.registered, f.gotAccount, out)
	}
	registerEmail = ""
	if _, err := capture(t, func() error { return setupRegisterCmd.RunE(setupRegisterCmd, nil) }); err != nil || f.registered != 2 || f.gotEmail != "" {
		t.Fatalf("developer email is optional: err=%v n=%d email=%q", err, f.registered, f.gotEmail)
	}
}

func TestRegisterGcpPermissionHint(t *testing.T) {
	f := setup(t)
	registerYes = true
	f.err = errors.New("googleapi: Error 403: ... REASON:PERMISSION_DENIED_INSUFFICIENT_PERMISSIONS")
	err := setupRegisterCmd.RunE(setupRegisterCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "do not have ADMIN access on accounts/123456789") {
		t.Fatalf("want ADMIN hint, got %v", err)
	}
	// gcloud's built-in OAuth client is blocked for the content scope, so the
	// hint must point at a user-supplied client, never a bare ADC login.
	if !strings.Contains(err.Error(), "--client-id-file") {
		t.Fatalf("hint must mention --client-id-file, got %v", err)
	}
}

func ptr(s string) *string { return &s }
