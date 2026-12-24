package provider

import (
	"bytes"
	"context"
	"encoding/json"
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

// changeReply is the answer to a call that changes something.
type changeReply interface {
	Status() string
	GetBody() []byte
}

// made is one for the answer to a change. The change counts as made with any 2xx,
// so without the object it is not known what came of it.
func made[E, T any](reply changeReply, envelope *E, data func(*E) []T) (T, error) {
	object, err := one(envelope, data)
	if err != nil {
		err = fmt.Errorf("the answer was %q, which is a success, but %w. The change may have been made: look for it "+
			"at Contabo before applying again", reply.Status(), err)
	}
	return object, err
}

// astray reports whether a change was answered with a success but with something
// else than Contabo's JSON in it, such as a page. It matters where Contabo does not
// report what was changed, so that nothing would ever show that Contabo has not got
// it. An empty answer is taken for Contabo's. decoded is whether the reply's JSON200
// or JSON201 is there.
func astray(reply changeReply, decoded bool) bool {
	return !decoded && len(bytes.TrimSpace(reply.GetBody())) > 0
}

// apiFailure reports a failed call. doing completes "Could not …".
func apiFailure(diags *diag.Diagnostics, doing string, err error) {
	text := err.Error()
	// These come from decoding, which only a success (2xx) gets to.
	var wrongType *json.UnmarshalTypeError
	var wrongTime *time.ParseError
	if errors.As(err, &wrongType) || errors.As(err, &wrongTime) {
		text = "the call was answered with a success (2xx), but the answer is not as Contabo describes it. " +
			"If it was to change something, the change may have been made: " + text
	}
	diags.AddError("Could not "+doing, text)
}

// mayHaveActed reports whether Contabo may have done what a call asked for although
// the call failed: the connection broke, or the answer came from a gateway or from
// a fault in the middle of the work, or is a redirect that says neither yes nor no.
func mayHaveActed(err error) bool {
	var refused *contabo.APIError
	return err != nil && (!errors.As(err, &refused) || refused.LeavesOpen())
}

// inconclusiveAnswer reports whether a call got an answer that is neither a refusal
// nor a success. Unlike mayHaveActed it says no to a failed
// login or a broken connection, so something did answer the call.
func inconclusiveAnswer(err error) bool {
	var answer *contabo.APIError
	return errors.As(err, &answer) && answer.Inconclusive()
}

// pollEvery is the pause between two looks at something Contabo is still
// working on, such as a server being installed. The tests shorten it.
var pollEvery = lookEvery

const lookEvery = 5 * time.Second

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

// unexpectedAnswer is the error for an answer that is astray.
func unexpectedAnswer(reply changeReply) error {
	return fmt.Errorf("the answer was %q but did not come in the form Contabo describes, so the change is not recorded. "+
		"Something between here and Contabo may have answered", reply.Status())
}
