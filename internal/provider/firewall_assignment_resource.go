package provider

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type firewallAssignmentResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*firewallAssignmentResource)(nil)
	_ resource.ResourceWithImportState = (*firewallAssignmentResource)(nil)
)

func newFirewallAssignmentResource() resource.Resource { return &firewallAssignmentResource{} }

type firewallAssignmentModel struct {
	FirewallID types.String   `tfsdk:"firewall_id"`
	InstanceID types.Int64    `tfsdk:"instance_id"`
	Status     types.String   `tfsdk:"status"`
	Timeouts   timeouts.Value `tfsdk:"timeouts"`
}

func (r *firewallAssignmentResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_firewall_assignment"
}

func (r *firewallAssignmentResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Puts one server behind one `contabo_firewall`. Other servers of the firewall are left " +
			"alone, whoever put them there.\n\n" +
			"From then on everything inbound that no rule accepts is dropped, including your own access. Destroying " +
			"the assignment takes the server out again; a server that is then on no firewall is open on every port. " +
			"That is also the case for a moment when a server moves to another firewall by changing this resource. " +
			"`create_before_destroy` in its `lifecycle` block avoids the gap, provided Contabo accepts a server on two " +
			"firewalls at once, which its description suggests but does not say.\n\n" +
			"Contabo sells firewalling as an add-on to a server.",
		Attributes: map[string]schema.Attribute{
			"firewall_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Id of the firewall. Changing it makes a new assignment.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"instance_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the server. Changing it makes a new assignment.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: firewallServerStatus,
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create:            true,
				Delete:            true,
				CreateDescription: "How long to wait until the rules are on the server, for example `20m`. Default `10m`.",
				DeleteDescription: "How long to wait until the rules are off the server, for example `20m`. Default `10m`.",
			}),
		},
	}
}

const firewallServerStatus = "How far Contabo is with the rules on this server: `ok`, `processing` (putting them on), " +
	"`deleting` (taking them off), `error_processing` or `error_deleting`."

// findFirewallServer returns nil when the server is not on the firewall, which
// includes a firewall that no longer exists.
func findFirewallServer(ctx context.Context, client *contabo.ClientWithResponses, firewallID string, instanceID int64) (*contabo.InstanceStatusRepresentation, error) {
	firewall, err := fetchFirewall(ctx, client, firewallID)
	if contabo.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(firewall.InstanceStatus, func(s contabo.InstanceStatusRepresentation) bool { return s.InstanceId == instanceID })
	if at >= 0 {
		return &firewall.InstanceStatus[at], nil
	}
	// Contabo lists the servers of a firewall twice, once with their status and
	// once with their details. One that is only in the second list still counts
	// as assigned, with a status nobody knows.
	if slices.ContainsFunc(firewall.Instances, func(i contabo.InstanceDetails) bool { return i.InstanceId == instanceID }) {
		return &contabo.InstanceStatusRepresentation{InstanceId: instanceID}, nil
	}
	return nil, nil
}

func (r *firewallAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan firewallAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	limit, diags := plan.Timeouts.Create(ctx, 10*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	firewallID, instanceID := plan.FirewallID.ValueString(), plan.InstanceID.ValueInt64()

	_, err := r.client.AssignInstanceFirewallWithResponse(ctx, firewallID, instanceID, &contabo.AssignInstanceFirewallParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "put the server on the firewall", err)
		return
	}
	plan.Status = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	what := "putting server " + strconv.FormatInt(instanceID, 10) + " on the firewall"
	err = waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
		server, err := findFirewallServer(ctx, r.client, firewallID, instanceID)
		if err != nil || server == nil {
			return false, err
		}
		plan.Status = types.StringValue(string(server.Status))
		return server.Status == contabo.InstanceStatusRepresentationStatusOk, firewallServerError(*server)
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "put the server on the firewall", err)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *firewallAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state firewallAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	server, err := findFirewallServer(ctx, r.client, state.FirewallID.ValueString(), state.InstanceID.ValueInt64())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the servers of the firewall", err)
		return
	}
	if server == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Status = types.StringValue(string(server.Status))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update runs only when the timeouts change, which Contabo knows nothing of.
func (r *firewallAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state firewallAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Timeouts = plan.Timeouts
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *firewallAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state firewallAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	limit, diags := state.Timeouts.Delete(ctx, 10*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	firewallID, instanceID := state.FirewallID.ValueString(), state.InstanceID.ValueInt64()

	_, err := r.client.UnassignInstanceFirewallWithResponse(ctx, firewallID, instanceID, &contabo.UnassignInstanceFirewallParams{})
	if contabo.IsNotFound(err) {
		return
	}
	if err == nil {
		// Contabo refuses to delete a firewall that still has servers, so the
		// firewall's own destruction has to find this one gone.
		what := "taking server " + strconv.FormatInt(instanceID, 10) + " off the firewall"
		err = waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
			server, err := findFirewallServer(ctx, r.client, firewallID, instanceID)
			if err != nil || server == nil {
				return err == nil, err
			}
			if server.Status == contabo.InstanceStatusRepresentationStatusErrorDeleting {
				return false, firewallServerError(*server)
			}
			return false, nil
		})
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "take the server off the firewall", err)
	}
}

func (r *firewallAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	firewallID, instanceID, ok := outerAndServer(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Not a firewall assignment",
			"An assignment is imported as `<firewall id>/<instance id>`, for example "+
				"`tofu import contabo_firewall_assignment.web b943b25a-c8b5-4570-9135-4bbaa7615b81/12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("firewall_id"), firewallID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("instance_id"), instanceID)...)
}
