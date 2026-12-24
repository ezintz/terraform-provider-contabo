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

type checkResource struct{ resourceClient }

type checkResourceModel struct {
	checkModel
	Triggers types.Map      `tfsdk:"triggers"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

var (
	_ resource.ResourceWithConfigure   = (*checkResource)(nil)
	_ resource.ResourceWithImportState = (*checkResource)(nil)
)

func newCheckResource() resource.Resource { return &checkResource{} }

func (r *checkResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_check"
}

func (r *checkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Runs one of Contabo's troubleshooting checks on a server, once, and keeps the result. " +
			"Creating it starts the check and waits until it is finished.\n\n" +
			"A check that ends with `failed` has found a problem; that is a result and not an error of OpenTofu. To stop " +
			"an apply on it, test `status` in a `postcondition`. Changing an attribute or one of the `triggers` runs " +
			"the check again.\n\n" +
			"Contabo keeps checks on record and cannot delete them: destroying this resource cancels the check if it is " +
			"still running, and otherwise only makes OpenTofu forget it.",
		Attributes: runResourceAttributes(checkAttributes(false), map[string]schema.Attribute{
			"check_template_id": runTemplateIDAttribute("Number of the check template, which says what is checked. " +
				"`contabo_check_collection_templates` lists the check templates there are. Changing it runs the new check."),
			"check_collection_id": runCollectionIDAttribute("Number of a check collection the check is to belong to. " +
				"Leave it out for a check of its own. Changing it runs the check again."),
		}, "runs the check again"),
		Blocks: runTimeouts(ctx, "check"),
	}
}

// keep takes over what Contabo answered, except what the configuration chose.
func (m *checkResourceModel) keep(current checkModel) {
	was := m.checkModel
	m.checkModel = current
	m.ObjectType = chosenRunValue(was.ObjectType, current.ObjectType)
	m.ObjectID = chosenRunValue(was.ObjectID, current.ObjectID)
	m.CheckTemplateID = chosenRunValue(was.CheckTemplateID, current.CheckTemplateID)
	m.CheckCollectionID = chosenRunValue(was.CheckCollectionID, current.CheckCollectionID)
}

func (r *checkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan checkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	limit, diags := plan.Timeouts.Create(ctx, runLimit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	request := contabo.BaseCheckCreateRequest{
		ObjectType:        contabo.BaseCheckCreateRequestObjectType(plan.ObjectType.ValueString()),
		ObjectId:          plan.ObjectID.ValueString(),
		CheckTemplateId:   float64(plan.CheckTemplateID.ValueInt64()),
		CheckCollectionId: runIDPointer(plan.CheckCollectionID),
	}
	reply, err := r.client.StartExtCheckWithResponse(ctx, &contabo.StartExtCheckParams{}, request)
	if err != nil {
		apiFailure(&resp.Diagnostics, "start the check", err)
		return
	}
	started, err := made(reply, reply.JSON201, func(e *contabo.ExtChecksGetResponse) []contabo.ExtCheckResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "start the check", err)
		return
	}
	id := types.Int64Value(int64(started.CheckId))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)

	last, err := waitForRun(ctx, limit, "check "+id.String(), started,
		func(c contabo.ExtCheckResponse) types.String { return types.StringValue(string(c.Status)) },
		func(ctx context.Context) (contabo.ExtCheckResponse, error) { return readCheck(ctx, r.client, id) })
	if err != nil {
		apiFailure(&resp.Diagnostics, "get the result of the check", err)
	}
	plan.keep(checkFromAPI(last, &resp.Diagnostics))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *checkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state checkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readCheck(ctx, r.client, state.ID)
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the check", err)
		return
	}
	state.keep(checkFromAPI(current, &resp.Diagnostics))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *checkResource) Update(_ context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	updateRunTimeouts(req, resp)
}

func (r *checkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := cancelRun(ctx, func(ctx context.Context) (types.String, error) {
		check, err := readCheck(ctx, r.client, id)
		return types.StringValue(string(check.Status)), err
	}, func(ctx context.Context) error {
		_, err := r.client.CancelExtCheckWithResponse(ctx, float64(id.ValueInt64()), &contabo.CancelExtCheckParams{}, runCancelBody)
		return err
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "cancel the check", err)
	}
}

func (r *checkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := importRunID(req.ID, "check", "contabo_check.ping", &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	}
}
