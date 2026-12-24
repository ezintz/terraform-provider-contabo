package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type remedyResource struct{ resourceClient }

type remedyResourceModel struct {
	remedyModel
	Triggers types.Map      `tfsdk:"triggers"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

var (
	_ resource.ResourceWithConfigure   = (*remedyResource)(nil)
	_ resource.ResourceWithImportState = (*remedyResource)(nil)
)

func newRemedyResource() resource.Resource { return &remedyResource{} }

func (r *remedyResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_remedy"
}

func (r *remedyResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lets Contabo repair a server with one of its remedies, once, when this resource is created, and " +
			"waits until that is finished.\n\n" +
			"**This changes the server.** What happens depends on the remedy template. Contabo documents only the names; " +
			"by those, a remedy\n\n" +
			"- restarts the server (`instance_restart_remedy_name`), which interrupts everything on it,\n" +
			"- takes the firewall off the server (`instance_firewall_detach_remedy_name`), after which nothing filters its traffic, or\n" +
			"- moves the running server to another host (`instance_live_migration_remedy_name`).\n\n" +
			"Which remedies there are for a problem is in `remedy_templates` of a `contabo_check` and of " +
			"`contabo_check_collection_templates`.\n\n" +
			"Creating it fails when the remedy does not end with `successful` or `warn`; the next apply then runs it " +
			"again. Changing an attribute or one of the `triggers` also runs it again. Adding `triggers` to an imported " +
			"remedy counts as such a change.\n\n" +
			"Contabo keeps remedies on record and cannot delete them. Destroying this resource cancels the remedy if it is " +
			"still running, and otherwise only makes OpenTofu forget it; what the remedy did to the server is not undone.",
		Attributes: runResourceAttributes(remedyAttributes(false), map[string]schema.Attribute{
			"remedy_template_id": runTemplateIDAttribute("Number of the remedy template, which says what is done to the server. " +
				"Changing it runs the new remedy."),
			"remedy_collection_id": runCollectionIDAttribute("Number of a remedy collection the remedy is to belong to. " +
				"Leave it out for a remedy of its own. Changing it runs the remedy again."),
		}, "runs the remedy again"),
		Blocks: runTimeouts(ctx, "remedy"),
	}
}

// keep takes over what Contabo answered, except what the configuration chose.
func (m *remedyResourceModel) keep(current remedyModel) {
	was := m.remedyModel
	m.remedyModel = current
	m.ObjectType = chosenRunValue(was.ObjectType, current.ObjectType)
	m.ObjectID = chosenRunValue(was.ObjectID, current.ObjectID)
	m.RemedyTemplateID = chosenRunValue(was.RemedyTemplateID, current.RemedyTemplateID)
	m.RemedyCollectionID = chosenRunValue(was.RemedyCollectionID, current.RemedyCollectionID)
}

func (r *remedyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan remedyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	limit, diags := plan.Timeouts.Create(ctx, runLimit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	request := contabo.BaseRemedyCreateRequest{
		ObjectType:         contabo.BaseRemedyCreateRequestObjectType(plan.ObjectType.ValueString()),
		ObjectId:           plan.ObjectID.ValueString(),
		RemedyTemplateId:   float64(plan.RemedyTemplateID.ValueInt64()),
		RemedyCollectionId: runIDPointer(plan.RemedyCollectionID),
	}
	reply, err := r.client.StartExtRemedyWithResponse(ctx, &contabo.StartExtRemedyParams{}, request)
	if err != nil {
		apiFailure(&resp.Diagnostics, "start the remedy", err)
		return
	}
	started, err := made(reply, reply.JSON201, func(e *contabo.ExtRemediesGetResponse) []contabo.ExtRemedyResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "start the remedy", err)
		return
	}
	id := types.Int64Value(int64(started.RemedyId))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)

	last, err := waitForRun(ctx, limit, "remedy "+id.String(), started,
		func(remedy contabo.ExtRemedyResponse) types.String { return types.StringValue(string(remedy.Status)) },
		func(ctx context.Context) (contabo.ExtRemedyResponse, error) { return readRemedy(ctx, r.client, id) })
	// Unlike a check, whose failure is its finding, a remedy that failed did
	// not do what the configuration asks for.
	if err == nil && last.Status != contabo.ExtRemedyResponseStatusSuccessful && last.Status != contabo.ExtRemedyResponseStatusWarn {
		err = fmt.Errorf("remedy %s ended with status %s (%s)", id, last.Status, last.Note)
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "repair the server", err)
	}
	plan.keep(remedyFromAPI(last))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *remedyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state remedyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readRemedy(ctx, r.client, state.ID)
	if contabo.IsNotFound(err) {
		// Contabo dropping a finished remedy from its records must not make
		// OpenTofu restart the server again, so what is known of it is kept.
		// Without a status nothing is known: an import of a wrong number.
		if !runFinished(state.Status) {
			resp.State.RemoveResource(ctx)
		}
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the remedy", err)
		return
	}
	state.keep(remedyFromAPI(current))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *remedyResource) Update(_ context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	updateRunTimeouts(req, resp)
}

func (r *remedyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := cancelRun(ctx, func(ctx context.Context) (types.String, error) {
		remedy, err := readRemedy(ctx, r.client, id)
		return types.StringValue(string(remedy.Status)), err
	}, func(ctx context.Context) error {
		_, err := r.client.CancelExtRemedyWithResponse(ctx, float64(id.ValueInt64()), &contabo.CancelExtRemedyParams{}, runCancelBody)
		return err
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "cancel the remedy", err)
	}
}

func (r *remedyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := importRunID(req.ID, "remedy", "contabo_remedy.restart", &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	}
}
