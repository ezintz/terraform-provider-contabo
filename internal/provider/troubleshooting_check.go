package provider

import (
	"context"

	dataschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type checkModel struct {
	ID                types.Int64  `tfsdk:"id"`
	ObjectType        types.String `tfsdk:"object_type"`
	ObjectID          types.String `tfsdk:"object_id"`
	CheckTemplateID   types.Int64  `tfsdk:"check_template_id"`
	CheckCollectionID types.Int64  `tfsdk:"check_collection_id"`
	Status            types.String `tfsdk:"status"`
	Name              types.String `tfsdk:"name"`
	Note              types.String `tfsdk:"note"`
	Internal          types.Bool   `tfsdk:"internal"`
	InternalNote      types.String `tfsdk:"internal_note"`
	DurationMs        types.Int64  `tfsdk:"duration_ms"`
	RemedyTemplates   types.List   `tfsdk:"remedy_templates"`
	CreatedDate       types.String `tfsdk:"created_date"`
	ModifiedDate      types.String `tfsdk:"modified_date"`
	TenantID          types.String `tfsdk:"tenant_id"`
	CustomerID        types.String `tfsdk:"customer_id"`
}

func checkFromAPI(check contabo.ExtCheckResponse, diags *diag.Diagnostics) checkModel {
	return checkModel{
		ID:                types.Int64Value(int64(check.CheckId)),
		ObjectType:        types.StringValue(string(check.ObjectType)),
		ObjectID:          types.StringValue(check.ObjectId),
		CheckTemplateID:   types.Int64Value(int64(check.CheckTemplateId)),
		CheckCollectionID: runIDOrNull(check.CheckCollectionId),
		Status:            types.StringValue(string(check.Status)),
		Name:              types.StringValue(check.Name),
		Note:              types.StringValue(check.Note),
		Internal:          types.BoolValue(check.Internal),
		InternalNote:      types.StringValue(check.InternalNote),
		DurationMs:        types.Int64Value(int64(check.DurationMs)),
		RemedyTemplates:   runListOf(remedyTemplateAttributes(), remedyTemplatesFromAPI(check.RemedyTemplates), diags),
		CreatedDate:       runTime(check.CreatedDate),
		ModifiedDate:      runTime(check.ModifiedDate),
		TenantID:          types.StringValue(check.TenantId),
		CustomerID:        types.StringValue(check.CustomerId),
	}
}

func checksFromAPI(checks []contabo.ExtCheckResponse, diags *diag.Diagnostics) []checkModel {
	models := make([]checkModel, 0, len(checks))
	for _, check := range checks {
		models = append(models, checkFromAPI(check, diags))
	}
	return models
}

func readCheck(ctx context.Context, client *contabo.ClientWithResponses, id types.Int64) (contabo.ExtCheckResponse, error) {
	reply, err := client.GetExtCheckWithResponse(ctx, float64(id.ValueInt64()), &contabo.GetExtCheckParams{})
	if err != nil {
		return contabo.ExtCheckResponse{}, err
	}
	return one(reply.JSON200, func(e *contabo.ExtChecksGetResponse) []contabo.ExtCheckResponse { return e.Data })
}

func checkAttributes(idGiven bool) map[string]dataschema.Attribute {
	attributes := runAttributes("check", idGiven)
	attributes["check_template_id"] = dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the check template, which says what is checked."}
	attributes["check_collection_id"] = dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the check collection the check belongs to. Null when it was started on its own."}
	attributes["name"] = dataschema.StringAttribute{Computed: true, MarkdownDescription: "Name of the check, for example `Ping check`."}
	attributes["note"] = dataschema.StringAttribute{Computed: true, MarkdownDescription: "What the check found, in words."}
	attributes["internal_note"] = dataschema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's note for its own support staff."}
	attributes["duration_ms"] = dataschema.Int64Attribute{Computed: true, MarkdownDescription: "How long the check took, in milliseconds."}
	attributes["remedy_templates"] = runNestedList("Remedies Contabo offers for what this check looks at. Start one with `contabo_remedy`.", remedyTemplateAttributes())
	return attributes
}
