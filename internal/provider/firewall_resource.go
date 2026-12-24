package provider

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type firewallResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*firewallResource)(nil)
	_ resource.ResourceWithImportState = (*firewallResource)(nil)
)

func newFirewallResource() resource.Resource { return &firewallResource{} }

type firewallResourceModel struct {
	firewallFields
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *firewallResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_firewall"
}

func (r *firewallResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	noTexts := listdefault.StaticValue(textList(nil))
	resp.Schema = schema.Schema{
		MarkdownDescription: "A firewall: a set of rules that Contabo applies in front of the servers it is put on " +
			"with `contabo_firewall_assignment`.\n\n" +
			"A server with no firewall is open on every port. Once a firewall is on it, everything inbound that no " +
			"rule accepts is dropped, so make sure a rule lets you reach the server before you assign the firewall. " +
			"There are no rules for outbound traffic; it is always allowed.\n\n" +
			"A change of the rules or of `status` takes effect on all servers the firewall is on, also on those " +
			"that were put there outside OpenTofu, and is waited for. The firewall never adds or removes servers itself. Contabo " +
			"refuses to delete a firewall while any server is on it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Id Contabo gave the firewall.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name, up to 255 characters.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the firewall is for, up to 255 characters.",
				Validators:          []validator.String{stringvalidator.LengthAtMost(255)},
			},
			"status": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("active"),
				MarkdownDescription: "`active` (the default) or `inactive`. An inactive firewall filters nothing: a " +
					"server that has no other firewall is then open on every port.",
				Validators: []validator.String{stringvalidator.OneOf("active", "inactive")},
			},
			"rules": schema.SingleNestedAttribute{
				Required:            true,
				MarkdownDescription: "What the firewall lets in.",
				Attributes: map[string]schema.Attribute{
					"inbound": schema.ListNestedAttribute{
						Required: true,
						MarkdownDescription: "The rules for traffic to the servers, sent to Contabo in this order. " +
							"An empty list lets nothing in.",
						NestedObject: schema.NestedAttributeObject{
							Validators: []validator.Object{noPortsForICMP{}},
							Attributes: map[string]schema.Attribute{
								"protocol": schema.StringAttribute{
									Required: true,
									MarkdownDescription: "`tcp`, `udp` or `icmp`. An empty text (`\"\"`) means any protocol; " +
										"it has to be written out so that a forgotten line does not open a server.",
									Validators: []validator.String{stringvalidator.OneOf("tcp", "udp", "icmp", "")},
								},
								"dest_ports": schema.ListAttribute{
									ElementType: types.StringType,
									Optional:    true,
									Computed:    true,
									Default:     noTexts,
									MarkdownDescription: "Ports on the server, each a number or a range as text, for example " +
										"`[\"80\", \"8000-8100\"]`, at most 15. Not allowed for `icmp`. Contabo does not say what a " +
										"`tcp` or `udp` rule without ports means; expect it to open all of them.",
									Validators: []validator.List{
										listvalidator.SizeAtMost(15),
										listvalidator.ValueStringsAre(portRange{}),
									},
								},
								"src_cidr": schema.SingleNestedAttribute{
									Optional: true,
									Computed: true,
									Default: objectdefault.StaticValue(types.ObjectValueMust(
										map[string]attr.Type{"ipv4": types.ListType{ElemType: types.StringType}, "ipv6": types.ListType{ElemType: types.StringType}},
										map[string]attr.Value{"ipv4": textList(nil), "ipv6": textList(nil)},
									)),
									MarkdownDescription: "Where the traffic may come from. Contabo does not say what a rule without any " +
										"source means, but writes its own presets that way; expect it to let everyone in. To let " +
										"everyone in on purpose, write `AnyIPv4` and `AnyIPv6`.",
									Attributes: map[string]schema.Attribute{
										"ipv4": schema.ListAttribute{
											ElementType: types.StringType,
											Optional:    true,
											Computed:    true,
											Default:     noTexts,
											MarkdownDescription: "IPv4 ranges, for example `203.0.113.7/32` for one address, or `AnyIPv4` " +
												"for all of them.",
											Validators: []validator.List{listvalidator.ValueStringsAre(sourceRange{version: 4})},
										},
										"ipv6": schema.ListAttribute{
											ElementType: types.StringType,
											Optional:    true,
											Computed:    true,
											Default:     noTexts,
											MarkdownDescription: "IPv6 ranges, for example `2001:db8::/32`, or `AnyIPv6` for all " +
												"addresses.",
											Validators: []validator.List{listvalidator.ValueStringsAre(sourceRange{version: 6})},
										},
									},
								},
								"action": schema.StringAttribute{
									Optional: true,
									Computed: true,
									Default:  stringdefault.StaticString("accept"),
									MarkdownDescription: "What happens to traffic the rule fits. Contabo supports only `accept`, which is " +
										"the default. Traffic that no rule accepts is dropped: Contabo ends every firewall with a rule " +
										"of its own for that, which is not listed here.",
									Validators: []validator.String{stringvalidator.OneOf("accept")},
								},
								"status": schema.StringAttribute{
									Optional: true,
									Computed: true,
									Default:  stringdefault.StaticString("active"),
									MarkdownDescription: "`active` (the default) or `inactive`. An inactive rule is kept in the firewall " +
										"but taken off all its servers.",
									Validators: []validator.String{stringvalidator.OneOf("active", "inactive")},
								},
								"display_name": schema.StringAttribute{
									Optional:            true,
									Computed:            true,
									Default:             stringdefault.StaticString(""),
									MarkdownDescription: "Label of the rule in Contabo's customer panel.",
								},
							},
						},
					},
				},
			},
			"created_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the firewall was made.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the firewall was last changed.",
			},
			"tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"customer_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Customer number of the account.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Update:            true,
				UpdateDescription: "How long to wait until a change is in effect on every server the firewall is on, for example `20m`. Default `10m`.",
			}),
		},
	}
}

func (r *firewallResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan firewallResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := contabo.CreateFirewallRequest{
		Name:   plan.Name.ValueString(),
		Status: contabo.CreateFirewallRequestStatus(plan.Status.ValueString()),
		Rules:  plan.Rules.request(),
	}
	if description := plan.Description.ValueString(); description != "" {
		body.Description = &description
	}
	reply, err := r.client.CreateFirewallWithResponse(ctx, &contabo.CreateFirewallParams{}, body)
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the firewall", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.CreateFirewallResponse) []contabo.FirewallResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the firewall", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.FirewallId)...)

	current, err := fetchFirewall(ctx, r.client, created.FirewallId)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the firewall after creating it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan.storedAs(current, resp.Diagnostics.AddWarning))...)
}

// storedAs is the state after a create or a change. It keeps the rules as they
// were planned, because OpenTofu aborts with a message about a faulty provider
// when anything else comes back. If Contabo stored something with another
// meaning, that is said here and the next plan shows the difference.
func (m firewallResourceModel) storedAs(current contabo.FirewallResponse, warn func(summary, detail string)) *firewallResourceModel {
	state := firewallResourceModel{firewallFields: firewallFromAPI(current), Timeouts: m.Timeouts}
	if !m.Rules.sameAs(state.Rules) {
		warn("Contabo stored other firewall rules than it was sent",
			fmt.Sprintf("Look at the rules of firewall %s in the customer panel, or run `tofu plan` to see the difference. "+
				"Until it is resolved, do not rely on this firewall.", current.FirewallId))
	}
	state.Rules = m.Rules
	return &state
}

func (r *firewallResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state firewallResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	firewall, err := fetchFirewall(ctx, r.client, state.ID.ValueString())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the firewall", err)
		return
	}
	current := firewallResourceModel{firewallFields: firewallFromAPI(firewall), Timeouts: state.Timeouts}
	current.Rules.inTheWordsOf(state.Rules)
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *firewallResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state firewallResourceModel
	var newRules, oldRules types.Object
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("rules"), &newRules)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rules"), &oldRules)...)
	limit, diags := plan.Timeouts.Update(ctx, 10*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	// PUT takes the rules and nothing else, PATCH everything but the rules. The
	// rules go first: a firewall switched on in the same change must not run
	// with its old rules in between.
	rulesChanged := !newRules.Equal(oldRules)
	if rulesChanged {
		body := contabo.PutFirewallRequest{Rules: plan.Rules.request()}
		if _, err := r.client.PutFirewallWithResponse(ctx, id, &contabo.PutFirewallParams{}, body); err != nil {
			apiFailure(&resp.Diagnostics, "change the rules of the firewall", err)
			return
		}
	}
	statusChanged := !plan.Status.Equal(state.Status)
	if statusChanged || !plan.Name.Equal(state.Name) || !plan.Description.Equal(state.Description) {
		status := contabo.PatchFirewallRequestStatus(plan.Status.ValueString())
		body := contabo.PatchFirewallRequest{
			Name:        plan.Name.ValueStringPointer(),
			Description: plan.Description.ValueStringPointer(),
			Status:      &status,
		}
		if _, err := r.client.PatchFirewallWithResponse(ctx, id, &contabo.PatchFirewallParams{}, body); err != nil {
			apiFailure(&resp.Diagnostics, "change the firewall", err)
			return
		}
	}

	current, err := fetchFirewall(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the firewall after changing it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan.storedAs(current, resp.Diagnostics.AddWarning))...)
	if !rulesChanged && !statusChanged {
		return
	}

	err = waitFor(ctx, limit, "the change of firewall "+id+" on its servers", func(ctx context.Context) (bool, error) {
		for _, server := range current.InstanceStatus {
			switch server.Status {
			case contabo.InstanceStatusRepresentationStatusProcessing, contabo.InstanceStatusRepresentationStatusDeleting:
				var err error
				current, err = fetchFirewall(ctx, r.client, id)
				return false, err
			}
		}
		return true, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "see the changed firewall take effect", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("updated_date"), current.UpdatedDate.Format(time.RFC3339))...)
	for _, server := range current.InstanceStatus {
		if err := firewallServerError(server); err != nil {
			resp.Diagnostics.AddError("The changed firewall is not in effect on a server",
				fmt.Sprintf("Contabo has stored the change of firewall %s, but %s.", id, err))
		}
	}
}

func firewallServerError(server contabo.InstanceStatusRepresentation) error {
	doing := "putting the rules on"
	switch server.Status {
	case contabo.InstanceStatusRepresentationStatusErrorProcessing:
	case contabo.InstanceStatusRepresentationStatusErrorDeleting:
		doing = "taking the rules off"
	default:
		return nil
	}
	detail := "Contabo gives no reason"
	if server.ErrorMessage != nil && *server.ErrorMessage != "" {
		detail = *server.ErrorMessage
	}
	return fmt.Errorf("%s server %d failed: %s", doing, server.InstanceId, detail)
}

func (r *firewallResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state firewallResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteFirewallWithResponse(ctx, state.ID.ValueString(), &contabo.DeleteFirewallParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the firewall (Contabo refuses while a server is on it)", err)
	}
}

func (r *firewallResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" || strings.Contains(req.ID, "/") {
		resp.Diagnostics.AddError("Not a firewall id",
			"A firewall is imported by its id, for example `tofu import contabo_firewall.web b943b25a-c8b5-4570-9135-4bbaa7615b81`.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

type noPortsForICMP struct{}

func (noPortsForICMP) Description(context.Context) string {
	return "dest_ports cannot be given for the protocol icmp"
}
func (v noPortsForICMP) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v noPortsForICMP) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	protocol, _ := req.ConfigValue.Attributes()["protocol"].(types.String)
	ports, _ := req.ConfigValue.Attributes()["dest_ports"].(types.List)
	if protocol.ValueString() == "icmp" && len(ports.Elements()) > 0 {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("dest_ports"), "ICMP has no ports", v.Description(ctx)+".")
	}
}

type portRange struct{}

var portRangeForm = regexp.MustCompile(`^([0-9]{1,5})(?:-([0-9]{1,5}))?$`)

func (portRange) Description(context.Context) string {
	return "must be a port from 1 to 65535 or a range such as 8000-8100"
}
func (v portRange) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v portRange) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	parts := portRangeForm.FindStringSubmatch(req.ConfigValue.ValueString())
	if parts != nil {
		from, _ := strconv.Atoi(parts[1])
		to := from
		if parts[2] != "" {
			to, _ = strconv.Atoi(parts[2])
		}
		if from >= 1 && from <= to && to <= 65535 {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Not a port", fmt.Sprintf("%q %s.", req.ConfigValue.ValueString(), v.Description(ctx)))
}

type sourceRange struct{ version int }

func (v sourceRange) Description(context.Context) string {
	if v.version == 4 {
		return "must be an IPv4 range such as 203.0.113.7/32, or AnyIPv4"
	}
	return "must be an IPv6 range such as 2001:db8::/32, or AnyIPv6"
}
func (v sourceRange) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v sourceRange) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	given, everyone := req.ConfigValue.ValueString(), anyIPv4
	if v.version == 6 {
		everyone = anyIPv6
	}
	prefix, err := netip.ParsePrefix(given)
	if given == everyone || err == nil && prefix.Addr().Is4() == (v.version == 4) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Not an address range", fmt.Sprintf("%q %s.", given, v.Description(ctx)))
}
