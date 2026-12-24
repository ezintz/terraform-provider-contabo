package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type checkCollectionResource struct{ resourceClient }

type checkCollectionResourceModel struct {
	checkCollectionModel
	Triggers types.Map      `tfsdk:"triggers"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

var (
	_ resource.ResourceWithConfigure   = (*checkCollectionResource)(nil)
	_ resource.ResourceWithImportState = (*checkCollectionResource)(nil)
)

func newCheckCollectionResource() resource.Resource { return &checkCollectionResource{} }

func (r *checkCollectionResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_check_collection"
}

func (r *checkCollectionResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Runs a whole set of Contabo's troubleshooting checks on a server, once, and keeps the results. " +
			"Creating it starts the checks and waits until all are finished.\n\n" +
			"A collection that ends with `failed` has found a problem; that is a result and not an error of OpenTofu. To " +
			"stop an apply on it, test `status` in a `postcondition`. Changing an attribute or one of the `triggers` " +
			"runs the checks again.\n\n" +
			"Contabo keeps check collections on record and cannot delete them: destroying this resource cancels the " +
			"collection if it is still running, and otherwise only makes OpenTofu forget it.",
		Attributes: runResourceAttributes(checkCollectionAttributes(false), map[string]schema.Attribute{
			"check_collection_template_id": runTemplateIDAttribute("Number of the template, which says what checks are run. " +
				"Find it with `contabo_check_collection_templates`. Changing it runs the new checks."),
		}, "runs the checks again"),
		Blocks: runTimeouts(ctx, "check collection"),
	}
}

// keep takes over what Contabo answered, except what the configuration chose.
func (m *checkCollectionResourceModel) keep(current checkCollectionModel) {
	was := m.checkCollectionModel
	m.checkCollectionModel = current
	m.ObjectType = chosenRunValue(was.ObjectType, current.ObjectType)
	m.ObjectID = chosenRunValue(was.ObjectID, current.ObjectID)
	m.CheckCollectionTemplateID = chosenRunValue(was.CheckCollectionTemplateID, current.CheckCollectionTemplateID)
}

func (r *checkCollectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan checkCollectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	limit, diags := plan.Timeouts.Create(ctx, runLimit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	reply, err := r.client.StartExtCheckCollectionWithResponse(ctx,
		&contabo.StartExtCheckCollectionParams{}, contabo.BaseCheckCollectionCreateRequest{
			ObjectType:                contabo.BaseCheckCollectionCreateRequestObjectType(plan.ObjectType.ValueString()),
			ObjectId:                  plan.ObjectID.ValueString(),
			CheckCollectionTemplateId: float64(plan.CheckCollectionTemplateID.ValueInt64()),
		})
	if err != nil {
		apiFailure(&resp.Diagnostics, "start the check collection", err)
		return
	}
	started, err := made(reply, reply.JSON201, func(e *contabo.ExtCheckCollectionsGetResponse) []contabo.ExtCheckCollectionResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "start the check collection", err)
		return
	}
	id := types.Int64Value(int64(started.CheckCollectionId))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)

	last, err := waitForRun(ctx, limit, "check collection "+id.String(), started,
		func(c contabo.ExtCheckCollectionResponse) types.String { return types.StringValue(string(c.Status)) },
		func(ctx context.Context) (contabo.ExtCheckCollectionResponse, error) {
			return readCheckCollection(ctx, r.client, id, types.Set{})
		})
	if err != nil {
		apiFailure(&resp.Diagnostics, "get the results of the check collection", err)
	}
	plan.keep(checkCollectionFromAPI(last, &resp.Diagnostics))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *checkCollectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state checkCollectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readCheckCollection(ctx, r.client, state.ID, types.Set{})
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the check collection", err)
		return
	}
	state.keep(checkCollectionFromAPI(current, &resp.Diagnostics))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *checkCollectionResource) Update(_ context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	updateRunTimeouts(req, resp)
}

func (r *checkCollectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := cancelRun(ctx, func(ctx context.Context) (types.String, error) {
		collection, err := readCheckCollection(ctx, r.client, id, types.Set{})
		return types.StringValue(string(collection.Status)), err
	}, func(ctx context.Context) error {
		_, err := r.client.CancelExtCheckCollectionWithResponse(ctx, float64(id.ValueInt64()), &contabo.CancelExtCheckCollectionParams{}, runCancelBody)
		return err
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "cancel the check collection", err)
	}
}

func (r *checkCollectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := importRunID(req.ID, "check collection", "contabo_check_collection.all", &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	}
}
