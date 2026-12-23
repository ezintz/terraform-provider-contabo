package provider

import (
	"context"

	dataschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type remedyModel struct {
	ID                 types.Int64  `tfsdk:"id"`
	ObjectType         types.String `tfsdk:"object_type"`
	ObjectID           types.String `tfsdk:"object_id"`
	RemedyTemplateID   types.Int64  `tfsdk:"remedy_template_id"`
	RemedyCollectionID types.Int64  `tfsdk:"remedy_collection_id"`
	Status             types.String `tfsdk:"status"`
	Name               types.String `tfsdk:"name"`
	Note               types.String `tfsdk:"note"`
	Internal           types.Bool   `tfsdk:"internal"`
	InternalNote       types.String `tfsdk:"internal_note"`
	DurationMs         types.Int64  `tfsdk:"duration_ms"`
	CreatedDate        types.String `tfsdk:"created_date"`
	ModifiedDate       types.String `tfsdk:"modified_date"`
	TenantID           types.String `tfsdk:"tenant_id"`
	CustomerID         types.String `tfsdk:"customer_id"`
}

func remedyFromAPI(remedy contabo.ExtRemedyResponse) remedyModel {
	return remedyModel{
		ID:                 types.Int64Value(int64(remedy.RemedyId)),
		ObjectType:         types.StringValue(string(remedy.ObjectType)),
		ObjectID:           types.StringValue(remedy.ObjectId),
		RemedyTemplateID:   types.Int64Value(int64(remedy.RemedyTemplateId)),
		RemedyCollectionID: runIDOrNull(remedy.RemedyCollectionId),
		Status:             types.StringValue(string(remedy.Status)),
		Name:               types.StringValue(remedy.Name),
		Note:               types.StringValue(string(remedy.Note)),
		Internal:           types.BoolValue(remedy.Internal),
		InternalNote:       types.StringValue(string(remedy.InternalNote)),
		DurationMs:         types.Int64Value(int64(remedy.DurationMs)),
		CreatedDate:        runTime(remedy.CreatedDate),
		ModifiedDate:       runTime(remedy.ModifiedDate),
		TenantID:           types.StringValue(remedy.TenantId),
		CustomerID:         types.StringValue(remedy.CustomerId),
	}
}

func readRemedy(ctx context.Context, client *contabo.ClientWithResponses, id types.Int64) (contabo.ExtRemedyResponse, error) {
	reply, err := client.GetExtRemedyWithResponse(ctx, float64(id.ValueInt64()), &contabo.GetExtRemedyParams{})
	if err != nil {
		return contabo.ExtRemedyResponse{}, err
	}
	return one(reply.JSON200, func(e *contabo.ExtRemediesGetResponse) []contabo.ExtRemedyResponse { return e.Data })
}

func remedyAttributes(idGiven bool) map[string]dataschema.Attribute {
	attributes := runAttributes("remedy", idGiven)
	attributes["remedy_template_id"] = dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the remedy template, which says what is done to the server."}
	attributes["remedy_collection_id"] = dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the remedy collection the remedy belongs to. Null when it was started on its own."}
	attributes["name"] = dataschema.StringAttribute{Computed: true, MarkdownDescription: "Name of the remedy."}
	attributes["note"] = dataschema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's key for the result, for example `instance_reboot_successful` or `fail_remedy_failed`. " +
		"It means nothing until the remedy is finished."}
	attributes["internal_note"] = dataschema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's key for the result as its own support staff sees it."}
	attributes["duration_ms"] = dataschema.Int64Attribute{Computed: true, MarkdownDescription: "How long the remedy took, in milliseconds."}
	return attributes
}
