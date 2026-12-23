package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// The framework hands the provider's client to resources and data sources
// through methods that differ only in their types. Each object embeds the one
// that fits and reads its client field.

type resourceClient struct{ client *contabo.ClientWithResponses }

func (r *resourceClient) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

type dataSourceClient struct{ client *contabo.ClientWithResponses }

func (d *dataSourceClient) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func clientFrom(providerData any, diags *diag.Diagnostics) *contabo.ClientWithResponses {
	// Nil while OpenTofu validates a configuration, before the provider itself
	// has been configured.
	if providerData == nil {
		return nil
	}
	client, ok := providerData.(*contabo.ClientWithResponses)
	if !ok {
		diags.AddError("Provider handed over the wrong client",
			fmt.Sprintf("Got %T. This is a fault in the provider; please report it.", providerData))
	}
	return client
}

// errNoData is for an answer that carries a success status but not the object
// the description promises.
var errNoData = errors.New("the answer from Contabo lacks the object its API description promises")

// one returns the single element Contabo wraps every object in: even a call
// for one tag answers with a list under "data". envelope is the reply's
// JSON200 or JSON201, which is nil when the answer was not JSON.
func one[E, T any](envelope *E, data func(*E) []T) (T, error) {
	var zero T
	if envelope == nil {
		return zero, errNoData
	}
	items := data(envelope)
	if len(items) == 0 {
		return zero, errNoData
	}
	return items[0], nil
}

// apiFailure reports a failed call. doing completes "Could not …".
func apiFailure(diags *diag.Diagnostics, doing string, err error) {
	diags.AddError("Could not "+doing, err.Error())
}
