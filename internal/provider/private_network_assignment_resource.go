package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type privateNetworkAssignmentResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*privateNetworkAssignmentResource)(nil)
	_ resource.ResourceWithImportState = (*privateNetworkAssignmentResource)(nil)
)

func newPrivateNetworkAssignmentResource() resource.Resource {
	return &privateNetworkAssignmentResource{}
}

type privateNetworkAssignmentModel struct {
	PrivateNetworkID types.Int64    `tfsdk:"private_network_id"`
	InstanceID       types.Int64    `tfsdk:"instance_id"`
	Status           types.String   `tfsdk:"status"`
	PrivateIPs       types.List     `tfsdk:"private_ips"`
	Timeouts         timeouts.Value `tfsdk:"timeouts"`
}

func (r *privateNetworkAssignmentResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_private_network_assignment"
}

const privateNetworkServerStatus = "State of the server in the network: `ok`, `restart` (needs a restart), `reinstall` " +
	"(needs a reinstallation), `installing` or `reinstallation failed`."

func (r *privateNetworkAssignmentResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Adds one server to one `contabo_private_network`. Other servers of the network are left alone.\n\n" +
			"**The server has to be reinstalled, which erases it**, the first time it joins a private network; for every further " +
			"network a restart is enough. Until then the address in the network does not work. This resource neither " +
			"reinstalls nor restarts the server; it warns when `status` asks for it. Contabo's description does not say " +
			"whether Contabo starts the reinstallation by itself, so treat adding a server that holds data as if it did.\n\n" +
			"Each server in one or more private networks needs Contabo's paid private networking add-on. This " +
			"resource does not order it. Storage VPS cannot join a private network.",
		Attributes: map[string]schema.Attribute{
			"private_network_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the private network. Changing it makes a new assignment.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"instance_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the server. Changing it makes a new assignment.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: privateNetworkServerStatus,
			},
			"private_ips": schema.ListAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Private IPv4 addresses Contabo reports for the server in this network.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create:            true,
				Delete:            true,
				CreateDescription: "How long to wait while Contabo is installing the server, for example `1h`. Default `30m`.",
				DeleteDescription: "How long to wait until the server is out of the network, for example `20m`. Default `10m`.",
			}),
		},
	}
}

func (m *privateNetworkAssignmentModel) fill(server contabo.Instances) {
	addresses := make([]string, 0, len(server.PrivateIpConfig.V4))
	for _, address := range server.PrivateIpConfig.V4 {
		addresses = append(addresses, address.Ip)
	}
	m.Status = types.StringValue(string(server.Status))
	m.PrivateIPs = textList(addresses)
}

// findPrivateNetworkServer returns nil when the server is not in the network,
// which includes a network that no longer exists.
func findPrivateNetworkServer(ctx context.Context, client *contabo.ClientWithResponses, networkID, instanceID int64) (*contabo.Instances, error) {
	network, err := fetchPrivateNetwork(ctx, client, networkID)
	if contabo.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(network.Instances, func(i contabo.Instances) bool { return i.InstanceId == instanceID })
	if at < 0 {
		return nil, nil
	}
	return &network.Instances[at], nil
}

func (r *privateNetworkAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan privateNetworkAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	limit, diags := plan.Timeouts.Create(ctx, 30*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	networkID, instanceID := plan.PrivateNetworkID.ValueInt64(), plan.InstanceID.ValueInt64()

	_, err := r.client.AssignInstancePrivateNetworkWithResponse(ctx, networkID, instanceID, &contabo.AssignInstancePrivateNetworkParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "add the server to the private network", err)
		return
	}
	plan.Status, plan.PrivateIPs = types.StringNull(), types.ListNull(types.StringType)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	what := "adding server " + strconv.FormatInt(instanceID, 10) + " to the private network"
	err = waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
		server, err := findPrivateNetworkServer(ctx, r.client, networkID, instanceID)
		if err != nil || server == nil {
			return false, err
		}
		plan.fill(*server)
		switch server.Status {
		case contabo.InstancesStatusInstalling:
			return false, nil
		case contabo.InstancesStatusReinstallationFailed:
			if server.ErrorMessage != nil && *server.ErrorMessage != "" {
				return false, fmt.Errorf("the reinstallation failed: %s", *server.ErrorMessage)
			}
			return false, errors.New("the reinstallation failed; Contabo gives no reason")
		case contabo.InstancesStatusRestart, contabo.InstancesStatusReinstall:
			// Only the owner can decide when this happens, so waiting for "ok"
			// would never end.
			resp.Diagnostics.AddWarning("The server is not yet usable in the private network",
				fmt.Sprintf("Server %d is in private network %d, but Contabo reports that it needs a %s first. A reinstallation erases the server.",
					instanceID, networkID, server.Status))
		}
		return true, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "add the server to the private network", err)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *privateNetworkAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state privateNetworkAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	server, err := findPrivateNetworkServer(ctx, r.client, state.PrivateNetworkID.ValueInt64(), state.InstanceID.ValueInt64())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the servers of the private network", err)
		return
	}
	if server == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fill(*server)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update runs only when the timeouts change, which Contabo knows nothing of.
func (r *privateNetworkAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state privateNetworkAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Timeouts = plan.Timeouts
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *privateNetworkAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state privateNetworkAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	limit, diags := state.Timeouts.Delete(ctx, 10*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	networkID, instanceID := state.PrivateNetworkID.ValueInt64(), state.InstanceID.ValueInt64()

	_, err := r.client.UnassignInstancePrivateNetworkWithResponse(ctx, networkID, instanceID, &contabo.UnassignInstancePrivateNetworkParams{})
	if contabo.IsNotFound(err) {
		return
	}
	if err == nil {
		what := "taking server " + strconv.FormatInt(instanceID, 10) + " out of the private network"
		err = waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
			server, err := findPrivateNetworkServer(ctx, r.client, networkID, instanceID)
			return err == nil && server == nil, err
		})
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "take the server out of the private network", err)
	}
}

func (r *privateNetworkAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	outer, instanceID, ok := outerAndServer(req.ID)
	networkID, err := strconv.ParseInt(outer, 10, 64)
	if !ok || err != nil {
		resp.Diagnostics.AddError("Not a private network assignment",
			"An assignment is imported as `<private network id>/<instance id>`, for example "+
				"`tofu import contabo_private_network_assignment.db 54321/12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("private_network_id"), networkID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("instance_id"), instanceID)...)
}
