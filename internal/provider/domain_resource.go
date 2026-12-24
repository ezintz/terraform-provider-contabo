package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

const (
	domainOrderLimit  = 30 * time.Minute
	domainChangeLimit = 10 * time.Minute

	domainReasonOther = "Other"
)

type domainResource struct{ resourceClient }

type domainNameserverModel struct {
	Hostname types.String `tfsdk:"hostname"`
	IPV4     types.Set    `tfsdk:"ip_v4"`
	IPV6     types.Set    `tfsdk:"ip_v6"`
}

type domainResourceModel struct {
	domainFacts
	Domain              types.String            `tfsdk:"domain"`
	Handles             *domainHandlesModel     `tfsdk:"handles"`
	Nameservers         []domainNameserverModel `tfsdk:"nameservers"`
	AuthCode            types.String            `tfsdk:"auth_code"`
	AuthCodeWO          types.String            `tfsdk:"auth_code_wo"`
	ResourceType        types.String            `tfsdk:"resource_type"`
	ResourceID          types.String            `tfsdk:"resource_id"`
	Cancelled           types.Bool              `tfsdk:"cancelled"`
	CancelReason        types.String            `tfsdk:"cancel_reason"`
	CancelReasonText    types.String            `tfsdk:"cancel_reason_text"`
	RequestedCancelDate types.String            `tfsdk:"requested_cancel_date"`
	Timeouts            timeouts.Value          `tfsdk:"timeouts"`
}

var (
	_ resource.ResourceWithConfigure      = (*domainResource)(nil)
	_ resource.ResourceWithImportState    = (*domainResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*domainResource)(nil)
	_ resource.ResourceWithValidateConfig = (*domainResource)(nil)
)

func newDomainResource() resource.Resource { return &domainResource{} }

func (r *domainResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_domain"
}

func (r *domainResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	handle := func(role string) schema.StringAttribute {
		return schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Id of the `contabo_domain_handle` that is the " + role + ".",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	addresses := func(kind string) schema.SetAttribute {
		return schema.SetAttribute{
			Optional: true, ElementType: types.StringType,
			MarkdownDescription: kind + " addresses of the name server. Needed only for a name server whose own name lies " +
				"inside the domain. Contabo does not report them, so a change made elsewhere is not noticed.",
			Validators: []validator.Set{setvalidator.SizeAtLeast(1)},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A domain registered through Contabo.\n\n" +
			"**Creating it places an order that costs money and cannot be undone**: it registers the domain, or moves it " +
			"here from another registrar when an auth code is given. The domain renews itself until it is cancelled.\n\n" +
			"**Destroying it cancels the domain.** Contabo cannot delete a domain; it stays registered and in the account " +
			"to the end of its term and then becomes free for anyone. Until then the domain cannot be ordered again: to " +
			"keep it after all, import it and set `cancelled = false`. If the domain is already cancelled, " +
			"destroying the resource sends nothing. To stop managing a domain without cancelling it, " +
			"use a `removed` block or `tofu state rm`.\n\n" +
			"A registration is waited for. A transfer from another registrar takes days, so it is only ordered; " +
			"`status` shows how far it is. If the order fails at the registry, the next `tofu apply` cancels the failed " +
			"order and places a new one.",
		Attributes: map[string]schema.Attribute{
			"domain": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Name of the domain in small letters, for example `example.com`. **Changing it cancels this " +
					"domain and orders the other one.**",
				Validators:    domainNameRules(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"handles": schema.SingleNestedAttribute{
				Required: true,
				MarkdownDescription: "The contacts of the domain. One handle may fill all roles. Can be changed in place, but some " +
					"registries treat a new owner as a change of ownership.",
				Attributes: map[string]schema.Attribute{
					"owner": handle("owner of the domain"),
					"admin": handle("administrative contact"),
					"tech":  handle("technical contact"),
					"zone":  handle("contact for the DNS zone"),
				},
			},
			"nameservers": schema.SetNestedAttribute{
				Required:            true,
				MarkdownDescription: "The name servers that answer for the domain. Can be changed in place.",
				Validators:          []validator.Set{setvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"hostname": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Name of the name server in small letters, for example `ns1.contabo.net`.",
						Validators:          domainNameRules(),
					},
					"ip_v4": addresses("IPv4"),
					"ip_v6": addresses("IPv6"),
				}},
			},
			"auth_code": schema.StringAttribute{
				Optional: true, Sensitive: true,
				MarkdownDescription: "Code from the present registrar. Giving it moves the domain to Contabo instead of " +
					"registering it. Used only for the order; changing or removing it later does nothing. " +
					"Stored in the state file; use `auth_code_wo` to avoid that.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("auth_code_wo")),
				},
			},
			"auth_code_wo": schema.StringAttribute{
				Optional: true, Sensitive: true, WriteOnly: true,
				MarkdownDescription: "The same code, sent to Contabo but never written to the plan or the state file. There is no " +
					"version to go with it, because the code is only ever sent once, with the order.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"resource_type": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Kind of product the domain is ordered for: `instance`, `server` or `package`. Needs " +
					"`resource_id`. Used only for the order and not reported by Contabo; changing it later does nothing.",
				Validators: []validator.String{
					stringvalidator.OneOf("instance", "server", "package"),
					stringvalidator.AlsoRequires(path.MatchRoot("resource_id")),
				},
			},
			"resource_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Id of the product the domain is ordered for. Needs `resource_type`. Used only for the order " +
					"and not reported by Contabo; changing it later does nothing.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("resource_type")),
				},
			},
			"cancelled": schema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "`true` cancels the domain and keeps it managed here; `false` takes a cancellation back, which " +
					"makes the domain renew and cost money again. Left out, whatever is set at Contabo stays. " +
					"A domain cannot be ordered with `true`.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"cancel_reason": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Reason given to Contabo when the domain is cancelled, by `cancelled` or by destroying it. One of " +
					"`Technical issues / Outages / Performance`, `Too expensive / price`, `Product not needed anymore`, " +
					"`Bad customer support`, `Switch to a different Contabo product`, `Missing features`, `Other`. " +
					"To be used by a destroy it must have been applied before.",
				Validators: []validator.String{stringvalidator.OneOf(
					"Technical issues / Outages / Performance", "Too expensive / price", "Product not needed anymore",
					"Bad customer support", "Switch to a different Contabo product", "Missing features", domainReasonOther)},
			},
			"cancel_reason_text": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The reason in your own words. Only with `cancel_reason = \"Other\"`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("cancel_reason")),
				},
			},
			"requested_cancel_date": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Date to ask for when the domain is cancelled, for example `2027-06-30T00:00:00Z`. Left out, " +
					"Contabo chooses it. Has no effect on a cancellation already made; `cancel_date` shows the date that holds.",
			},
			"sld":         schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Part of the name before the first dot of the top-level domain, for example `example`."},
			"tld":         schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Top-level domain, for example `com`."},
			"domain_puny": schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "The name as DNS writes it when it has letters outside a to z, for example `xn--mller-kva.de`."},
			"status":      schema.StringAttribute{Computed: true, MarkdownDescription: domainStatusText},
			"status_error_code": schema.StringAttribute{Computed: true,
				MarkdownDescription: "Contabo's code for why the domain failed. Not set when nothing is wrong."},
			"status_error_message": schema.StringAttribute{Computed: true,
				MarkdownDescription: "Why the domain failed. Not set when nothing is wrong."},
			"registration_date": schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "When the domain was registered."},
			"renewal_date":      schema.StringAttribute{Computed: true, MarkdownDescription: "When the domain renews and costs money again."},
			"termination_date":  schema.StringAttribute{Computed: true, MarkdownDescription: "When the domain ends. Not set while it renews."},
			"cancel_date":       schema.StringAttribute{Computed: true, MarkdownDescription: "The date of the cancellation. Not set when the domain is not cancelled."},
			"transfer_out_confirmation": schema.BoolAttribute{Computed: true,
				MarkdownDescription: "Whether a move to another registrar has been confirmed (see `contabo_domain_transfer_out`)."},
			"locked": schema.BoolAttribute{Computed: true,
				MarkdownDescription: "Whether the domain is locked. Name servers, contacts and DNSSEC keys cannot be changed while it is."},
			"tenant_id": schema.StringAttribute{Computed: true, PlanModifiers: fixed,
				MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
			"customer_id": schema.StringAttribute{Computed: true, PlanModifiers: fixed,
				MarkdownDescription: "Customer number of the account."},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create: true, Update: true,
				CreateDescription: "How long to wait for the registration, for example `1h`. 30 minutes if left out. When it runs " +
					"out, the order stands and OpenTofu only warns.",
				UpdateDescription: "How long to wait for a change of name servers or contacts, for example `20m`. 10 minutes if left out.",
			}),
		},
	}
}

const domainStatusText = "State of the domain: `ready`, `processing`, `transferring in`, `transferring out`, " +
	"`manual_task` (someone at Contabo has to act), `transferred` (moved to another registrar), `error`, `cancelled` or `abuse`."

func (r *domainResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var reason, text, date types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cancel_reason"), &reason)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cancel_reason_text"), &text)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("requested_cancel_date"), &date)...)
	if !text.IsNull() && !reason.IsNull() && !reason.IsUnknown() && reason.ValueString() != domainReasonOther {
		resp.Diagnostics.AddAttributeError(path.Root("cancel_reason_text"), "Reason text without the reason Other",
			"Contabo takes a text of your own only with cancel_reason = \"Other\".")
	}
	if !date.IsNull() && !date.IsUnknown() {
		if _, err := time.Parse(time.RFC3339, date.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("requested_cancel_date"), "Not a date",
				"Write the date with time and time zone, for example 2027-06-30T00:00:00Z.")
		}
	}
}

// ModifyPlan stops a domain whose cancellation has run out from being ordered
// anew: it is gone from the account then, and OpenTofu would plan to create it.
func (r *domainResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var cancelled types.Bool
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("cancelled"), &cancelled)...)
	if cancelled.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("cancelled"), "A cancelled domain cannot be ordered",
			"This domain is not in the account, and the configuration says it is cancelled. If its term has ended, take the "+
				"resource out of the configuration. To order the domain, remove `cancelled = true`.")
	}
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainResourceModel
	var secretCode types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("auth_code_wo"), &secretCode)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit, diags := plan.Timeouts.Create(ctx, domainOrderLimit)
	resp.Diagnostics.Append(diags...)
	nameservers, diags := domainNameserversToAPI(ctx, plan.Nameservers)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := plan.Domain.ValueString()

	body := contabo.DomainCreateRequest{
		Domain: name, Handles: plan.Handles.toAPI(), Nameservers: nameservers,
		AuthCode: plan.AuthCode.ValueStringPointer(), ResourceId: plan.ResourceID.ValueStringPointer(),
	}
	if !secretCode.IsNull() {
		body.AuthCode = secretCode.ValueStringPointer()
	}
	if kind := plan.ResourceType; !kind.IsNull() {
		t := contabo.DomainCreateRequestResourceType(kind.ValueString())
		body.ResourceType = &t
	}
	reply, err := r.client.OrderDomainWithResponse(ctx, &contabo.OrderDomainParams{}, body)
	if err != nil && !inconclusiveAnswer(err) {
		apiFailure(&resp.Diagnostics, "order the domain", err)
		return
	}
	latest, order := contabo.DomainResponse{Domain: name}, "The order stands."
	if err != nil {
		order = "It is not certain that the order was accepted."
		// Taken for ordered, because the name is all it takes to look for the
		// domain. If Contabo has never heard of it, the next refresh drops it.
		resp.Diagnostics.AddWarning("It is not certain that "+name+" was ordered", err.Error())
	} else if ordered, err := made(reply, reply.JSON201, func(e *contabo.DomainCreateResponse) []contabo.DomainResponse { return e.Data }); err == nil {
		latest = ordered
	}

	// From here on the domain is paid for. An error would mark the resource as
	// broken, and the next apply would cancel the domain and order it again;
	// so everything but a failed registration is only a warning.
	plan.settleInto(latest)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	seen, err := r.settled(ctx, limit, "the registration of "+name, name)
	if seen != nil {
		latest = *seen
	}
	plan.settleInto(latest)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	switch {
	case latest.Status == contabo.DomainResponseStatusError:
		resp.Diagnostics.AddError("Contabo could not register "+name,
			domainFailure(latest)+" The next apply cancels this order and places a new one.")
	case err != nil:
		resp.Diagnostics.AddWarning("The domain is ordered but not ready",
			err.Error()+". "+order+" The status attribute shows the progress after the next refresh.")
	case latest.Status != contabo.DomainResponseStatusReady:
		resp.Diagnostics.AddWarning("The domain is ordered but not ready",
			fmt.Sprintf("Contabo reports %s as %q, which can take days. "+order+" "+
				"The status attribute shows the progress after the next refresh.", name, latest.Status))
	}
}

// settled reads the domain until Contabo no longer works on it. The last
// answer is returned with an error too; it is nil when there was none.
func (r *domainResource) settled(ctx context.Context, limit time.Duration, what, name string) (*contabo.DomainResponse, error) {
	var last *contabo.DomainResponse
	err := waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
		d, err := fetchDomain(ctx, r.client, name)
		if contabo.IsNotFound(err) {
			// The domain exists, or it could not have been ordered or changed;
			// a new one may not be listed at once.
			return false, nil
		}
		if err != nil {
			return false, err
		}
		last = &d
		return d.Status != contabo.DomainResponseStatusProcessing, nil
	})
	return last, err
}

func domainFailure(d contabo.DomainResponse) string {
	if d.StatusError != nil && d.StatusError.Message != nil {
		return "Contabo's reason: " + strings.TrimSuffix(*d.StatusError.Message, ".") + "."
	}
	return "Contabo gave no reason."
}

// settleInto fills in what Contabo decides after an order or a change. Name
// servers and contacts stay as planned: while Contabo is at work it may still
// report the old ones, and the next refresh shows any real difference.
func (m *domainResourceModel) settleInto(d contabo.DomainResponse) {
	m.domainFacts = domainFactsFromAPI(d)
	if m.Cancelled.IsUnknown() || m.Cancelled.IsNull() {
		m.Cancelled = types.BoolValue(domainCancelled(d))
	}
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := fetchDomain(ctx, r.client, state.Domain.ValueString())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain", err)
		return
	}
	state.domainFacts = domainFactsFromAPI(current)
	state.Cancelled = types.BoolValue(domainCancelled(current))
	busy := current.Status == contabo.DomainResponseStatusProcessing || current.Status == contabo.DomainResponseStatusTransferringIn
	// While an order or change is under way Contabo may report the old name
	// servers or none, which must not be planned as a change to undo.
	if !busy || state.Handles == nil {
		state.Handles = domainHandlesFromAPI(current.Handles)
		state.Nameservers = mergeDomainNameservers(state.Nameservers, current.Nameservers)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainResourceModel
	var planned, had types.Set
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("nameservers"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("nameservers"), &had)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit, diags := plan.Timeouts.Update(ctx, domainChangeLimit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := state.Domain.ValueString()

	// A cancellation is taken back before anything else is changed and made
	// after it, in case Contabo refuses changes to a cancelled domain.
	if !plan.Cancelled.IsUnknown() && !plan.Cancelled.ValueBool() && state.Cancelled.ValueBool() {
		if _, err := r.client.RevokeCancelDomainWithResponse(ctx, name, &contabo.RevokeCancelDomainParams{}); err != nil {
			apiFailure(&resp.Diagnostics, "take back the cancellation of the domain", err)
			return
		}
	}

	var body contabo.DomainPatchRequest
	if !planned.Equal(had) {
		nameservers, diags := domainNameserversToAPI(ctx, plan.Nameservers)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		body.Nameservers = &nameservers
	}
	if state.Handles == nil || *plan.Handles != *state.Handles {
		handles := plan.Handles.toAPI()
		body.Handles = &handles
	}
	if body.Nameservers != nil || body.Handles != nil {
		reply, err := r.client.UpdateDomainWithResponse(ctx, name, &contabo.UpdateDomainParams{}, body)
		if err != nil && !mayHaveActed(err) {
			apiFailure(&resp.Diagnostics, "change the domain", err)
			return
		}
		var seen *contabo.DomainResponse
		if err == nil && astray(reply, reply.JSON200 != nil) {
			err = unexpectedAnswer(reply)
		}
		if err == nil {
			seen, err = r.settled(ctx, limit, "the change of "+name, name)
		}
		if err != nil {
			state.doubtAddresses(plan.Nameservers)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			apiFailure(&resp.Diagnostics, "change the domain", err)
			return
		}
		if seen.Status == contabo.DomainResponseStatusError {
			resp.Diagnostics.AddError("Contabo could not change "+name, domainFailure(*seen))
			return
		}
		// Saved before the steps below, which can fail: no refresh would correct
		// the addresses of the name servers.
		state.Nameservers, state.Handles = plan.Nameservers, plan.Handles
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}

	if plan.Cancelled.ValueBool() && !state.Cancelled.ValueBool() {
		if err := r.cancel(ctx, plan); err != nil {
			apiFailure(&resp.Diagnostics, "cancel the domain", err)
			return
		}
	}

	current, err := fetchDomain(ctx, r.client, name)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain after changing it", err)
		return
	}
	plan.settleInto(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// doubtAddresses is for a change that Contabo may or may not have carried out.
// Contabo does not report the addresses of a name server, so recording the old or
// the new ones would make the next plan miss a difference in one of the two cases.
// An empty set equals neither, because a configuration cannot have one, and so
// the addresses are sent again whatever the configuration says by then.
func (m *domainResourceModel) doubtAddresses(planned []domainNameserverModel) {
	unknown := types.SetValueMust(types.StringType, nil)
	for i := range m.Nameservers {
		had := &m.Nameservers[i]
		for _, wanted := range planned {
			if !wanted.Hostname.Equal(had.Hostname) {
				continue
			}
			if !wanted.IPV4.Equal(had.IPV4) {
				had.IPV4 = unknown
			}
			if !wanted.IPV6.Equal(had.IPV6) {
				had.IPV6 = unknown
			}
		}
	}
}

func (r *domainResource) cancel(ctx context.Context, m domainResourceModel) error {
	body := contabo.CancelDomainRequest{ReasonText: m.CancelReasonText.ValueStringPointer()}
	if !m.CancelReason.IsNull() {
		reason := contabo.CancelDomainRequestReason(m.CancelReason.ValueString())
		body.Reason = &reason
	}
	if !m.RequestedCancelDate.IsNull() {
		date, err := time.Parse(time.RFC3339, m.RequestedCancelDate.ValueString())
		if err != nil {
			return err
		}
		body.CancelDate = &date
	}
	_, err := r.client.CancelDomainWithResponse(ctx, m.Domain.ValueString(), &contabo.CancelDomainParams{}, body)
	return err
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := state.Domain.ValueString()
	current, err := fetchDomain(ctx, r.client, name)
	if contabo.IsNotFound(err) {
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain before cancelling it", err)
		return
	}
	if current.Status == contabo.DomainResponseStatusTransferred {
		return
	}
	if domainCancelled(current) {
		// Said aloud, so that a domain is not left renewing should Contabo
		// ever report a cancel date for one that is not cancelled.
		when := "without a date"
		if !domainDate(current.CancelDate).IsNull() {
			when = "with the date " + domainDate(current.CancelDate).ValueString()
		}
		resp.Diagnostics.AddWarning("The domain was already cancelled",
			fmt.Sprintf("Contabo reports %s as cancelled %s, so no cancellation was sent.", name, when))
		return
	}
	if err := r.cancel(ctx, state); err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "cancel the domain", err)
	}
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !domainName.MatchString(req.ID) {
		resp.Diagnostics.AddError("Not a domain name",
			"A domain is imported by its name in small letters, for example `tofu import contabo_domain.main example.com`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
}

func (h domainHandlesModel) toAPI() contabo.DomainHandles {
	return contabo.DomainHandles{
		Owner: h.Owner.ValueString(), Admin: h.Admin.ValueString(), Tech: h.Tech.ValueString(), Zone: h.Zone.ValueString(),
	}
}

func domainNameserversToAPI(ctx context.Context, nameservers []domainNameserverModel) ([]contabo.Nameserver, diag.Diagnostics) {
	var diags diag.Diagnostics
	texts := func(set types.Set) *[]string {
		if set.IsNull() {
			return nil
		}
		var out []string
		diags.Append(set.ElementsAs(ctx, &out, false)...)
		return &out
	}
	sent := make([]contabo.Nameserver, 0, len(nameservers))
	for _, ns := range nameservers {
		// The description types a host name as a list although its example is
		// a single name. One entry per server keeps its addresses with it.
		sent = append(sent, contabo.Nameserver{
			Hostname: []string{ns.Hostname.ValueString()}, IpV4: texts(ns.IPV4), IpV6: texts(ns.IPV6),
		})
	}
	return sent, diags
}

// mergeDomainNameservers takes the names from Contabo and the addresses from
// the state, because Contabo reports names only.
func mergeDomainNameservers(known []domainNameserverModel, reported []string) []domainNameserverModel {
	merged := make([]domainNameserverModel, 0, len(reported))
	seen := map[string]bool{}
	for _, host := range reported {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if seen[host] {
			continue // a set must not hold the same element twice
		}
		seen[host] = true
		ns := domainNameserverModel{
			Hostname: types.StringValue(host),
			IPV4:     types.SetNull(types.StringType), IPV6: types.SetNull(types.StringType),
		}
		for _, k := range known {
			if k.Hostname.ValueString() == host {
				ns = k
			}
		}
		merged = append(merged, ns)
	}
	return merged
}
