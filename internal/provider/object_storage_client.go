package provider

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// Contabo's description promises a cancellation date for every object storage,
// also for one that nobody has cancelled, and does not say what stands there
// then. The generated client accepts nothing but a day: an empty or missing
// value fails the whole answer. After an order that would lose the id of a
// storage that is already being billed, so the date is put right before the
// client sees it.
type objectStorageResourceClient struct{ resourceClient }

func (r *objectStorageResourceClient) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.resourceClient.Configure(ctx, req, resp)
	r.client = withCancelDates(r.client)
}

type objectStorageDataSourceClient struct{ dataSourceClient }

func (d *objectStorageDataSourceClient) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.dataSourceClient.Configure(ctx, req, resp)
	d.client = withCancelDates(d.client)
}

func withCancelDates(client *contabo.ClientWithResponses) *contabo.ClientWithResponses {
	if client == nil {
		return nil
	}
	plain, ok := client.ClientInterface.(*contabo.Client)
	if !ok {
		return client
	}
	changed := *plain
	changed.Client = cancelDates{plain.Client}
	return &contabo.ClientWithResponses{ClientInterface: &changed}
}

type cancelDates struct{ contabo.HttpRequestDoer }

var (
	noCancelDate   = regexp.MustCompile(`"cancelDate"\s*:\s*(?:null|"")`)
	longCancelDate = regexp.MustCompile(`"cancelDate"\s*:\s*"(\d{4}-\d\d-\d\d)[T ][^"]*"`)
)

func (c cancelDates) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.HttpRequestDoer.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	// Year 1 is the zero time, which cancelDate turns into null.
	body = noCancelDate.ReplaceAll(body, []byte(`"cancelDate":"0001-01-01"`))
	body = longCancelDate.ReplaceAll(body, []byte(`"cancelDate":"$1"`))
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}
