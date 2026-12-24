package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// The framework hands the provider's client to resources, data sources and
// ephemeral resources through three methods that differ only in their types.
// Each object embeds the one that fits and reads its client field.

type resourceClient struct{ client *contabo.ClientWithResponses }

func (r *resourceClient) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

type dataSourceClient struct{ client *contabo.ClientWithResponses }

func (d *dataSourceClient) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

type ephemeralClient struct{ client *contabo.ClientWithResponses }

func (e *ephemeralClient) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.client = clientFrom(req.ProviderData, &resp.Diagnostics)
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

// mayHaveActed reports whether Contabo may have done what a call asked for although
// the call failed: the connection broke, or the answer came from a gateway or from
// a fault in the middle of the work, or is one the API description does not know.
func mayHaveActed(err error) bool {
	var refused *contabo.APIError
	return err != nil && (!errors.As(err, &refused) || refused.LeavesOpen())
}

// undocumentedAnswer reports whether a call got an answer that is neither a refusal
// nor the success Contabo describes. Unlike mayHaveActed it says no to a failed
// login or a broken connection, so something did answer the call.
func undocumentedAnswer(err error) bool {
	var answer *contabo.APIError
	return errors.As(err, &answer) && answer.Undocumented()
}

// pollEvery is the pause between two looks at something Contabo is still
// working on, such as a server being installed. The tests shorten it.
var pollEvery = 5 * time.Second

// waitFor asks done again and again until it says yes, fails, or limit has
// passed. what completes "… is still not done after 10m0s", for example
// "the installation of server 123".
func waitFor(ctx context.Context, limit time.Duration, what string, done func(ctx context.Context) (bool, error)) error {
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		finished, err := done(limited)
		switch {
		case err != nil && limited.Err() != nil && ctx.Err() == nil:
			// The limit ran out in the middle of a call.
			return fmt.Errorf("%s is still not done after %s", what, limit)
		case err != nil:
			return err
		case finished:
			return nil
		}
		select {
		case <-limited.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s is still not done after %s", what, limit)
		case <-time.After(pollEvery):
		}
	}
}

// unexpectedAnswer is the error for an answer that is neither a refusal, which the
// client reports, nor what Contabo's description promises for a success.
func unexpectedAnswer(reply interface{ Status() string }) error {
	return fmt.Errorf("the answer was %q and not the one Contabo describes for a success, so the change is not recorded. "+
		"Something between here and Contabo may have answered. The next apply sends it again", reply.Status())
}
