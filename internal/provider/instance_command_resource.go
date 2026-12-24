package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// instanceCommand is what the commands to a server share: they run when the
// resource is created, there is nothing to read back, and destroying the
// resource does nothing.
type instanceCommand struct{ resourceClient }

func (r *instanceCommand) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {}

// Update is never called, because a change of any attribute replaces the
// resource.
func (r *instanceCommand) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {}

func (r *instanceCommand) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {}

// commandAttributes adds what every command has to the attributes of one.
func commandAttributes(own map[string]schema.Attribute) map[string]schema.Attribute {
	own["instance_id"] = schema.Int64Attribute{
		Required: true, MarkdownDescription: "Id of the server. Changing it runs the command on the new server.",
		PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
	}
	own["triggers"] = schema.MapAttribute{
		Optional: true, ElementType: types.StringType,
		MarkdownDescription: "Any texts. When one of them changes, the command runs again.",
		PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
	}
	return own
}

const docCommand = "\n\nThe command runs when this resource is created, and again whenever `triggers` or another attribute changes. " +
	"Destroying the resource does nothing to the server."

type instanceRestartResource struct{ instanceCommand }

var _ resource.ResourceWithConfigure = (*instanceRestartResource)(nil)

func newInstanceRestartResource() resource.Resource { return &instanceRestartResource{} }

type instanceRestartModel struct {
	InstanceID types.Int64 `tfsdk:"instance_id"`
	Triggers   types.Map   `tfsdk:"triggers"`
}

func (r *instanceRestartResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_instance_restart"
}

func (r *instanceRestartResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Restarts a server. OpenTofu does not wait until it is up again: Contabo does not say when that is." + docCommand,
		Attributes:          commandAttributes(map[string]schema.Attribute{}),
	}
}

func (r *instanceRestartResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan instanceRestartModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.RestartWithResponse(ctx, plan.InstanceID.ValueInt64(), &contabo.RestartParams{}); err != nil {
		apiFailure(&resp.Diagnostics, "restart the server", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// instanceLoginModel serves the two commands that take a login: booting the
// rescue system and resetting the password.
type instanceLoginModel struct {
	InstanceID   types.Int64  `tfsdk:"instance_id"`
	RootPassword types.Int64  `tfsdk:"root_password"`
	SSHKeys      types.Set    `tfsdk:"ssh_keys"`
	UserData     types.String `tfsdk:"user_data"`
	Triggers     types.Map    `tfsdk:"triggers"`
}

func loginAttributes(password, keys string, sshKeys ...validator.Set) map[string]schema.Attribute {
	return commandAttributes(map[string]schema.Attribute{
		"root_password": schema.Int64Attribute{Optional: true, MarkdownDescription: password,
			PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},
		"ssh_keys": schema.SetAttribute{Optional: true, ElementType: types.Int64Type, MarkdownDescription: keys, Validators: sshKeys,
			PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()}},
		"user_data": schema.StringAttribute{Optional: true, Sensitive: true,
			MarkdownDescription: "[Cloud-init](https://cloud-init.io/) configuration used at the start. Stored in the state file.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()}},
	})
}

func setOfIDs(ctx context.Context, ids types.Set, diags *diag.Diagnostics) *[]int64 {
	if ids.IsNull() || ids.IsUnknown() {
		return nil
	}
	numbers := []int64{}
	diags.Append(ids.ElementsAs(ctx, &numbers, false)...)
	return &numbers
}

type instanceRescueResource struct{ instanceCommand }

var _ resource.ResourceWithConfigure = (*instanceRescueResource)(nil)

func newInstanceRescueResource() resource.Resource { return &instanceRescueResource{} }

func (r *instanceRescueResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_instance_rescue"
}

func (r *instanceRescueResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reboots a server into Contabo's rescue system: a Linux that starts in place of the installed operating " +
			"system, with the server's disk mounted, to repair what no longer starts. The server's own services are down meanwhile. " +
			"The next restart, for example with `contabo_instance_restart`, boots the installed system again." + docCommand,
		Attributes: loginAttributes(
			"Id of the secret (`contabo_secret`) with the password for `root` in the rescue system.",
			"Ids of the secrets (`contabo_secret`) with the public SSH keys that may log in as `root` in the rescue system."),
	}
}

func (r *instanceRescueResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan instanceLoginModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	body := contabo.InstancesActionsRescueRequest{
		RootPassword: plan.RootPassword.ValueInt64Pointer(), SshKeys: setOfIDs(ctx, plan.SSHKeys, &resp.Diagnostics),
		UserData: plan.UserData.ValueStringPointer(),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.RescueWithResponse(ctx, plan.InstanceID.ValueInt64(), &contabo.RescueParams{}, body); err != nil {
		apiFailure(&resp.Diagnostics, "boot the rescue system", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

type instancePasswordResetResource struct{ instanceCommand }

var _ resource.ResourceWithConfigure = (*instancePasswordResetResource)(nil)

func newInstancePasswordResetResource() resource.Resource { return &instancePasswordResetResource{} }

func (r *instancePasswordResetResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_instance_password_reset"
}

func (r *instancePasswordResetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sets a new password, new SSH keys or both for the administrator of an installed server, without installing " +
			"it again. `root_password` and `ssh_keys` of `contabo_instance` stay as they are, because changing them there would erase the disk." + docCommand,
		Attributes: loginAttributes(
			"Id of the secret (`contabo_secret`) with the new password of the server's default user.",
			"Ids of the secrets (`contabo_secret`) with the public SSH keys that may log in as the server's default user (Linux and BSD only). "+
				"At least one of `ssh_keys` and `root_password` must be given.",
			setvalidator.AtLeastOneOf(path.MatchRoot("ssh_keys"), path.MatchRoot("root_password"))),
	}
}

func (r *instancePasswordResetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan instanceLoginModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	body := contabo.InstancesResetPasswordActionsRequest{
		RootPassword: plan.RootPassword.ValueInt64Pointer(), SshKeys: setOfIDs(ctx, plan.SSHKeys, &resp.Diagnostics),
		UserData: plan.UserData.ValueStringPointer(),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.ResetPasswordActionWithResponse(ctx, plan.InstanceID.ValueInt64(), &contabo.ResetPasswordActionParams{}, body); err != nil {
		apiFailure(&resp.Diagnostics, "reset the password of the server", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

type instanceRegionChangeResource struct{ instanceCommand }

var _ resource.ResourceWithConfigure = (*instanceRegionChangeResource)(nil)

func newInstanceRegionChangeResource() resource.Resource { return &instanceRegionChangeResource{} }

type instanceRegionChangeModel struct {
	InstanceID   types.Int64  `tfsdk:"instance_id"`
	Region       types.String `tfsdk:"region"`
	Method       types.String `tfsdk:"method"`
	TicketNumber types.Int64  `tfsdk:"ticket_number"`
	Triggers     types.Map    `tfsdk:"triggers"`
}

func (r *instanceRegionChangeResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_instance_region_change"
}

func (r *instanceRegionChangeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Asks Contabo to move a server to another region. Contabo opens a support ticket for it, and the move happens " +
			"some time later; OpenTofu does not wait for it. Some regions cost an additional fee, the server probably gets new addresses, " +
			"and depending on `method` its disk may be erased, so make a backup first. `contabo_instance_region_change_check` tells beforehand " +
			"whether a move is possible.\n\n" +
			"If the server is managed with `contabo_instance` and has `region` set, change `region` there once the server has " +
			"moved. Until the two agree, OpenTofu refuses to plan changes to the server." + docCommand,
		Attributes: commandAttributes(map[string]schema.Attribute{
			"region": schema.StringAttribute{Required: true, MarkdownDescription: "Region to move to, for example `EU`.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"method": schema.StringAttribute{Required: true, MarkdownDescription: "How to move. Contabo documents a single example, `installation`, " +
				"whose name suggests that the server is installed anew and its data is lost. Ask Contabo's support for others.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"ticket_number": schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the support ticket Contabo opened.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
		}),
	}
}

func (r *instanceRegionChangeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan instanceRegionChangeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := r.client.RequestRegionChangeWithResponse(ctx, plan.InstanceID.ValueInt64(), &contabo.RequestRegionChangeParams{},
		contabo.RegionChangeRequest{Region: plan.Region.ValueString(), Method: plan.Method.ValueString()})
	if err != nil {
		apiFailure(&resp.Diagnostics, "request the move to another region", err)
		return
	}
	accepted, err := made(reply, reply.JSON200, func(e *contabo.InstanceRegionChangeResponse) []contabo.RegionChangeResponseData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the ticket number of the move", err)
		return
	}
	plan.TicketNumber = types.Int64Value(accepted.TicketNumber)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}
