package merchant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"google.golang.org/api/option"
)

// productServer serves total products, at most pageMax per page, as the API
// does with a page size above its maximum or with a short page.
func productServer(t *testing.T, total, pageMax int) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
		if size <= 0 || size > pageMax {
			size = pageMax
		}
		start, _ := strconv.Atoi(r.URL.Query().Get("pageToken"))
		end := min(start+size, total)
		items := []map[string]string{}
		for i := start; i < end; i++ {
			items = append(items, map[string]string{"offerId": strconv.Itoa(i)})
		}
		resp := map[string]any{"products": items}
		if end < total {
			resp["nextPageToken"] = strconv.Itoa(end)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return &Client{opts: []option.ClientOption{option.WithEndpoint(srv.URL), option.WithoutAuthentication()}}
}

func TestListProductsPagesLoseNoItem(t *testing.T) {
	for _, tc := range []struct{ total, pageMax, limit int }{
		{100, 40, 50},  // short pages
		{100, 10, 25},  // limit above the API maximum
		{100, 100, 50}, // one page per call
		{100, 30, 100}, // the last page ends at the limit
		{7, 100, 50},   // fewer items than the limit
		{95, 10, 0},    // no limit: everything in one call
	} {
		t.Run(fmt.Sprintf("total=%d,pageMax=%d,limit=%d", tc.total, tc.pageMax, tc.limit), func(t *testing.T) {
			c := productServer(t, tc.total, tc.pageMax)
			next, token := 0, ""
			for {
				items, tok, err := c.ListProducts(context.Background(), "accounts/1", int32(tc.limit), token)
				if err != nil {
					t.Fatal(err)
				}
				if tc.limit > 0 && len(items) > tc.limit {
					t.Fatalf("%d items for limit %d", len(items), tc.limit)
				}
				for _, p := range items {
					if p.GetOfferId() != strconv.Itoa(next) {
						t.Fatalf("got item %s, want %d", p.GetOfferId(), next)
					}
					next++
				}
				if tok == "" {
					break
				}
				token = tok
			}
			if next != tc.total {
				t.Fatalf("read %d of %d items", next, tc.total)
			}
		})
	}
}

func TestCredType(t *testing.T) {
	dir := t.TempDir()
	user := filepath.Join(dir, "u.json")
	sa := filepath.Join(dir, "s.json")
	_ = os.WriteFile(user, []byte(`{"type":"authorized_user"}`), 0o600)
	_ = os.WriteFile(sa, []byte(`{"type":"service_account"}`), 0o600)
	if credType(user) != option.AuthorizedUser || credType(sa) != option.ServiceAccount {
		t.Fatal("credential type detection wrong")
	}
}
