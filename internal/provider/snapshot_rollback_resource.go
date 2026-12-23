package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type snapshotRollbackResource struct{ resourceClient }

var _ resource.ResourceWithConfigure = (*snapshotRollbackResource)(nil)

func newSnapshotRollbackResource() resource.Resource { return &snapshotRollbackResource{} }

type snapshotRollbackModel struct {
	InstanceID types.Int64  `tfsdk:"instance_id"`
	SnapshotID types.String `tfsdk:"snapshot_id"`
	Triggers   types.Map    `tfsdk:"triggers"`
}

func (r *snapshotRollbackResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_snapshot_rollback"
}

func (r *snapshotRollbackResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Puts a server back to a snapshot, once, when this resource is created.\n\n" +
			"**This overwrites the server's disk.** Everything written since the snapshot was taken is lost, and " +
			"Contabo also deletes every snapshot of the server that is newer than the chosen one.\n\n" +
			"Changing any attribute rolls back again. Write `snapshot_id` as text and not as a reference to a " +
			"`contabo_snapshot`: Contabo deletes snapshots after a while, OpenTofu then takes a new one, and its new id " +
			"would set off another rollback. Destroying this resource does nothing. " +
			"The resource is done when Contabo has accepted the rollback; the server may need longer to be back.",
		Attributes: map[string]schema.Attribute{
			"instance_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the server whose disk is overwritten. Changing it rolls back again.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"snapshot_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the snapshot to go back to, for example `snap1628603855`. Changing it rolls back again.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"triggers": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Any text values. Changing one rolls the server back again.",
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *snapshotRollbackResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan snapshotRollbackModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The description demands a body although it defines no field for it.
	_, err := r.client.RollbackSnapshotWithResponse(ctx, plan.InstanceID.ValueInt64(), plan.SnapshotID.ValueString(),
		&contabo.RollbackSnapshotParams{}, contabo.RollbackSnapshotRequest{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "roll the server back to the snapshot", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read leaves the state alone. A snapshot that is gone by now must not make
// OpenTofu plan the rollback a second time.
func (r *snapshotRollbackResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {
}

// Update is never reached, because every attribute replaces the resource.
func (r *snapshotRollbackResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *snapshotRollbackResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
