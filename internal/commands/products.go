package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"cloud.google.com/go/shopping/merchant/products/apiv1/productspb"
	"github.com/nicolasacchi/clicore/cierrors"
	"github.com/nicolasacchi/merchant-cli/internal/output"
	"github.com/spf13/cobra"
)

var (
	productsMaxResults int32
	productsPageToken  string
	productsFull       bool
)

// Fields left out of the short rows, named in the note on stderr.
const (
	listOmitted   = "language, feed label, data source, productStatus and the other top-level fields, description, links, images, shipping, custom labels and the other attributes"
	statusOmitted = "issue resolution, issue texts, documentation links, issue countries and the status dates"
)

// shortProduct is the default row of products list.
type shortProduct struct {
	Name         string          `json:"name"`
	OfferID      string          `json:"offerId"`
	Title        string          `json:"title"`
	Brand        string          `json:"brand,omitempty"`
	Availability string          `json:"availability,omitempty"`
	Price        json.RawMessage `json:"price,omitempty"`
	SalePrice    json.RawMessage `json:"salePrice,omitempty"`
}

func shortenProduct(p *productspb.Product) (shortProduct, error) {
	a := p.GetProductAttributes()
	s := shortProduct{Name: p.GetName(), OfferID: p.GetOfferId(), Title: a.GetTitle(), Brand: a.GetBrand()}
	if a.GetAvailability() != productspb.Availability_AVAILABILITY_UNSPECIFIED {
		s.Availability = a.GetAvailability().String()
	}
	var err error
	if a.GetPrice() != nil {
		if s.Price, err = output.ProtoToRaw(a.GetPrice()); err != nil {
			return s, err
		}
	}
	if a.GetSalePrice() != nil {
		if s.SalePrice, err = output.ProtoToRaw(a.GetSalePrice()); err != nil {
			return s, err
		}
	}
	return s, nil
}

// shortIssue is one issue with every reporting context it applies to; the API
// repeats the issue once per context.
type shortIssue struct {
	Code              string   `json:"code"`
	Severity          string   `json:"severity"`
	Attribute         string   `json:"attribute,omitempty"`
	ReportingContexts []string `json:"reportingContexts"`
}

// shortStatus is the default productStatus of products status.
type shortStatus struct {
	DestinationStatuses []json.RawMessage `json:"destinationStatuses"`
	Issues              []*shortIssue     `json:"issues"`
}

// shortenStatus keeps where the product is approved and, for each issue, what
// it is and what it affects.
func shortenStatus(st *productspb.ProductStatus) (shortStatus, error) {
	short := shortStatus{DestinationStatuses: []json.RawMessage{}, Issues: []*shortIssue{}}
	for _, d := range st.GetDestinationStatuses() {
		raw, err := output.ProtoToRaw(d)
		if err != nil {
			return short, err
		}
		short.DestinationStatuses = append(short.DestinationStatuses, raw)
	}
	type key struct{ code, severity, attribute string }
	seen := map[key]*shortIssue{}
	for _, i := range st.GetItemLevelIssues() {
		k := key{i.GetCode(), i.GetSeverity().String(), i.GetAttribute()}
		if seen[k] == nil {
			seen[k] = &shortIssue{Code: k.code, Severity: k.severity, Attribute: k.attribute}
			short.Issues = append(short.Issues, seen[k])
		}
		seen[k].ReportingContexts = append(seen[k].ReportingContexts, i.GetReportingContext().String())
	}
	return short, nil
}

func noteOmitted(n int, fields string) {
	if n > 0 {
		fmt.Fprintf(os.Stderr, "note: short rows, without %s; use --full for everything\n", fields)
	}
}

var productsCmd = &cobra.Command{
	Use:   "products",
	Short: "Manage Merchant Center products",
}

var productsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List processed products",
	RunE: func(cmd *cobra.Command, args []string) error {
		mid, err := requireMerchantID()
		if err != nil {
			return err
		}
		if err := checkLimit("max-results", int(productsMaxResults)); err != nil {
			return err
		}
		items, next, err := newService().ListProducts(ctx(), "accounts/"+mid, productsMaxResults, productsPageToken)
		if err != nil {
			return WrapAPIError(err)
		}
		if productsFull {
			return output.PrintProtos("products", items, next)
		}
		rows := make([]shortProduct, 0, len(items))
		for _, p := range items {
			s, err := shortenProduct(p)
			if err != nil {
				return err
			}
			rows = append(rows, s)
		}
		noteOmitted(len(rows), listOmitted)
		return output.PrintJSON(map[string]any{"products": rows, "count": len(rows), "nextPageToken": next})
	},
}

var productsGetCmd = &cobra.Command{
	Use:   "get <product-id>",
	Short: "Get product details",
	Long:  "Get a processed product. <product-id> is the Merchant API product id (contentLanguage~feedLabel~offerId, e.g. it~IT~12345) or a full name accounts/<id>/products/<id>.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Without an id the API lists the products, and the answer reads as {}.
		name := strings.TrimSpace(args[0])
		id := name
		if strings.HasPrefix(name, "accounts/") {
			_, id, _ = strings.Cut(name, "/products/")
		}
		if id == "" {
			return &cierrors.APIError{Kind: "validation", Detail: "product id is empty; expected contentLanguage~feedLabel~offerId"}
		}
		mid, err := requireMerchantID()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(name, "accounts/") {
			name = fmt.Sprintf("accounts/%s/products/%s", mid, name)
		}
		resp, err := newService().GetProduct(ctx(), name)
		if err != nil {
			return WrapAPIError(err)
		}
		return output.PrintProto(resp)
	},
}

// mcqlString escapes a value for use inside a single-quoted MCQL literal.
func mcqlString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `'`, `\'`)
}

// searchFields are the product_view fields searched. MCQL has no OR, so each
// field gets its own single-predicate query; results are merged client-side.
var searchFields = []string{"title", "offer_id", "brand"}

func buildSearchQuery(field, q string, limit int) string {
	pat := "%" + mcqlString(q) + "%"
	return fmt.Sprintf(`SELECT product_view.id, product_view.offer_id, product_view.title, product_view.brand, `+
		`product_view.aggregated_reporting_context_status FROM product_view `+
		`WHERE product_view.%s LIKE '%s' %s`,
		field, pat, limitClause(limit))
}

func searchProducts(q, mid string, limit int) error {
	if err := checkLimit("max-results", limit); err != nil {
		return err
	}
	svc := newService()
	seen := map[string]bool{}
	raws := make([]json.RawMessage, 0)
	for _, f := range searchFields {
		rows, err := svc.SearchReport(ctx(), "accounts/"+mid, buildSearchQuery(f, q, limit), probeRows(limit))
		if err != nil {
			return WrapAPIError(fmt.Errorf("report search: %w", err))
		}
		for _, row := range rows {
			key := row.GetProductView().GetId()
			if key == "" {
				key = row.GetProductView().GetOfferId()
			}
			if key != "" && seen[key] {
				continue
			}
			seen[key] = true
			b, err := output.ProtoToRaw(row)
			if err != nil {
				return err
			}
			raws = append(raws, b)
		}
	}
	more := limit > 0 && len(raws) > limit
	if more {
		raws = raws[:limit]
	}
	out := map[string]any{"row_count": len(raws), "rows": raws, "query": q}
	if more {
		markTruncated(out, "max-results", limit)
	}
	return output.PrintJSON(out)
}

var productsSearchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Search products by title, brand, or offer ID (MCQL product_view)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mid, err := requireMerchantID()
		if err != nil {
			return err
		}
		return searchProducts(args[0], mid, int(productsMaxResults))
	},
}

var productsStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "List product statuses (productStatus on processed products)",
	RunE: func(cmd *cobra.Command, args []string) error {
		mid, err := requireMerchantID()
		if err != nil {
			return err
		}
		if err := checkLimit("max-results", int(productsMaxResults)); err != nil {
			return err
		}
		items, next, err := newService().ListProducts(ctx(), "accounts/"+mid, productsMaxResults, productsPageToken)
		if err != nil {
			return WrapAPIError(err)
		}
		type row struct {
			Name   string `json:"name"`
			Offer  string `json:"offerId"`
			Title  string `json:"title"`
			Status any    `json:"productStatus"`
		}
		rows := make([]row, 0, len(items))
		for _, p := range items {
			var status any
			if productsFull {
				status, err = output.ProtoToRaw(p.GetProductStatus())
			} else {
				status, err = shortenStatus(p.GetProductStatus())
			}
			if err != nil {
				return err
			}
			rows = append(rows, row{Name: p.GetName(), Offer: p.GetOfferId(), Title: p.GetProductAttributes().GetTitle(), Status: status})
		}
		if !productsFull {
			noteOmitted(len(rows), statusOmitted)
		}
		return output.PrintJSON(map[string]any{"statuses": rows, "count": len(rows), "nextPageToken": next})
	},
}

func init() {
	for _, c := range []*cobra.Command{productsListCmd, productsSearchCmd, productsStatusCmd} {
		c.Flags().Int32Var(&productsMaxResults, "max-results", 50, "Maximum results to return (0: all)")
	}
	for _, c := range []*cobra.Command{productsListCmd, productsStatusCmd} {
		c.Flags().BoolVar(&productsFull, "full", false, "Print every field of the API instead of short rows")
	}
	productsListCmd.Flags().StringVar(&productsPageToken, "page-token", "", "Pagination token")
	productsStatusCmd.Flags().StringVar(&productsPageToken, "page-token", "", "Pagination token")
	productsCmd.AddCommand(productsListCmd, productsGetCmd, productsSearchCmd, productsStatusCmd)
}
