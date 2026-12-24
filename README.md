# merchant-cli

Command-line tool for Google Merchant Center. Single binary, JSON output, service account auth.

Uses the [Merchant API v1](https://developers.google.com/merchant/api/reference/rest) throughout (accounts, products, reports/MCQL). The Content API for Shopping v2.1 was sunset on 2026-08-18 and is no longer used.

## Install

### From source

```bash
go install github.com/nicolasacchi/merchant-cli/cmd/merchant-cli@latest
```

### From release

Download the archive for your platform from [Releases](https://github.com/nicolasacchi/merchant-cli/releases). Archive names include the version (`merchant-cli_<version>_<os>_<arch>.tar.gz`), so pick the asset on that page, then:

```bash
tar xzf merchant-cli_<version>_<os>_<arch>.tar.gz
mv merchant-cli ~/.local/bin/
```

### From source (local)

```bash
git clone https://github.com/nicolasacchi/merchant-cli.git
cd merchant-cli
make install   # injects the git tag as the version
```

## Authentication

Uses the standard Google Cloud credential chain:

1. `GOOGLE_APPLICATION_CREDENTIALS` environment variable (service account JSON key)
2. Application Default Credentials (`gcloud auth application-default login`)

Flags `--credentials <file>` (service account or authorized_user JSON) and `--quota-project <gcp-project>` override the environment.

### One-time GCP registration (required)

The Merchant API v1 rejects every call with `401 GCP_NOT_REGISTERED` until the GCP project behind the credentials is registered with the Merchant account. Run it once with credentials that have **ADMIN** access on the Merchant account, either the service account (if it is an admin user in Merchant Center > Settings > Account access) or an admin's own Google credentials:

```bash
# service account with ADMIN access
merchant-cli setup register-gcp --id 123456789 --yes

# or an admin user. Google blocks gcloud's built-in OAuth client for the
# content scope ("This app is blocked"), so use your own Desktop OAuth client
gcloud auth application-default login --client-id-file=<oauth-client.json> \
  --scopes=https://www.googleapis.com/auth/content,https://www.googleapis.com/auth/cloud-platform
merchant-cli setup register-gcp --id 123456789 \
  --credentials ~/.config/gcloud/application_default_credentials.json \
  --developer-email <admin-email> --quota-project <gcp-project> --yes

merchant-cli setup status --id 123456789   # read-only check
```

Without `--yes` the command is a dry run. `--developer-email` is optional (a Google Account, not a service account; it gets the API developer role). Google considers registration complete once at least one Merchant Center user has the API developer role. The service account must also be a user of the Merchant account to read data.

## Merchant ID

Provide the Merchant Center account ID via:

- `--id` flag on any command
- `MERCHANT_ID` environment variable

## Usage

### Accounts

```bash
# List accessible accounts
merchant-cli accounts list

# Get account details
merchant-cli accounts get --id 123456789

# Account issues (Merchant API accountIssues; replaces the old accountstatuses)
merchant-cli accounts status --id 123456789
```

### Products

```bash
# List products
merchant-cli products list --max-results 10          # short rows: name, offerId, title, brand, availability, prices
merchant-cli products list --max-results 10 --full   # every field of the API

# Get a specific product
merchant-cli products get "it~IT~12345"   # contentLanguage~feedLabel~offerId

# Search products by title/offer id/brand (MCQL product_view, server-side)
merchant-cli products search "red mug" --max-results 20

# Product approval statuses
merchant-cli products status --max-results 10
```

### Reports (MCQL)

```bash
# Raw MCQL query
merchant-cli report run "SELECT product_view.id, product_view.title FROM product_view LIMIT 5"

# Product performance (clicks, impressions, CTR)
merchant-cli report performance --start-date 2026-02-16 --end-date 2026-02-22 --limit 20

# Product issues (disapproved products)
merchant-cli report issues --limit 50

# Competitive visibility (--category-id, a Google product category ID, is required)
merchant-cli report competitive --start-date 2026-02-16 --end-date 2026-02-22 --category-id 491 --country IT --limit 20
```

## Output

All commands output JSON to stdout.

- `products list` and `products status` print short rows and say on stderr what they leave out (`status` lists each issue once, with all its `reportingContexts`); `--full` prints everything.
- `count` is the number of items printed. When `nextPageToken` is not empty, more exist: pass it to `--page-token`.
- Reports and `products search` stop at `--limit` / `--max-results`. When more rows exist the output has `"truncated": true` and a note goes to stderr. `0` reads all rows.

Example:

```json
{
  "row_count": 3,
  "rows": [
    {"offerId": "12345", "title": "Red mug", "clicks": "150", "impressions": "2000"}
  ]
}
```

## License

MIT
