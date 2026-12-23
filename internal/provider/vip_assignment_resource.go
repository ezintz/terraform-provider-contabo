package provider

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type vipAssignmentResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*vipAssignmentResource)(nil)
	_ resource.ResourceWithImportState = (*vipAssignmentResource)(nil)
)

func newVipAssignmentResource() resource.Resource { return &vipAssignmentResource{} }

type vipAssignmentModel struct {
	IP           types.String   `tfsdk:"ip"`
	ResourceType types.String   `tfsdk:"resource_type"`
	ResourceID   types.Int64    `tfsdk:"resource_id"`
	Timeouts     timeouts.Value `tfsdk:"timeouts"`
}

func (r *vipAssignmentResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_vip_assignment"
}

func (r *vipAssignmentResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Puts a VIP address of the account on a server. Destroying it takes the address off the server; " +
			"the address itself stays booked, because Contabo's API can neither order nor cancel one.\n\n" +
			"An address that is already on a server is not taken away from it: creating the assignment fails, and " +
			"either the existing one is imported or the address is taken off first. Moving an address to another " +
			"server by changing this resource takes it off the old one first, so it answers nowhere for a moment.",
		Attributes: map[string]schema.Attribute{
			"ip": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The VIP address, for example `203.0.113.10`. Changing it makes a new assignment.",
				Validators:          []validator.String{ipv4Address{}},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"resource_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("instances"),
				MarkdownDescription: "Kind of server: `instances` (VPS and VDS, the default) or `bare-metal`. Changing it makes a " +
					"new assignment.",
				Validators:    []validator.String{stringvalidator.OneOf("instances", "bare-metal")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"resource_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the server. Changing it makes a new assignment.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create:            true,
				Delete:            true,
				CreateDescription: "How long to wait until Contabo reports the address on the server, for example `10m`. Default `5m`.",
				DeleteDescription: "How long to wait until Contabo reports the address off the server, for example `10m`. Default `5m`.",
			}),
		},
	}
}

// isWhere reports whether vip is on the server the assignment names. The type
// is compared only when Contabo gives one, because its description does not
// promise it.
func (m vipAssignmentModel) isWhere(vip vipModel) bool {
	return vip.ResourceID.ValueString() == strconv.FormatInt(m.ResourceID.ValueInt64(), 10) &&
		(vip.ResourceType.IsNull() || vip.ResourceType.Equal(m.ResourceType))
}

func (r *vipAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan vipAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	limit, diags := plan.Timeouts.Create(ctx, 5*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ip := plan.IP.ValueString()

	// Contabo's description does not say whether assigning an address that is
	// in use is refused or silently takes it away from the other server.
	vip, err := readVip(ctx, r.client, ip)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the VIP address before putting it on the server", err)
		return
	}
	if !vip.ResourceID.IsNull() {
		resp.Diagnostics.AddError("The VIP address is already in use",
			fmt.Sprintf("%s is on server %s. Take it off there first, or, if that is where it belongs, import the assignment as "+
				"`<ip>/<resource type>/<resource id>`.", ip, vip.ResourceID.ValueString()))
		return
	}

	_, err = r.client.AssignIpWithResponse(ctx, ip, contabo.AssignIpParamsResourceType(plan.ResourceType.ValueString()),
		plan.ResourceID.ValueInt64(), &contabo.AssignIpParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "put the VIP address on the server", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	err = waitFor(ctx, limit, "putting "+ip+" on the server", func(ctx context.Context) (bool, error) {
		vip, err := readVip(ctx, r.client, ip)
		return err == nil && plan.isWhere(vip), err
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "put the VIP address on the server", err)
	}
}

func (r *vipAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vipAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vip, err := readVip(ctx, r.client, state.IP.ValueString())
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "read the VIP address", err)
		return
	}
	if err != nil || !state.isWhere(vip) {
		resp.State.RemoveResource(ctx)
	}
}

// Update runs only when the timeouts change, which Contabo knows nothing of.
func (r *vipAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan vipAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *vipAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state vipAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	limit, diags := state.Timeouts.Delete(ctx, 5*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ip := state.IP.ValueString()

	_, err := r.client.UnassignIpWithResponse(ctx, ip, contabo.UnassignIpParamsResourceType(state.ResourceType.ValueString()),
		state.ResourceID.ValueInt64(), &contabo.UnassignIpParams{})
	if contabo.IsNotFound(err) {
		return
	}
	if err == nil {
		err = waitFor(ctx, limit, "taking "+ip+" off the server", func(ctx context.Context) (bool, error) {
			vip, err := readVip(ctx, r.client, ip)
			if contabo.IsNotFound(err) {
				return true, nil
			}
			return err == nil && !state.isWhere(vip), err
		})
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "take the VIP address off the server", err)
	}
}

func (r *vipAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) == 3 {
		_, ipErr := netip.ParseAddr(parts[0])
		id, idErr := strconv.ParseInt(parts[2], 10, 64)
		if ipErr == nil && idErr == nil && (parts[1] == "instances" || parts[1] == "bare-metal") {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("ip"), parts[0])...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_type"), parts[1])...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), id)...)
			return
		}
	}
	resp.Diagnostics.AddError("Not a VIP assignment",
		"An assignment is imported as `<ip>/<resource type>/<resource id>`, for example "+
			"`tofu import contabo_vip_assignment.web 203.0.113.10/instances/12345`.")
}

type ipv4Address struct{}

func (ipv4Address) Description(context.Context) string {
	return "must be an IPv4 address such as 203.0.113.10"
}
func (v ipv4Address) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v ipv4Address) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	address, err := netip.ParseAddr(req.ConfigValue.ValueString())
	if err != nil || !address.Is4() {
		resp.Diagnostics.AddAttributeError(req.Path, "Not an IPv4 address", fmt.Sprintf("%q %s.", req.ConfigValue.ValueString(), v.Description(ctx)))
	}
}
