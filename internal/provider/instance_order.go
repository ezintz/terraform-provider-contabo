package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

const (
	// lostAddOnsKey is where the private state keeps an order of add-ons whose answer
	// was lost.
	lostAddOnsKey = "lost_add_ons"

	// orderAgainEnv names orders, by request id and separated by commas, that the user
	// has found not to have happened.
	orderAgainEnv = "CONTABO_ORDER_AGAIN"

	// looksForOrder is how often the audit log is read right after a lost answer. A
	// gateway can give up before Contabo is done with the order.
	looksForOrder = 12
)

// lostOrder is an order, of a server or of add-ons for one, that Contabo may or may
// not have accepted.
type lostOrder struct {
	RequestID string    `json:"request_id"`
	SentAt    time.Time `json:"sent_at"`
	// AddOns are the arguments of the add-ons ordered, empty for a server.
	AddOns []string `json:"add_ons,omitempty"`
}

func newOrder(addOns ...string) lostOrder {
	return lostOrder{RequestID: uuid.NewString(), SentAt: time.Now(), AddOns: addOns}
}

// The order of a server is noted in error_message of an object without an id. Private
// state would be the place for it, but OpenTofu does not hand that to Delete when it
// replaces a tainted object, and drops it when Delete then fails.
const orderNote = "The answer to the order of this server was lost. Request id %s, sent at %s."

var orderNotePattern = regexp.MustCompile(`Request id (\S+), sent at (\S+)\.$`)

func (o lostOrder) note() string {
	return fmt.Sprintf(orderNote, o.RequestID, o.SentAt.UTC().Format(time.RFC3339))
}

// openOrder returns the order that an object without an id stands for.
func (m instanceResourceModel) openOrder() (lostOrder, error) {
	parts := orderNotePattern.FindStringSubmatch(m.ErrorMessage.ValueString())
	if parts == nil {
		return lostOrder{}, errors.New("the state file has this server without an id and does not say how it was ordered")
	}
	sent, err := time.Parse(time.RFC3339, parts[2])
	return lostOrder{RequestID: parts[1], SentAt: sent}, err
}

// stillOpen reports whether the object stands for an order that the user has not
// released, and says so.
func (r *instanceResource) stillOpen(ctx context.Context, state instanceResourceModel, diags *diag.Diagnostics) bool {
	order, err := state.openOrder()
	if err != nil {
		diags.AddError("The state file is damaged", err.Error())
		return true
	}
	if order.releasedByUser() {
		return false
	}
	r.refuseLostOrder(ctx, order, diags)
	return true
}

func notedAddOns(ctx context.Context, private privateReader, diags *diag.Diagnostics) *lostOrder {
	raw, d := private.GetKey(ctx, lostAddOnsKey)
	diags.Append(d...)
	if len(raw) == 0 {
		return nil
	}
	var order *lostOrder
	if err := json.Unmarshal(raw, &order); err != nil {
		diags.AddError("The state file is damaged", "What it notes about an order whose answer was lost cannot be read: "+err.Error())
	}
	return order
}

// noteAddOns saves order, or with nil that none is open.
func noteAddOns(ctx context.Context, private privateWriter, order *lostOrder, diags *diag.Diagnostics) {
	raw, err := json.Marshal(order)
	if err != nil {
		diags.AddError("Could not note the order in the state file", err.Error())
		return
	}
	diags.Append(private.SetKey(ctx, lostAddOnsKey, raw)...)
}

// releasedByUser reports whether the user says that Contabo never got the order.
func (o lostOrder) releasedByUser() bool {
	return slices.ContainsFunc(strings.Split(os.Getenv(orderAgainEnv), ","), func(id string) bool {
		return strings.EqualFold(strings.TrimSpace(id), o.RequestID)
	})
}

// mayHaveOrdered is mayHaveActed for an order: nothing is sent when the login fails,
// and noting an order then would block the next apply for no reason.
func mayHaveOrdered(err error) bool {
	var login *contabo.LoginError
	return mayHaveActed(err) && !errors.As(err, &login)
}

// loggedServer returns the server the audit log names for an order, or 0. on is the
// server that add-ons were ordered for, or 0.
//
// That the log has the request id the client sent, and at once, was seen with a tag. Its entries for new servers have the same fields, but nobody has
// watched an order. So an entry proves the order, and a missing one proves nothing.
func (r *instanceResource) loggedServer(ctx context.Context, order lostOrder, on int64) (int64, error) {
	entries, err := contabo.All(func(page, size *int64) ([]contabo.InstancesAuditResponse, contabo.PaginationMeta, error) {
		reply, err := r.client.RetrieveInstancesAuditsListWithResponse(ctx, &contabo.RetrieveInstancesAuditsListParams{
			Page: page, Size: size, RequestId: &order.RequestID,
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		// Compared here as well, in case Contabo ignores the filter.
		if strings.EqualFold(e.RequestId, order.RequestID) && (e.InstanceId == on || (on == 0 && e.Action == "CREATED")) {
			return e.InstanceId, nil
		}
	}
	return 0, nil
}

// findOrder looks for an order right after its answer was lost. A look that fails is
// no reason to stop, because what lost the answer can spoil it too.
func (r *instanceResource) findOrder(ctx context.Context, limit time.Duration, order lostOrder, on int64) int64 {
	looks, found := 0, int64(0)
	err := waitFor(ctx, limit, "the search for the order", func(ctx context.Context) (bool, error) {
		looks++
		if id, err := r.loggedServer(ctx, order, on); err == nil {
			found = id
		}
		return found != 0 || looks >= looksForOrder, nil
	})
	if err != nil {
		return 0
	}
	return found
}

// refuseLostOrder reports an order of a server that is still open. The server is not
// taken into the state when the log names it by now: OpenTofu holds the failed
// creation for tainted, which a provider cannot change, and the next apply would
// cancel the server.
func (r *instanceResource) refuseLostOrder(ctx context.Context, order lostOrder, diags *diag.Diagnostics) {
	sent := order.SentAt.UTC().Format(time.RFC3339)
	id, err := r.loggedServer(ctx, order, 0)
	if id != 0 {
		diags.AddError("The server was ordered, but OpenTofu does not manage it yet",
			fmt.Sprintf("On %s an earlier apply ordered a server and the answer was lost (request id %s). By now Contabo's audit log shows that "+
				"it is server %d. Run `tofu state rm` with the address of this resource and `tofu import` with its address and %d. The next apply "+
				"records the values of the configuration without installing or ordering anything.", sent, order.RequestID, id, id))
		return
	}
	why := "Contabo's audit log has no entry for it, which does not prove that there is no server."
	if err != nil {
		why = "Contabo's audit log could not be read: " + err.Error()
	}
	diags.AddError("It is not known whether a server was ordered",
		fmt.Sprintf("On %s an earlier apply ordered a server and the answer was lost (request id %s). %s\n\n"+
			"Another order could mean paying for two servers, so OpenTofu does not send one. "+
			"Look in the customer panel for a server made at that time. Then:\n\n"+
			"- If there is one, run `tofu state rm` with the address of this resource and `tofu import` with its address and the number of the server. "+
			"The next apply records the values of the configuration without installing or ordering anything.\n"+
			"- If there is none, set the environment variable %s=%s for the next plan and apply. That orders the server.",
			sent, order.RequestID, why, orderAgainEnv, order.RequestID))
}

// orderAddOns orders add-ons for a server that exists, except those that an earlier
// order whose answer was lost turns out to have brought.
func (r *instanceResource) orderAddOns(ctx context.Context, limit time.Duration, id int64, wanted []string, before privateReader, after privateWriter, diags *diag.Diagnostics) error {
	if len(wanted) == 0 {
		return nil
	}
	if noted := notedAddOns(ctx, before, diags); noted != nil {
		ordered, err := r.settleAddOns(ctx, id, *noted)
		if err != nil {
			return err
		}
		wanted = slices.DeleteFunc(wanted, func(name string) bool { return slices.Contains(ordered, name) })
	}
	if diags.HasError() {
		return nil
	}
	var body contabo.UpgradeInstanceRequest
	if slices.Contains(wanted, "private_networking_add_on") {
		body.PrivateNetworking = &contabo.PrivateNetworkingUpgradeRequest{}
	}
	if slices.Contains(wanted, "backup_add_on") {
		body.Backup = &contabo.Backup{}
	}
	if len(wanted) > 0 {
		call := newOrder(wanted...)
		_, err := r.client.UpgradeInstanceWithResponse(ctx, id, &contabo.UpgradeInstanceParams{XRequestId: call.RequestID}, body)
		if mayHaveOrdered(err) && r.findOrder(ctx, limit, call, id) == 0 {
			noteAddOns(ctx, after, &call, diags)
			return fmt.Errorf("%w\n\nContabo may have accepted the order all the same, and its audit log does not show it so far. OpenTofu has noted this "+
				"and will not order the same again by itself. Apply again to have it look; if it still cannot tell, it says what to do", err)
		}
		if err != nil && !mayHaveOrdered(err) {
			return err
		}
	}
	noteAddOns(ctx, after, nil, diags)
	return nil
}

// settleAddOns returns the add-ons that a lost order brought, or an error when that
// cannot be told.
func (r *instanceResource) settleAddOns(ctx context.Context, id int64, order lostOrder) ([]string, error) {
	if order.releasedByUser() {
		return nil, nil
	}
	found, err := r.loggedServer(ctx, order, id)
	if found != 0 {
		return order.AddOns, nil
	}
	why := "Contabo's audit log has no entry for it, which does not prove that nothing was ordered."
	if err != nil {
		why = "Contabo's audit log could not be read: " + err.Error()
	}
	return nil, fmt.Errorf("it is not known whether add-ons for server %d were ordered. On %s an earlier apply ordered %s and the answer "+
		"was lost (request id %s). %s\n\nAnother order could be billed as well, so OpenTofu does not send one. Look in the customer panel. Then:\n\n"+
		"- If the server has the add-ons, run `tofu state rm` with its address and `tofu import` with its address and %d. The next apply records "+
		"the values of the configuration without installing or ordering anything.\n"+
		"- If it does not, set the environment variable %s=%s for the next plan and apply. That orders them",
		id, order.SentAt.UTC().Format(time.RFC3339), strings.Join(order.AddOns, " and "), order.RequestID, why, id, orderAgainEnv, order.RequestID)
}

// withoutUnknowns is a planned object as it can be saved before anything is known
// about the real one.
func withoutUnknowns(planned tftypes.Value) (tftypes.Value, error) {
	return tftypes.Transform(planned, func(_ *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		if !v.IsKnown() {
			return tftypes.NewValue(v.Type(), nil), nil
		}
		return v, nil
	})
}
