package provider

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type snapshotResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*snapshotResource)(nil)
	_ resource.ResourceWithImportState = (*snapshotResource)(nil)
)

func newSnapshotResource() resource.Resource { return &snapshotResource{} }

func (r *snapshotResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_snapshot"
}

func (r *snapshotResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A snapshot of a server's disk, to go back to with `contabo_snapshot_rollback`.\n\n" +
			"**A snapshot is not a backup.** Contabo deletes it by itself on `auto_delete_date`. The next `tofu apply` " +
			"then takes a new one, of the server as it is at that moment. Rolling the server back to an older snapshot " +
			"also deletes every newer one.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier Contabo gave the snapshot, for example `snap1628603855`.",
				PlanModifiers:       fixed,
			},
			"instance_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the server the snapshot is taken of. Changing it deletes the snapshot and takes one of the other server.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name, up to 30 letters, digits, spaces and dashes.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 30),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[A-Za-z0-9 -]*$`), "may contain only letters, digits, spaces and dashes"),
				},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "What the snapshot is for, 1 to 255 characters. Contabo can change a description but not empty it, so taking this attribute out leaves the description as it is.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
				PlanModifiers:       fixed,
			},
			"created_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the snapshot was taken.",
				PlanModifiers:       fixed,
			},
			"auto_delete_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When Contabo deletes the snapshot by itself.",
			},
			"image_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier of the image the server was installed from when the snapshot was taken.",
				PlanModifiers:       fixed,
			},
			"image_name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Name of that image.",
			},
			"tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.",
				PlanModifiers:       fixed,
			},
			"customer_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Customer number of the account.",
				PlanModifiers:       fixed,
			},
		},
	}
}

func (r *snapshotResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan snapshotModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	instanceID := plan.InstanceID.ValueInt64()

	body := contabo.CreateSnapshotRequest{Name: plan.Name.ValueString()}
	if description := plan.Description.ValueString(); description != "" {
		body.Description = &description
	}
	reply, err := r.client.CreateSnapshotWithResponse(ctx, instanceID, &contabo.CreateSnapshotParams{}, body)
	if err != nil {
		apiFailure(&resp.Diagnostics, "take the snapshot", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.CreateSnapshotResponse) []contabo.SnapshotResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "take the snapshot", err)
		return
	}

	// Both halves of the identity are saved before the snapshot is read back:
	// without the server's number a snapshot can be neither read nor deleted.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.SnapshotId)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("instance_id"), instanceID)...)

	state, err := readSnapshot(ctx, r.client, instanceID, created.SnapshotId)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the snapshot after taking it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *snapshotResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state snapshotModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := readSnapshot(ctx, r.client, state.InstanceID.ValueInt64(), state.ID.ValueString())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the snapshot", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *snapshotResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan snapshotModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	instanceID, id := plan.InstanceID.ValueInt64(), plan.ID.ValueString()

	body := contabo.UpdateSnapshotRequest{Name: plan.Name.ValueStringPointer()}
	// Contabo may report a snapshot made without a description as having an
	// empty one, but its API description forbids sending an empty text back.
	if description := plan.Description.ValueString(); description != "" {
		body.Description = &description
	}
	if _, err := r.client.UpdateSnapshotWithResponse(ctx, instanceID, id, &contabo.UpdateSnapshotParams{}, body); err != nil {
		apiFailure(&resp.Diagnostics, "change the snapshot", err)
		return
	}

	current, err := readSnapshot(ctx, r.client, instanceID, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the snapshot after changing it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *snapshotResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state snapshotModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteSnapshotWithResponse(ctx, state.InstanceID.ValueInt64(), state.ID.ValueString(), &contabo.DeleteSnapshotParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the snapshot", err)
	}
}

func (r *snapshotResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	instance, id, _ := strings.Cut(req.ID, "/")
	instanceID, err := strconv.ParseInt(instance, 10, 64)
	if err != nil || id == "" || strings.Contains(id, "/") {
		resp.Diagnostics.AddError("Not a snapshot id",
			"A snapshot is imported by the number of its server and its own id, for example "+
				"`tofu import contabo_snapshot.before_upgrade 12345/snap1628603855`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("instance_id"), instanceID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
